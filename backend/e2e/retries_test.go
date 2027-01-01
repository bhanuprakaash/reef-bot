package e2e

import (
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// _retryEnv makes claude give up on the first API error, so reefd's waits are the only retries, and
// shortens them to _retryWaits.
var (
	_retryWaits = []time.Duration{300 * time.Millisecond, 600 * time.Millisecond, 900 * time.Millisecond}
)

func TestRetries(t *testing.T) {
	t.Parallel()

	t.Run("chat.23 a rate-limited run waits until the reset, isn't counted as a try, and runs again", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		const in = 2 * time.Second
		// claude reports a reset time only to a subscription login, so this one has a token and no key.
		r := start(t, t.TempDir(), fake, append(_retryEnv,
			"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		feed := r.watch(t)
		// The limit takes no try, so the three server errors after it still leave a try for the reply.
		fake.Queue(
			rateLimited(in),
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Text: "Back."},
		)

		r.send(t, "m1", "hello")
		waiting := feed.until(t, "the message waits for the reset", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].RetryAt != 0
		})
		reset := resetOf(fake, in)
		if m := waiting.Messages[0]; m.Status != api.StatusPending || m.RetryAt != reset*1000 {
			t.Fatalf("waiting message %+v, want pending until %d", m, reset*1000)
		}
		got := feed.until(t, "the run commits", committed(2))
		if time.Now().Before(time.Unix(reset, 0)) {
			t.Errorf("committed at %s, before the reset at %s", time.Now(), time.Unix(reset, 0))
		}
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
		if p := fake.Prompts(); len(p) != 5 {
			t.Fatalf("%d model calls, want 5", len(p))
		}
	})

	t.Run("chat.23 a 429 with no reset, or a reset already past, waits 60 s", func(t *testing.T) {
		t.Parallel()
		past := time.Now().Add(-time.Minute).Unix()
		for _, tt := range []struct {
			name   string
			header map[string]string
		}{
			{"no reset", nil},
			{"past reset", map[string]string{
				"anthropic-ratelimit-unified-status": "rejected",
				"anthropic-ratelimit-unified-reset":  strconv.FormatInt(past, 10),
			}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				fake := fakeapi.New(t)
				r := start(t, t.TempDir(), fake, append(_retryEnv,
					"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
				feed := r.watch(t)
				fake.Queue(fakeapi.Reply{Status: http.StatusTooManyRequests, Header: tt.header})

				sent := time.Now()
				r.send(t, "m1", "hello")
				waiting := feed.until(t, "the message waits", func(s api.Snapshot) bool {
					return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].RetryAt != 0
				})
				seen := time.Now()
				m := waiting.Messages[0]
				if m.Status != api.StatusPending || m.RetryAt < sent.Add(time.Minute).UnixMilli() ||
					m.RetryAt > seen.Add(time.Minute).UnixMilli() {
					t.Fatalf("waiting message %+v, want pending until between %d and %d", m,
						sent.Add(time.Minute).UnixMilli(), seen.Add(time.Minute).UnixMilli())
				}
			})
		}
	})

	t.Run("chat.52 a wait survives a reefd restart", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		const in = 4 * time.Second // outlasts the restart
		home := t.TempDir()
		env := append(_retryEnv, "ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")
		r := start(t, home, fake, env...)
		feed := r.watch(t)
		fake.Queue(rateLimited(in), fakeapi.Reply{Text: "Back."})

		r.send(t, "m1", "hello")
		feed.until(t, "the message waits for the reset", waiting)
		reset := resetOf(fake, in)
		r.quit(t)

		feed = start(t, home, fake, env...).watch(t)
		got := feed.until(t, "the first snapshot", first)
		if m := got.Messages[0]; got.Running != nil || m.Status != api.StatusPending || m.RetryAt != reset*1000 {
			t.Fatalf("after the restart: running %+v, message %+v, want pending until %d", got.Running, m, reset*1000)
		}
		got = feed.until(t, "the run commits", committed(2))
		if time.Now().Before(time.Unix(reset, 0)) {
			t.Errorf("committed at %s, before the reset at %s", time.Now(), time.Unix(reset, 0))
		}
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
		if p := said(fake.Prompts()); len(p) != 2 || p[1] != "hello" {
			t.Fatalf("prompts %q, want hello twice: the restart made no call before the reset", p)
		}
	})

	t.Run("chat.53 a message sent during a wait runs at once, alone, and its reply comes first", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		const in = 5 * time.Second // outlasts the second message's whole run
		r := start(t, t.TempDir(), fake, append(_retryEnv,
			"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		feed := r.watch(t)
		fake.Queue(rateLimited(in), fakeapi.Reply{Text: "Second."}, fakeapi.Reply{Text: "First."})

		r.send(t, "m1", "first")
		feed.until(t, "the first message waits for the reset", waiting)
		reset := resetOf(fake, in)
		r.send(t, "m2", "second")
		got := feed.until(t, "the second message is answered", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 3
		})
		if !time.Now().Before(time.Unix(reset, 0)) {
			t.Errorf("answered at %s, not before the reset at %s", time.Now(), time.Unix(reset, 0))
		}
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "first", Status: api.StatusPending, RetryAt: reset * 1000},
			{ID: "m2", From: api.FromOwner, Text: "second", Status: api.StatusDone},
			{From: api.FromBot, Text: "Second."},
		})
		if p := said(fake.Prompts()); len(p) != 2 || p[1] != "second" {
			t.Fatalf("prompts %q, want the second message alone in call 2", p)
		}

		got = feed.until(t, "the first message is answered", committed(4))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "first", Status: api.StatusDone},
			{From: api.FromBot, Text: "First."},
			{ID: "m2", From: api.FromOwner, Text: "second", Status: api.StatusDone},
			{From: api.FromBot, Text: "Second."},
		})
		if one, two := got.Messages[1].At, got.Messages[3].At; two >= one {
			t.Errorf("replies at %d (first message) and %d (second), want the second message's first", one, two)
		}
		if p := said(fake.Prompts()); len(p) != 3 || p[2] != "first" {
			t.Fatalf("prompts %q, want the first message alone in call 3", p)
		}
	})

	t.Run("chat.54 Stop does nothing to a waiting message", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		const in = 3 * time.Second // outlasts the Stop and a new stream
		home := t.TempDir()
		r := start(t, home, fake, append(_retryEnv,
			"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		feed := r.watch(t)
		fake.Queue(rateLimited(in), fakeapi.Reply{Text: "Back."})

		r.send(t, "m1", "hello")
		feed.until(t, "the message waits for the reset", waiting)
		reset := resetOf(fake, in)
		r.stop(t, number(t, home, "SELECT max(id) FROM runs WHERE kind = 'chat'"))
		// The stream's own last view may be from before Stop; a new stream reads the store now.
		got := r.watch(t).until(t, "the first snapshot", first)
		if m := got.Messages[0]; got.Running != nil || m.Status != api.StatusPending || m.RetryAt != reset*1000 {
			t.Fatalf("after Stop: running %+v, message %+v, want pending until %d", got.Running, m, reset*1000)
		}

		got = feed.until(t, "the run commits", committed(2))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
	})

	t.Run("chat.24 a server error runs again after each wait", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: 529},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Text: "Back."},
		)
		r := start(t, t.TempDir(), fake, _retryEnv...)
		feed := r.watch(t)

		r.send(t, "m1", "hello")
		got := feed.until(t, "the run commits", committed(2))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
		times := fake.RequestTimes()
		if len(times) != 4 {
			t.Fatalf("%d model calls, want 4", len(times))
		}
		for i, wait := range _retryWaits {
			if gap := times[i+1].Sub(times[i]); gap < wait {
				t.Errorf("call %d came %s after call %d, want at least %s", i+2, gap, i+1, wait)
			}
		}
	})

	t.Run("chat.24 a server error after the last wait fails with one line", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
		)
		r := start(t, t.TempDir(), fake, _retryEnv...)
		feed := r.watch(t)

		r.send(t, "m1", "hello")
		got := feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		assertMessages(t, got.Messages, []api.Message{{
			ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusFailed,
			Error: "Claude's servers kept failing; try again later.",
		}})
	})
}

