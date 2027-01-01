package run

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/jobs"
	"reefbot/prompt"
	"reefbot/skills"
	"reefbot/store"
	"reefbot/timers"
)

func TestEventsText_sent(t *testing.T) {
	t.Parallel()
	t.Run("sessions.22 only the owner's words that waited over 5 minutes say when they were sent", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2027, 1, 1, 17, 0, 0, 0, time.UTC)
		got := eventsText([]store.Event{
			{Source: "card", Text: "[Update: Sam clicked Set]", At: now.Add(-time.Hour)},
			{Source: "chat", Text: "[Sam passed over question 1]", Held: true, At: now.Add(-time.Hour)},
			{Source: "chat", Text: "in 30 minutes", At: now.Add(-_longWait - time.Second)},
			{Source: "chat", Text: "thanks", At: now.Add(-_longWait)},
		}, now, time.UTC)
		want := "[Update: Sam clicked Set]\n\n[Sam passed over question 1]\n\n" +
			"[Sent: Fri, Jan 1, 2027, 16:54 UTC (UTC). Times in it count from then]\nin 30 minutes\n\nthanks"
		if got != want {
			t.Errorf("text %q, want %q", got, want)
		}
	})
}

func TestFinish(t *testing.T) {
	t.Parallel()

	t.Run("chat.15 a run that finishes as Stop lands keeps the stop", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		b := newBot(wk, id)
		wk.bots = map[int64]*bot{id: b}
		if err := wk.store.AddMessage(t.Context(), id, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		c, err := wk.store.Claim(t.Context(), id, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		runCtx, stop := context.WithCancelCause(t.Context())
		defer stop(nil)
		b.started(c.RunID, true, stop)

		// The engine has finished cleanly, so finish commits; the Stop lands just before the commit.
		err = wk.finish(t.Context(), runCtx, b, c, nil, func(ctx context.Context) error {
			if err := wk.Stop(ctx, id, c.RunID); err != nil {
				t.Fatal(err)
			}
			return wk.commit(ctx, c, "hello", engine.Result{Reply: "hi"}, prompt.Plan{}, store.Reads{}, toolset{lands: &jobs.Landings{}})
		})
		if err != nil {
			t.Fatalf("finish = %v, want nil: the stop stands", err)
		}

		chat, err := wk.store.Chat(t.Context(), id, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(chat.Messages) != 1 || chat.Messages[0].Status != "failed" ||
			chat.Messages[0].Error != "stopped" || chat.OpenRun != 0 {
			t.Errorf("Chat = %+v, want the one message failed as stopped, no reply and no open run", chat)
		}
	})
}

func TestLimits(t *testing.T) {
	t.Parallel()
	t.Run("a limit holds its model alone, and an earlier reset doesn't shorten it", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var l limits
			reset := time.Now().Add(10 * time.Second)
			l.hit("opus", time.Now(), reset)
			l.hit("opus", time.Now(), reset.Add(-5*time.Second))
			if got := l.until("opus"); !got.Equal(reset) {
				t.Errorf("opus is held until %v, want %v", got, reset)
			}
			if got := l.until("sonnet"); !got.IsZero() {
				t.Errorf("sonnet is held until %v by opus's limit", got)
			}
			time.Sleep(10 * time.Second)
			if got := l.until("opus"); !got.IsZero() {
				t.Errorf("opus is still held at its reset, until %v", got)
			}
		})
	})
	t.Run("an answer ends it, unless its run started before the limit", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var l limits
			before := time.Now()
			time.Sleep(time.Second)
			l.hit("opus", time.Now(), time.Now().Add(time.Hour))
			time.Sleep(time.Second)
			if l.answered("opus", before) || l.until("opus").IsZero() {
				t.Error("a run from before the limit ended it")
			}
			if l.answered("sonnet", time.Now()) || l.until("opus").IsZero() {
				t.Error("an answer on sonnet ended opus's limit")
			}
			if !l.answered("opus", time.Now()) || !l.until("opus").IsZero() {
				t.Error("an answer on opus left its limit")
			}
		})
	})
}