func TestTimerOffline(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	slot := thisMinute().Add(-time.Hour)
	routine := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: dailyAt(slot), Prompt: "Read Slack."})
	followup := addFollowup(t, s.home, s.r.bot, "call-bank", "Call the bank.", time.Now().Add(time.Hour))
	s.r.quit(t)
	setNext(t, s.home, routine.ID, slot)
	setNext(t, s.home, followup, time.Now().Add(-time.Minute))
	// Nothing listens there, as with no internet.
	s.r = start(t, s.home, s.fake, append(_retryEnv, "ANTHROPIC_BASE_URL=http://127.0.0.1:9")...)
	feed := s.r.watch(t)
	runsEnded(t, s.home, 2)
	held := feed.until(t, "the routine waits, the follow-up still listed", func(snap api.Snapshot) bool {
		return len(snap.Timers) == 2 && !snap.Timers[0].Running && snap.Timers[0].RetryAt != nil
	})
	outbox := column(t, s.home, "SELECT count(*) FROM outbox")
	// overdue moves the slot of the timer's waiting fire back, as if it had waited since.
	overdue := func(timer int64, by time.Duration) {
		if _, err := openDB(t, s.home).Exec(`UPDATE events SET payload = json_set(payload, '$.due', ?)
			WHERE source = 'timer' AND payload->>'timer' = ?`,
			time.Now().Add(-by).Format(time.RFC3339Nano), timer); err != nil {
			t.Fatal(err)
		}
	}
	overdue(followup, 72*time.Hour)
	overdue(routine.ID, 13*time.Hour)
	ended := feed.until(t, "the routine gives up", hasBriefs(1))
	runsEnded(t, s.home, int(number(t, s.home, "SELECT count(*) FROM runs WHERE ended_at IS NOT NULL"))+1)
	after := column(t, s.home, "SELECT count(*) FROM outbox")
	s.r.quit(t)
	s.tell(nil, "Call the bank now.")
	s.r = start(t, s.home, s.fake, _retryEnv...)
	online := s.r.watch(t).until(t, "the follow-up posts", hasBriefs(2))

	t.Run("timers.70 a follow-up with no internet waits, however late, and posts once it is back", func(t *testing.T) {
		if !slices.Equal(after, []string{"1"}) {
			t.Errorf("outbox rows %v after 3 days offline, want only the routine's", after)
		}
		if m := briefs(online)[1]; m.Brief.Name != "call-bank" || m.Text != "Call the bank now." || m.Brief.Error != "" {
			t.Errorf("message %+v, brief %+v, want call-bank's", m, m.Brief)
		}
		if n := number(t, s.home, `SELECT count(*) FROM events WHERE payload->>'kind' = 'followup'
			AND payload->>'offline'`); n != 0 {
			t.Error("the follow-up that ran is still marked as waiting for the internet")
		}
	})

	t.Run("timers.71 a routine with no internet waits, saying nothing of a limit, until half its interval late", func(t *testing.T) {
		if got := held.Timers[0]; !slices.Equal(outbox, []string{"0"}) || got.LastOutcome != "" {
			t.Errorf("while it waits: outbox rows %v, last outcome %q, want none", outbox, got.LastOutcome)
		}
		want := "Couldn't run: there was no internet; it runs again at its next time."
		if m := briefs(ended)[0]; m.Brief.Error != want || ended.Timers[0].LastOutcome != "failed" {
			t.Errorf("brief %+v, routine %+v, want %q and failed", m.Brief, ended.Timers[0], want)
		}
	})
}