func TestClaim_limit(t *testing.T) {
	t.Parallel()
	t.Run("chat.60 a timer run held back by a rate limit starts within 10 s of the reset passing by the wall clock, also when the Mac slept through the wait", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		r, err := wk.store.CreateRoutine(t.Context(), id, store.NewRoutine{
			Name: "Standup", Schedule: "daily 09:00", Prompt: "Read."})
		if err != nil {
			t.Fatal(err)
		}
		if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		model, err := wk.store.Model(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		reset := time.Now().Add(time.Hour)
		wk.limits.hit(model, time.Now(), reset)
		c, err := wk.claim(t.Context(), id, store.KindTimer)
		if err != nil || c.RunID != 0 || c.Next.Before(reset) || c.Next.After(reset.Add(_spread)) {
			t.Fatalf("claim = %+v, %v, want none until the reset and at most %s after", c, err, _spread)
		}

		synctest.Test(t, func(t *testing.T) {
			asleep := time.Now()
			if b := newBot(wk, id); !b.idle(t.Context(), asleep.Add(time.Hour), b.timerWake) || time.Since(asleep) > _poll {
				t.Errorf("the loop looked at the clock again after %s, want at most %s", time.Since(asleep), _poll)
			}
		})
		wk.limits.by[model] = modelLimit{until: time.Now()} // the wall clock moved on in the sleep
		if c, err = wk.claim(t.Context(), id, store.KindTimer); err != nil || c.RunID == 0 {
			t.Errorf("claim = %+v, %v, want the run once the reset has passed", c, err)
		}
	})
}

func TestEnd_limit(t *testing.T) {
	t.Parallel()
	t.Run("timers.77 a bot moved to another model while its timer run hit the old one's limit is not held", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		r, err := wk.store.CreateRoutine(t.Context(), id, store.NewRoutine{
			Name: "Standup", Schedule: "daily 09:00", Prompt: "Read."})
		if err != nil {
			t.Fatal(err)
		}
		if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		for _, tt := range []struct {
			model string // what the bot moves to during the run, if any
			held  bool
		}{{"opus", false}, {"", true}} {
			c, err := wk.claim(t.Context(), id, store.KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("claim = %+v, %v, want the routine's run", c, err)
			}
			if tt.model != "" {
				if _, err := wk.store.UpdateBot(t.Context(), id, store.BotPatch{Model: &tt.model}, time.Now(), timers.Reslot); err != nil {
					t.Fatal(err)
				}
			}
			limit := &engine.APIError{Kind: _rateLimit, ResetsAt: time.Now().Add(time.Hour), Message: "limit"}
			if err := wk.end(t.Context(), c, limit); err != nil {
				t.Fatal(err)
			}
			next, err := wk.store.Claim(t.Context(), id, store.KindTimer)
			if err != nil || (next.RunID == 0) != tt.held {
				t.Errorf("moved to %q: claim = %+v, %v, want held %t", tt.model, next, err, tt.held)
			}
			if !tt.held { // put it back for the next case
				if err := wk.store.Defer(t.Context(), next.RunID, store.Wait{Until: time.Now()}); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
}

func TestEnd_offlineWait(t *testing.T) {
	t.Parallel()
	t.Run("timers.71 the tries of an offline routine note its missing skill once, and it no longer waits for a limit", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		b := newBot(wk, id)
		wk.waits, wk.bots = []time.Duration{0}, map[int64]*bot{id: b}
		wk.skills = skills.New(t.TempDir(), wk.log)
		// The chat lists the notices since its oldest message.
		if err := wk.store.AddMessage(t.Context(), id, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		r, err := wk.store.CreateRoutine(t.Context(), id, store.NewRoutine{
			Name: "Standup", Schedule: "daily 09:00", Prompt: "Read.", Skills: []string{"gone"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		outcomes := []string{}
		for try := range 4 {
			c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want the fire", c, err)
			}
			if said, err := wk.said(t.Context(), b, c); err != nil || !strings.Contains(said, "which is gone or broken") {
				t.Errorf("the run is told %q, %v, want the missing skill", said, err)
			}
			if try == 0 {
				err = wk.store.Defer(t.Context(), c.RunID, store.Wait{Until: time.Now(), Reason: _rateLimit})
			} else {
				err = wk.end(t.Context(), c, &engine.APIError{Kind: "server_error",
					Message: "API Error: Unable to connect to API (FailedToOpenSocket)"})
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := wk.store.Routine(t.Context(), id, "Standup")
			if err != nil {
				t.Fatal(err)
			}
			outcomes = append(outcomes, got.LastOutcome)
		}
		if want := []string{"waiting", "", "", ""}; !slices.Equal(outcomes, want) {
			t.Errorf("last outcomes %q after a limit and three offline tries, want %q", outcomes, want)
		}
		chat, err := wk.store.Chat(t.Context(), id, 10)
		if err != nil || len(chat.Notices) != 2 {
			t.Errorf("notices %+v, %v, want one from the limited try and one from the offline ones", chat.Notices, err)
		}
	})
}

func TestEnd_offlineNote(t *testing.T) {
	t.Parallel()
	t.Run("timers.74 a routine tells of one offline gap once, and a Run now, another routine, a deleted one's id and the next gap get their own note", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		wk.waits = []time.Duration{time.Minute}
		now, slots := time.Now(), 0
		offline := &engine.APIError{Kind: "server_error",
			Message: "API Error: Unable to connect to API (FailedToOpenSocket)"}
		routine := func(name string) store.Timer {
			t.Helper()
			r, err := wk.store.CreateRoutine(t.Context(), id, store.NewRoutine{
				Name: name, Schedule: "every 15m", Prompt: "Read.", Next: now.Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		routine("Poll")
		standup := routine("Standup")
		// gaveUp fires the routine for a slot too old to wait for and ends its run with no internet.
		gaveUp := func(name string, runNow bool) {
			t.Helper()
			slots++
			slot := now.Add(time.Duration(slots-100) * time.Hour)
			r, err := wk.store.Routine(t.Context(), id, name)
			if err != nil {
				t.Fatal(err)
			}
			if runNow {
				err = wk.store.RunNow(t.Context(), id, r.ID, slot)
			} else {
				_, err = wk.store.UpdateRoutine(t.Context(), id, r.ID, store.RoutinePatch{Next: &slot})
				if err == nil {
					_, err = wk.store.FireDue(t.Context(), id, time.Now(), func(store.Timer, string, time.Time) (store.Due, error) {
						return store.Due{Slot: slot, Fire: true, Next: now.Add(time.Hour)}, nil
					})
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want the fire", c, err)
			}
			if err := wk.end(t.Context(), c, offline); err != nil {
				t.Fatal(err)
			}
			if r, err = wk.store.Routine(t.Context(), id, name); err != nil || r.LastOutcome != "failed" {
				t.Errorf("%s: last outcome %q, %v, want failed", name, r.LastOutcome, err)
			}
		}
		notes := func(after string, want int) {
			t.Helper()
			chat, err := wk.store.Chat(t.Context(), id, 100)
			if err != nil {
				t.Fatal(err)
			}
			got := 0
			for _, m := range chat.Messages {
				if m.Brief != nil && m.Brief.Error == "Couldn't run: "+_offlineLine {
					got++
				}
			}
			if got != want {
				t.Errorf("%d notes after %s, want %d", got, after, want)
			}
		}

		chat := func(msg string) store.Claim {
			t.Helper()
			if err := wk.store.AddMessage(t.Context(), id, msg, "hello"); err != nil {
				t.Fatal(err)
			}
			c, err := wk.store.Claim(t.Context(), id, store.KindChat)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want the message", c, err)
			}
			return c
		}
		replied := func(c store.Claim) {
			t.Helper()
			time.Sleep(2 * time.Millisecond) // times are stored in ms
			if err := wk.store.Commit(t.Context(), c.RunID, "hello", "Hi.", store.Meta{}, store.Session{}); err != nil {
				t.Fatal(err)
			}
		}

		for range 3 {
			gaveUp("Poll", false)
		}
		notes("three slots offline", 1)
		replied(chat("m1")) // as a tidy with nothing to do ends well, with no call to Claude
		gaveUp("Poll", false)
		notes("a run that needed no internet, then a slot", 1)
		gaveUp("Standup", false)
		notes("another routine's slot", 2)
		if err := wk.store.DeleteTimer(t.Context(), id, standup.ID); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // Retro must be newer than Standup's fire
		if r := routine("Retro"); r.ID != standup.ID {
			t.Fatalf("Retro has id %d, want the deleted routine's %d", r.ID, standup.ID)
		}
		gaveUp("Retro", false)
		notes("a new routine with a deleted one's id", 3)

		poll, err := wk.store.Routine(t.Context(), id, "Poll")
		if err != nil {
			t.Fatal(err)
		}
		if err := wk.store.RunNow(t.Context(), id, poll.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		asked, err := wk.store.Claim(t.Context(), id, store.KindTimer)
		if err != nil || asked.RunID == 0 {
			t.Fatalf("Claim = %+v, %v, want the Run now", asked, err)
		}
		if err := wk.end(t.Context(), asked, offline); err != nil {
			t.Fatal(err)
		}
		c := chat("m2")
		gaveUp("Poll", false)
		notes("a slot that took the place of a Run now", 4)
		if err := wk.store.AddRunUSD(t.Context(), c.RunID, 0.01); err != nil {
			t.Fatal(err)
		}
		replied(c)
		gaveUp("Poll", false)
		gaveUp("Poll", false)
		notes("a reply from Claude, then two slots offline", 5)
		gaveUp("Poll", true)
		notes("a Run now", 6)
	})
}

func TestEnd_noInternet(t *testing.T) {
	t.Parallel()
	// claude 2.1's own words; of those it waits on, the ones with no E code were only read in its binary.
	const asleep = "API Error: Connection lost while your computer was asleep"
	for _, tt := range []struct {
		message  string
		followup bool
		late     time.Duration // how long ago the fire was due
		offline  bool
	}{
		{message: "API Error: Connection refused — a firewall or proxy may be blocking it (ECONNREFUSED)", offline: true},
		{message: "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)", offline: true},
		{message: "API Error: Can't reach the API server — check your internet or DNS (EAI_AGAIN)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (ENETUNREACH)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (ENETDOWN)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (EHOSTUNREACH)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (EHOSTDOWN)", offline: true},
		{message: "API Error: Unable to connect to API (FailedToOpenSocket)", offline: true},
		{message: "API Error: Unable to connect to API. Check your internet connection", offline: true},
		{message: asleep, followup: true, late: 72 * time.Hour, offline: true},
		{message: asleep, late: 13 * time.Hour},
		{message: "API Error: Connection dropped (ECONNRESET). Check the gateway set in ANTHROPIC_BASE_URL, then try again."},
		{message: "API Error: 500 status code (no body). This is a server-side issue, usually temporary — try again in a moment."},
		{message: "API Error: 503 Check your internet connection and retry. This is a server-side issue, usually temporary — try again in a moment."},
		{message: "Request timed out. If the API is slow to answer, or a proxy or gateway holds responses, set API_TIMEOUT_MS above 8000."},
		{message: "Request timed out. Check your internet connection and proxy settings"},
	} {
		kind := api.TimerRoutine
		if tt.followup {
			kind = api.TimerFollowup
		}
		t.Run("timers.70 "+kind+" "+tt.message, func(t *testing.T) {
			t.Parallel()
			wk, id := worker(t)
			wk.waits = []time.Duration{0}
			r, err := wk.store.CreateRoutine(t.Context(), id,
				store.NewRoutine{Name: "Standup", Schedule: "daily 09:00", Prompt: "Read."})
			if err != nil {
				t.Fatal(err)
			}
			if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now().Add(-tt.late)); err != nil {
				t.Fatal(err)
			}
			// One server-error wait, so a second server error ends the fire.
			for range 2 {
				c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
				if err != nil || c.RunID == 0 {
					t.Fatalf("Claim = %+v, %v, want the fire", c, err)
				}
				if tt.followup {
					c.Timer.Kind, c.Timer.Schedule = api.TimerFollowup, ""
				}
				if err := wk.end(t.Context(), c, &engine.APIError{Kind: "server_error", Message: tt.message}); err != nil {
					t.Fatal(err)
				}
			}
			c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
			if err != nil {
				t.Fatal(err)
			}
			if waits := c.RunID != 0 && c.Waits == 0; waits != tt.offline {
				t.Errorf("after two tries the fire waits with no server-error wait used: %t, want %t", waits, tt.offline)
			}
			if tt.offline {
				return
			}
			chat, err := wk.store.Chat(t.Context(), id, 10)
			if err != nil {
				t.Fatal(err)
			}
			want := "Couldn't run: Claude's servers kept failing; it runs again at its next time."
			if len(chat.Messages) != 1 || chat.Messages[0].Brief.Error != want {
				t.Errorf("messages %+v, want one brief saying %q", chat.Messages, want)
			}
		})
	}
}