func TestTimerOfflineRestart(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	slot := thisMinute().Add(-time.Hour)
	routine := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: dailyAt(slot), Prompt: "Read Slack."})
	s.r.quit(t)
	setNext(t, s.home, routine.ID, slot)
	s.r = start(t, s.home, s.fake, append(_retryEnv, "ANTHROPIC_BASE_URL=http://127.0.0.1:9")...)
	s.r.watch(t).until(t, "the routine waits", func(snap api.Snapshot) bool {
		return len(snap.Timers) == 1 && !snap.Timers[0].Running && snap.Timers[0].RetryAt != nil
	})
	s.r.quit(t)
	// As if Reef had stayed quit until the slot was 13 hours old.
	if _, err := openDB(t, s.home).Exec(`UPDATE events SET payload = json_set(payload, '$.due', ?)
		WHERE source = 'timer'`, time.Now().Add(-13*time.Hour).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	s.r = start(t, s.home, s.fake, _retryEnv...)
	ended := s.r.watch(t).until(t, "the routine ends", hasBriefs(1))

	t.Run("timers.71 a routine that waited for the internet across a restart gives up once half its interval late, without running", func(t *testing.T) {
		want := "Couldn't run: there was no internet; it runs again at its next time."
		if m := briefs(ended)[0]; m.Brief.Error != want {
			t.Errorf("brief %+v, want %q", m.Brief, want)
		}
		if n := len(s.fake.RequestTimes()); n != 0 {
			t.Errorf("%d model requests, want none", n)
		}
	})
}

// rateLimited is a 429 that resets in the given time after it is answered.
func rateLimited(in time.Duration) fakeapi.Reply {
	return fakeapi.Reply{Status: http.StatusTooManyRequests, ResetIn: in, Header: map[string]string{
		"anthropic-ratelimit-unified-status": "rejected",
	}}
}

// resetOf is the reset (unix s) that the fake sent for model call 1: its arrival plus in, up to a
// whole second.
func resetOf(fake *fakeapi.Server, in time.Duration) int64 {
	return fake.RequestTimes()[0].Add(in + time.Second - 1).Unix()
}

// waiting holds while no run is open and the first message waits to be tried again.
func waiting(s api.Snapshot) bool {
	return s.Running == nil && len(s.Messages) > 0 && s.Messages[0].RetryAt != 0
}
