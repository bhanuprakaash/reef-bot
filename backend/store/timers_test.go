package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// every30 is the rule of an `every 30m` routine: its slot fires, and the next is 30 minutes on.
func every30(t Timer, _ string, _ time.Time) (Due, error) {
	return Due{Slot: t.Next, Fire: true, Next: t.Next.Add(30 * time.Minute)}, nil
}

func queuedFires(t *testing.T, s *Store, botID int64) int {
	t.Helper()
	var n int
	err := s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM events
		WHERE bot_id = ? AND source = 'timer' AND run_id IS NULL`, botID).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFireDue_queuedFire(t *testing.T) {
	t.Parallel()
	now := time.Now().Truncate(time.Minute)
	routine := func(t *testing.T) (*Store, int64, Timer) {
		s, bot := openBot(t)
		r, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
			Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
			t.Fatal(err)
		}
		if n := queuedFires(t, s, bot); n != 1 {
			t.Fatalf("%d fires queued, want 1", n)
		}
		return s, bot, r
	}

	t.Run("timers.47 a slot that comes due while its fire waits unclaimed makes no second fire", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		later := now.Add(31 * time.Minute) // the run waits out a rate limit past the next slot
		if _, err := s.FireDue(t.Context(), bot, later, every30); err != nil {
			t.Fatal(err)
		}
		if n := queuedFires(t, s, bot); n != 1 {
			t.Errorf("%d fires queued, want 1", n)
		}
		got, err := s.Timer(t.Context(), bot, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if want := now.Add(59 * time.Minute); !got.Next.Equal(want) {
			t.Errorf("next slot %s, want it moved on to %s", got.Next, want)
		}
	})

	putBack := func(t *testing.T, s *Store, bot int64, waits ...Wait) {
		t.Helper()
		for _, w := range waits {
			c, err := s.Claim(t.Context(), bot, KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			w.Until = time.Now().Add(-time.Second)
			if err := s.Defer(t.Context(), c.RunID, w); err != nil {
				t.Fatal(err)
			}
		}
	}
	nextSlot := func(t *testing.T, s *Store, bot int64, want time.Time) {
		t.Helper()
		if _, err := s.FireDue(t.Context(), bot, now.Add(31*time.Minute), every30); err != nil {
			t.Fatal(err)
		}
		if n := queuedFires(t, s, bot); n != 1 {
			t.Errorf("%d fires queued, want 1", n)
		}
		c, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		if !c.Timer.Due.Equal(want) {
			t.Errorf("the waiting fire is due at %s, want %s", c.Timer.Due, want)
		}
	}

	t.Run("timers.71 a slot that comes due while its fire waits for the internet takes its place", func(t *testing.T) {
		t.Parallel()
		s, bot, _ := routine(t)
		putBack(t, s, bot, Wait{Reason: "offline", Offline: true})
		nextSlot(t, s, bot, now.Add(29*time.Minute))
		chat, err := s.Chat(t.Context(), bot, 10)
		if err != nil || len(chat.Messages) != 0 {
			t.Errorf("messages %+v, %v; want none for the slot that gave way", chat.Messages, err)
		}
	})

	t.Run("timers.47 a slot that comes due while a rate limit holds its fire back makes no second fire, even after a wait for the internet", func(t *testing.T) {
		t.Parallel()
		for _, waits := range [][]Wait{
			{{Reason: "rate_limit"}},
			{{Reason: "offline", Offline: true}, {Reason: "rate_limit"}},
		} {
			s, bot, _ := routine(t)
			putBack(t, s, bot, waits...)
			nextSlot(t, s, bot, now.Add(-time.Minute))
		}
	})

	t.Run("timers.75 a run cut off after the next slot came due is not put back, and a Run now is", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name   string
			cutOff func(t *testing.T, s *Store, home string, run int64) *Store
		}{
			{"a server error", func(t *testing.T, s *Store, _ string, run int64) *Store {
				if err := s.Defer(t.Context(), run, Wait{Until: time.Now(), Reason: "server_error", ServerError: true}); err != nil {
					t.Fatal(err)
				}
				return s
			}},
			{"a quit", func(t *testing.T, s *Store, home string, _ int64) *Store {
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				return open(t, home)
			}},
		} {
			for _, runNow := range []bool{false, true} {
				home := t.TempDir()
				s := open(t, home)
				bots, err := s.Bots(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				bot := bots[0].ID
				r, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
					Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)})
				if err != nil {
					t.Fatal(err)
				}
				want := 1
				if runNow {
					want = 2
					err = s.RunNow(t.Context(), bot, r.ID, now)
				} else {
					_, err = s.FireDue(t.Context(), bot, now, every30)
				}
				if err != nil {
					t.Fatal(err)
				}
				c, err := s.Claim(t.Context(), bot, KindTimer)
				if err != nil || c.RunID == 0 {
					t.Fatalf("Claim = %+v, %v", c, err)
				}
				if _, err := s.FireDue(t.Context(), bot, now.Add(31*time.Minute), every30); err != nil {
					t.Fatal(err)
				}
				s = tt.cutOff(t, s, home, c.RunID)
				if n := queuedFires(t, s, bot); n != want {
					t.Errorf("%s, Run now %v: %d fires queued, want %d", tt.name, runNow, n, want)
				}
				if runNow {
					continue
				}
				if c, err = s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID == 0 || !c.Timer.Due.Equal(now.Add(29*time.Minute)) {
					t.Errorf("%s: claimed %+v, %v, want the later slot", tt.name, c, err)
				}
			}
		}
	})

	t.Run("timers.75 a slot that comes due while Reef is quit takes the place of a fire left from before, run or not", func(t *testing.T) {
		t.Parallel()
		for _, claimed := range []bool{true, false} {
			home := t.TempDir()
			s := open(t, home)
			bots, err := s.Bots(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			bot := bots[0].ID
			_, err = s.CreateRoutine(t.Context(), bot, NewRoutine{
				Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.FireDue(t.Context(), bot, now, every30); err != nil {
				t.Fatal(err)
			}
			if claimed {
				if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID == 0 {
					t.Fatalf("Claim = %+v, %v", c, err)
				}
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			nextSlot(t, open(t, home), bot, now.Add(29*time.Minute))
		}
	})

	t.Run("timers.75 a slot's fire goes back beside a Run now that was pressed before it", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		r, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
			Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now})
		if err != nil {
			t.Fatal(err)
		}
		if err = s.RunNow(t.Context(), bot, r.ID, now.Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
		first, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || first.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", first, err)
		}
		if _, err = s.FireDue(t.Context(), bot, now, every30); err != nil {
			t.Fatal(err)
		}
		// The slot's fire runs while the Run now waits for the internet.
		if err = s.Defer(t.Context(), first.RunID, Wait{Until: time.Now().Add(time.Hour), Offline: true}); err != nil {
			t.Fatal(err)
		}
		second, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || second.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", second, err)
		}
		if err = s.Defer(t.Context(), second.RunID, Wait{Until: time.Now(), Offline: true}); err != nil {
			t.Fatal(err)
		}
		if n := queuedFires(t, s, bot); n != 2 {
			t.Errorf("%d fires queued, want the Run now and the slot's", n)
		}
	})

	t.Run("timers.48 pausing a routine drops its queued fire", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		paused := true
		if _, err := s.UpdateRoutine(t.Context(), bot, r.ID, RoutinePatch{Paused: &paused}); err != nil {
			t.Fatal(err)
		}
		if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID != 0 {
			t.Errorf("Claim = run %d, %v; want nothing to run", c.RunID, err)
		}
	})

	t.Run("timers.48 deleting a routine drops its queued fire", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		if err := s.DeleteTimer(t.Context(), bot, r.ID); err != nil {
			t.Fatal(err)
		}
		if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID != 0 {
			t.Errorf("Claim = run %d, %v; want nothing to run", c.RunID, err)
		}
	})

	t.Run("timers.48 a fire put back with a card from its first try is dropped by a pause or a delete", func(t *testing.T) {
		t.Parallel()
		for _, drop := range []string{"pause", "delete"} {
			s, bot, r := routine(t)
			if err := s.AddMessage(t.Context(), bot, "m1", "hi"); err != nil {
				t.Fatal(err)
			}
			hi, err := s.Claim(t.Context(), bot, KindChat) // a chat run, then the fire
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Commit(t.Context(), hi.RunID, "hi", "Hello.", Meta{}, Session{}); err != nil {
				t.Fatal(err)
			}
			c, err := s.Claim(t.Context(), bot, KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			card := proposed(t, s, c.RunID, "Ravi, can you swap on-call?")
			if err := s.AddNotice(t.Context(), c.RunID, "save_memory", "people.md"); err != nil {
				t.Fatal(err)
			}
			if err := s.Defer(t.Context(), c.RunID, Wait{Until: now.Add(time.Hour), Reason: "rate_limit"}); err != nil {
				t.Fatal(err)
			}
			chat, err := s.Chat(t.Context(), bot, 50)
			if err != nil {
				t.Fatalf("%s: the chat while the fire waits: %v", drop, err)
			}
			if len(chat.Cards) != 1 || chat.Cards[0].ID != card.ID || chat.Cards[0].After != "" ||
				len(chat.Notices) != 1 || chat.Notices[0].After != "" {
				t.Errorf("%s: cards %+v, notices %+v; want the card and the notice at the end", drop,
					chat.Cards, chat.Notices)
			}
			if drop == "pause" {
				paused := true
				_, err = s.UpdateRoutine(t.Context(), bot, r.ID, RoutinePatch{Paused: &paused})
			} else {
				err = s.DeleteTimer(t.Context(), bot, r.ID)
			}
			if err != nil {
				t.Fatalf("%s: %v", drop, err)
			}
			if n := queuedFires(t, s, bot); n != 0 {
				t.Errorf("%s: %d fires still waiting, want 0", drop, n)
			}
		}
	})

	stop := func(t *testing.T, s *Store, bot int64, r Timer, drop string) {
		t.Helper()
		var err error
		if drop == "pause" {
			paused := true
			_, err = s.UpdateRoutine(t.Context(), bot, r.ID, RoutinePatch{Paused: &paused})
		} else {
			err = s.DeleteTimer(t.Context(), bot, r.ID)
		}
		if err != nil {
			t.Fatalf("%s: %v", drop, err)
		}
	}
	claimsNothing := func(t *testing.T, s *Store, bot int64, drop string) {
		t.Helper()
		if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID != 0 {
			t.Errorf("%s: Claim = run %d, %v; want nothing to run", drop, c.RunID, err)
		}
	}

	t.Run("timers.55 a rate limit, server error or lack of internet that ends the run of a routine paused or deleted meanwhile does not put the fire back", func(t *testing.T) {
		t.Parallel()
		for _, drop := range []string{"pause", "delete"} {
			for _, wait := range []Wait{{}, {ServerError: true}, {Offline: true}} {
				s, bot, r := routine(t)
				c, err := s.Claim(t.Context(), bot, KindTimer)
				if err != nil || c.RunID == 0 {
					t.Fatalf("%s: Claim = %+v, %v", drop, c, err)
				}
				stop(t, s, bot, r, drop)
				wait.Until, wait.Reason = time.Now().Add(-time.Second), "api error"
				if err := s.Defer(t.Context(), c.RunID, wait); err != nil {
					t.Fatalf("%s: %v", drop, err)
				}
				claimsNothing(t, s, bot, drop)
				if drop == "pause" {
					if outcome, _ := outcomeOf(t, s, bot, r.ID); outcome != "" {
						t.Errorf("%s, wait %+v: last outcome %q, want none", drop, wait, outcome)
					}
				}
			}
		}
	})

	t.Run("timers.55 a failure that ends the run of a routine paused meanwhile gives it no outcome and no brief", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		c, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		stop(t, s, bot, r, "pause")
		if err := s.FailTimer(t.Context(), c.RunID, "boom", Said{Error: "Couldn't run: boom"}); err != nil {
			t.Fatal(err)
		}
		chat, err := s.Chat(t.Context(), bot, 10)
		if err != nil || len(chat.Messages) != 0 {
			t.Errorf("messages %+v, %v; want none", chat.Messages, err)
		}
		if outcome, _ := outcomeOf(t, s, bot, r.ID); outcome != "" {
			t.Errorf("last outcome %q, want none", outcome)
		}
	})

	t.Run("timers.55 a restart that ends the run of a routine paused or deleted meanwhile does not put the fire back", func(t *testing.T) {
		t.Parallel()
		for _, drop := range []string{"pause", "delete"} {
			s, bot, r := routine(t)
			if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID == 0 {
				t.Fatalf("%s: Claim = %+v, %v", drop, c, err)
			}
			stop(t, s, bot, r, drop)
			if err := recoverRuns(t.Context(), s.db); err != nil {
				t.Fatal(err)
			}
			claimsNothing(t, s, bot, drop)
		}
	})

	t.Run("timers.55 a restart that spends the fire of a routine paused meanwhile gives it no outcome and no brief", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		for i := range 3 {
			if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			if i == 2 {
				stop(t, s, bot, r, "pause")
			}
			if err := recoverRuns(t.Context(), s.db); err != nil {
				t.Fatal(err)
			}
		}
		chat, err := s.Chat(t.Context(), bot, 10)
		if err != nil || len(chat.Messages) != 0 {
			t.Errorf("messages %+v, %v; want none", chat.Messages, err)
		}
		if outcome, _ := outcomeOf(t, s, bot, r.ID); outcome != "" {
			t.Errorf("last outcome %q, want none", outcome)
		}
	})

	t.Run("timers.55 a Run now fire of a paused routine is put back by a rate limit", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		stop(t, s, bot, r, "pause")
		if err := s.RunNow(t.Context(), bot, r.ID, now); err != nil {
			t.Fatal(err)
		}
		c, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		wait := Wait{Until: time.Now().Add(-time.Second), Reason: "rate_limit"}
		if err := s.Defer(t.Context(), c.RunID, wait); err != nil {
			t.Fatal(err)
		}
		if again, err := s.Claim(t.Context(), bot, KindTimer); err != nil || again.RunID == 0 {
			t.Errorf("Claim = %+v, %v; want the fire again", again, err)
		}
		if outcome, _ := outcomeOf(t, s, bot, r.ID); outcome != "waiting" {
			t.Errorf("last outcome %q, want waiting", outcome)
		}
	})
}

func TestFireDue_goneBot(t *testing.T) {
	t.Parallel()

	t.Run("timers.51 a bot deleted after the pass listed it has nothing to fire and no error", func(t *testing.T) {
		t.Parallel()
		now := time.Now().Truncate(time.Minute)
		s, bot := openBot(t)
		_, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
			Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteBot(t.Context(), bot); err != nil {
			t.Fatal(err)
		}
		f, err := s.FireDue(t.Context(), bot, now, every30)
		if err != nil || f.Moved {
			t.Errorf("FireDue of the deleted bot = %+v, %v; want nothing moved and no error", f, err)
		}
	})
}

func TestClaim_kinds(t *testing.T) {
	t.Parallel()
	t.Run("timers.3 a chat run takes the owner's message with the card outcome, a timer run only the oldest fire", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		now := time.Now()
		first := claimed(t, s, bot, "m0", "tell eng")
		card := proposed(t, s, first.RunID, "A")
		if err := s.Commit(ctx, first.RunID, "tell eng", "Card's up.", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}
		if _, moved, err := s.MoveCard(ctx, bot, card.ID, "pending", "discarded", "", "", told); err != nil || !moved {
			t.Fatalf("MoveCard = %v, %v", moved, err)
		}
		for _, name := range []string{"First", "Second"} {
			_, err := s.CreateRoutine(ctx, bot, NewRoutine{
				Name: name, Schedule: "every 30m", Prompt: "Poll.", Next: now.Add(-time.Minute)})
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.FireDue(ctx, bot, now, every30); err != nil {
			t.Fatal(err)
		}
		if err := s.AddMessage(ctx, bot, "m1", "hello"); err != nil {
			t.Fatal(err)
		}

		timer, err := s.Claim(ctx, bot, KindTimer)
		if err != nil || timer.Timer == nil || timer.Timer.Name != "First" || len(timer.Events) != 1 {
			t.Fatalf("timer Claim = %+v, %v, want the first fire alone", timer, err)
		}
		chat, err := s.Claim(ctx, bot, KindChat)
		if err != nil || chat.Timer != nil || len(chat.Events) != 2 ||
			chat.Events[0].Source != "card" || chat.Events[0].Text != "discarded A" ||
			chat.Events[1].Text != "hello" {
			t.Fatalf("chat Claim = %+v, %v, want the card outcome, then the message", chat, err)
		}
		var open []string
		rows, err := s.db.QueryContext(ctx, "SELECT kind FROM runs WHERE ended_at IS NULL ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var kind string
			if err := rows.Scan(&kind); err != nil {
				t.Fatal(err)
			}
			open = append(open, kind)
		}
		if !slices.Equal(open, []string{KindTimer, KindChat}) {
			t.Errorf("open runs %v, want a timer run and a chat run at once", open)
		}
		if _, err := s.Claim(ctx, bot, KindTimer); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Errorf("a second open timer run gave %v, want the unique index to refuse it", err)
		}
	})
}

func TestOpen_restartedFire(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	s := open(t, home)
	bots, err := s.Bots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bot := bots[0].ID
	now := time.Now().Truncate(time.Minute)
	if _, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
		Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	fire := func(at time.Time) {
		t.Helper()
		if _, err := s.FireDue(t.Context(), bot, at, every30); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() int64 {
		t.Helper()
		c, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		return c.RunID
	}
	tell := func() {
		t.Helper()
		if err := s.CommitTimer(t.Context(), claim(), "", &Said{Reply: "Two PRs."}, Wrote{}, Meta{}); err != nil {
			t.Fatal(err)
		}
	}

	fire(now)
	// Put back by a rate limit, so no try of it was cut off.
	wait := Wait{Until: now.Add(-time.Second), Reason: "rate_limit"}
	if err := s.Defer(t.Context(), claim(), wait); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, home)
	tell()
	fire(now.Add(31 * time.Minute))
	// A limit still holds this one as Reef opens again.
	wait.Until = time.Now().Add(time.Hour)
	if err := s.Defer(t.Context(), claim(), wait); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, home)
	if _, err := s.db.ExecContext(t.Context(), "UPDATE events SET not_before = NULL"); err != nil {
		t.Fatal(err)
	}
	tell()
	fire(now.Add(62 * time.Minute))
	tell()

	chat, err := s.Chat(t.Context(), bot, 10)
	if err != nil || len(chat.Messages) != 3 {
		t.Fatalf("messages %+v, %v; want three briefs", chat.Messages, err)
	}
	var got []bool
	for _, m := range chat.Messages {
		got = append(got, m.Brief.Restarted)
	}
	if want := []bool{true, false, false}; !slices.Equal(got, want) {
		t.Errorf("briefs.28 restarted = %v for a fire ready to run as Reef closed, one a limit held and one made after, want %v",
			got, want)
	}
}

func TestCommitTimer_blankName(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	now := time.Now()
	if _, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
		Name: "", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(t.Context(), bot, KindTimer)
	if err != nil || c.Timer == nil {
		t.Fatalf("Claim = %+v, %v", c, err)
	}
	if err := s.CommitTimer(t.Context(), c.RunID, "the timer's prompt", &Said{Reply: "Lena is waiting."},
		Wrote{}, Meta{}); err != nil {
		t.Fatal(err)
	}
	ex, err := s.Exchanges(t.Context(), bot, 5)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Exchange{Say: "the timer's prompt", Reply: "Lena is waiting.", Label: `Routine ""`}); len(ex) != 1 || ex[0] != want {
		t.Errorf("Exchanges = %+v, want the brief as a timer's, %+v", ex, want)
	}
	bots, err := s.Bots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if bots[0].LastBrief.IsZero() {
		t.Error("LastBrief is zero after a brief")
	}
}

func TestExchanges_closed(t *testing.T) {
	t.Parallel()
	t.Run("briefs.39 the model is told a brief's Closed lines above its text, as read from outside", func(t *testing.T) {
		s, bot := openBot(t)
		now := time.Now()
		for _, name := range []string{"First", "Second", "Third", "Fourth"} {
			if _, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
				Name: name, Schedule: "every 30m", Prompt: "Poll.", Next: now.Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
			t.Fatal(err)
		}
		claim := func() int64 {
			t.Helper()
			c, err := s.Claim(t.Context(), bot, KindTimer)
			if err != nil || c.Timer == nil {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			return c.RunID
		}
		commit := func(said *Said, w Wrote) {
			t.Helper()
			if err := s.CommitTimer(t.Context(), claim(), "", said, w, Meta{}); err != nil {
				t.Fatal(err)
			}
		}
		commit(&Said{Reply: "Three wait for you."}, Wrote{Items: []Item{
			{ID: "gmail:t_lena", Summary: "Lena waits for the invoice", Status: "open"},
			{ID: "gmail:t_p99", Summary: "p99 on /charge", Status: "open"},
			{ID: "gmail:t_ops", Summary: "deploy froze", Status: "open"},
		}})
		commit(nil, Wrote{Items: []Item{{ID: "gmail:t_lena", Summary: "Lena has the invoice", Status: "resolved"}}})
		commit(&Said{Reply: "That's the rest."}, Wrote{Items: []Item{
			{ID: "gmail:t_ops", Summary: "The deploy went out", Status: "resolved"},
			{ID: "gmail:t_p99", Summary: "p99 is back to normal", Status: "resolved"}}})
		if err := s.FailTimer(t.Context(), claim(), "boom", Said{Error: "Couldn't run: boom"}); err != nil {
			t.Fatal(err)
		}

		want := []Exchange{
			{Reply: "Three wait for you.", Label: `Routine "First"`},
			{Reply: "Closed: Lena has the invoice", Label: `Routine "Second"`, Outside: true},
			{Reply: "Closed: p99 is back to normal\nClosed: The deploy went out\n\nThat's the rest.", Label: `Routine "Third"`, Outside: true},
		}
		mark, err := s.BriefMark(t.Context(), bot)
		if err != nil {
			t.Fatal(err)
		}
		since, err := s.BriefsSince(t.Context(), bot, 0, mark)
		if err != nil || !slices.Equal(since, want) {
			t.Errorf("BriefsSince = %+v, %v, want %+v", since, err, want)
		}
		recent, err := s.Exchanges(t.Context(), bot, 5)
		if err != nil || !slices.Equal(recent, want) {
			t.Errorf("Exchanges = %+v, %v, want %+v", recent, err, want)
		}
	})
}

func TestChat_briefsWithOneSeq(t *testing.T) {
	t.Parallel()
	t.Run("timers.32 briefs written with no event between sit in the order written, the last as the preview", func(t *testing.T) {
		s, bot := openBot(t)
		now := time.Now()
		for _, name := range []string{"First", "Second"} {
			if _, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
				Name: name, Schedule: "every 30m", Prompt: "Poll.", Next: now.Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
			t.Fatal(err)
		}
		for i := range 2 { // one run at a time, with no event between their commits
			c, err := s.Claim(t.Context(), bot, KindTimer)
			if err != nil || c.Timer == nil {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			if err := s.CommitTimer(t.Context(), c.RunID, "", &Said{Reply: fmt.Sprintf("Brief %d.", i)},
				Wrote{}, Meta{}); err != nil {
				t.Fatal(err)
			}
		}
		chat, err := s.Chat(t.Context(), bot, 50)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range chat.Messages {
			got = append(got, m.Text)
		}
		if want := []string{"Brief 0.", "Brief 1."}; !slices.Equal(got, want) {
			t.Errorf("the chat has %q, want the brief written first first, %q", got, want)
		}
		bots, err := s.Bots(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if bots[0].Preview != "Brief 1." {
			t.Errorf("preview %q, want the brief written last, %q", bots[0].Preview, "Brief 1.")
		}
	})
}

func TestUpdateRoutine_returnsTheRoutine(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	r, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
		Name: "Poll", Schedule: "every 30m", Prompt: "Poll.", Next: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	paused := true
	got, err := s.UpdateRoutine(t.Context(), bot, r.ID, RoutinePatch{Paused: &paused})
	if err != nil || got.ID != r.ID || got.Name != "Poll" || !got.Paused {
		t.Errorf("UpdateRoutine = %+v, %v, want the paused routine %d", got, err, r.ID)
	}
}

func TestTimers_lookup(t *testing.T) {
	t.Run("timers.63 reading a bot's timers looks their events up by run, never through all its past fires", func(t *testing.T) {
		s, bot := openBot(t)
		rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN SELECT "+_timerColumns+
			" FROM timers WHERE bot_id = ?", bot)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var lookups int
		for rows.Next() {
			var id, parent, unused int
			var step string
			if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(step, " e ") {
				continue
			}
			lookups++
			if !strings.Contains(step, "events_run (bot_id=? AND run_id=?") {
				t.Errorf("events are read with %q, want a lookup by bot_id and run_id", step)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if lookups != 3 {
			t.Errorf("%d reads of events, want 3", lookups)
		}
	})
}

func TestTimers_running(t *testing.T) {
	t.Parallel()
	t.Run("timers.57 a routine is running from Run now until its run ends, and not while a rate limit holds its fire back", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		routine, err := s.CreateRoutine(ctx, bot, NewRoutine{Name: "Poll", Schedule: "every 30m", Prompt: "Poll.",
			Next: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		want := func(when string, running bool) {
			t.Helper()
			ts, err := s.Timers(ctx, bot)
			if err != nil || len(ts) != 1 || (ts[0].Queued || ts[0].Running) != running {
				t.Errorf("%s: %+v, %v, want running %v", when, ts, err, running)
			}
		}
		want("made", false)
		if err := s.RunNow(ctx, bot, routine.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		want("Run now", true)
		c, err := s.Claim(ctx, bot, KindTimer)
		if err != nil {
			t.Fatal(err)
		}
		want("claimed", true)
		if _, err := s.db.ExecContext(ctx, "UPDATE runs SET ended_at = 1 WHERE id = ?", c.RunID); err != nil {
			t.Fatal(err)
		}
		want("ended", false)
		if _, err := s.db.ExecContext(ctx, "UPDATE events SET run_id = NULL, not_before = 1 WHERE run_id = ?", c.RunID); err != nil {
			t.Fatal(err)
		}
		want("put back by a rate limit", false)
		if ts, err := s.Timers(ctx, bot); err != nil || !ts[0].RetryAt.Equal(time.UnixMilli(1)) {
			t.Errorf("put back: %+v, %v, want it to run again at 1 ms", ts, err)
		}
	})

	t.Run("timers.57 a routine that gets the id of one deleted while it ran is not running", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		n := NewRoutine{Name: "Poll", Schedule: "every 30m", Prompt: "Poll.", Next: time.Now().Add(time.Hour)}
		old, err := s.CreateRoutine(ctx, bot, n)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.RunNow(ctx, bot, old.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		if c, err := s.Claim(ctx, bot, KindTimer); err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		if err := s.DeleteTimer(ctx, bot, old.ID); err != nil {
			t.Fatal(err)
		}
		n.Name = "Digest"
		made, err := s.CreateRoutine(ctx, bot, n)
		if err != nil || made.ID != old.ID {
			t.Fatalf("CreateRoutine = %+v, %v, want the deleted one's id %d", made, err, old.ID)
		}
		if made.Running || made.Queued || !made.RetryAt.IsZero() {
			t.Errorf("%+v, want it not running, queued or waiting", made)
		}
	})
}

func TestDefer_offline(t *testing.T) {
	t.Parallel()
	t.Run("timers.70 quits during tries over a long outage lose no follow-up, and a fire waits for the internet until its run reaches Claude", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := open(t, home)
		ctx := t.Context()
		bots, err := s.Bots(ctx)
		if err != nil || len(bots) != 1 {
			t.Fatalf("Bots = %v, %v", bots, err)
		}
		bot := bots[0].ID
		err = inTx(ctx, s.db, func(tx *sql.Tx) error {
			_, err := insertFollowup(ctx, tx, bot, NewFollowup{Name: "call-bank", Prompt: "Call the bank.", At: time.Now()})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.FireDue(ctx, bot, time.Now(), func(t Timer, _ string, _ time.Time) (Due, error) {
			return Due{Slot: t.Next, Fire: true}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		claim := func(offline bool) Claim {
			t.Helper()
			c, err := s.Claim(ctx, bot, KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want the fire", c, err)
			}
			if c.Timer.Offline != offline {
				t.Errorf("claimed fire waited for the internet: %t, want %t", c.Timer.Offline, offline)
			}
			return c
		}
		for i := range 4 {
			c := claim(i > 0)
			wait := Wait{Until: time.Now().Add(-time.Second), Reason: "offline", Offline: true}
			if err := s.Defer(ctx, c.RunID, wait); err != nil {
				t.Fatal(err)
			}
			claim(true)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = open(t, home)
		}
		if err := s.BackOnline(ctx, claim(true).RunID); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = open(t, home)
		claim(false)
	})
}

func TestTimers_waitingFollowup(t *testing.T) {
	t.Parallel()
	t.Run("timers.69 a follow-up stays listed while its fire waits or runs, and not once it is cancelled", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		var f Timer
		err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
			f, err = insertFollowup(ctx, tx, bot, NewFollowup{Name: "check-ravi", Prompt: "Did Ravi reply?", At: time.Now()})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.FireDue(ctx, bot, time.Now(), func(t Timer, _ string, _ time.Time) (Due, error) {
			return Due{Slot: t.Next, Fire: true}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		listed := func(when string, want int) {
			t.Helper()
			if ts, err := s.Timers(ctx, bot); err != nil || len(ts) != want {
				t.Errorf("%s: %+v, %v, want %d listed", when, ts, err, want)
			}
		}
		listed("due", 1)
		c, err := s.Claim(ctx, bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = run %d, %v", c.RunID, err)
		}
		listed("running", 1)
		if err := s.Defer(ctx, c.RunID, Wait{Until: time.Now().Add(time.Hour), Reason: "rate limited"}); err != nil {
			t.Fatal(err)
		}
		listed("put back by a rate limit", 1)
		if err := s.DeleteTimer(ctx, bot, f.ID); err != nil {
			t.Fatal(err)
		}
		listed("cancelled", 0)
		if got, err := s.Timer(ctx, bot, f.ID); err != nil || got.Queued || got.Running || !got.RetryAt.IsZero() {
			t.Errorf("cancelled: %+v, %v, want nothing of it waiting or running", got, err)
		}
	})
}

func TestDeleteTimer_running(t *testing.T) {
	t.Parallel()
	t.Run("timers.68 a follow-up cancelled while it runs posts nothing, is not listed, and is not put back", func(t *testing.T) {
		for _, end := range []string{"offline", "a reply"} {
			s, bot := openBot(t)
			ctx := t.Context()
			var f Timer
			err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
				f, err = insertFollowup(ctx, tx, bot, NewFollowup{Name: "check-ravi", Prompt: "Did Ravi reply?", At: time.Now()})
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.FireDue(ctx, bot, time.Now(), func(t Timer, _ string, _ time.Time) (Due, error) {
				return Due{Slot: t.Next, Fire: true}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			claim := func() Claim {
				t.Helper()
				c, err := s.Claim(ctx, bot, KindTimer)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			if err := s.Defer(ctx, claim().RunID, Wait{Until: time.Now().Add(-time.Second), Reason: "offline", Offline: true}); err != nil {
				t.Fatal(err)
			}
			c := claim()
			if err := s.DeleteTimer(ctx, bot, f.ID); err != nil {
				t.Fatalf("DeleteTimer = %v, want it cancelled", err)
			}
			if err := s.DeleteTimer(ctx, bot, f.ID); !errors.Is(err, ErrFollowupOver) {
				t.Errorf("a second DeleteTimer = %v, want ErrFollowupOver", err)
			}
			if ts, err := s.Timers(ctx, bot); err != nil || len(ts) != 0 {
				t.Errorf("listed %+v, %v, want none", ts, err)
			}
			if end == "offline" {
				err = s.Defer(ctx, c.RunID, Wait{Until: time.Now().Add(-time.Second), Reason: "offline", Offline: true})
			} else {
				err = s.CommitTimer(ctx, c.RunID, "", &Said{Reply: "Call the bank."}, Wrote{}, Meta{})
			}
			if err != nil {
				t.Fatal(err)
			}
			if chat, err := s.Chat(ctx, bot, 10); err != nil || len(chat.Messages) != 0 {
				t.Errorf("messages %+v, %v, want none", chat.Messages, err)
			}
			if c := claim(); c.RunID != 0 {
				t.Errorf("run %d claimed, want nothing to run", c.RunID)
			}
		}
	})
}

func TestDeleteTimer(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	at := time.Now().Add(time.Hour)
	r, err := s.CreateRoutine(ctx, bot, NewRoutine{Name: "Poll", Schedule: "every 30m", Prompt: "Poll.", Next: at})
	if err != nil {
		t.Fatal(err)
	}
	var f Timer
	err = inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		f, err = insertFollowup(ctx, tx, bot, NewFollowup{Name: "check-ravi", Prompt: "Did Ravi reply?", At: at})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	names := func() []string {
		t.Helper()
		timers, err := s.Timers(ctx, bot)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tm := range timers {
			out = append(out, tm.Name)
		}
		return out
	}
	if got, want := names(), []string{"Poll", "check-ravi"}; !slices.Equal(got, want) {
		t.Fatalf("timers %q, want %q", got, want)
	}
	if err := s.DeleteTimer(ctx, bot, r.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := names(), []string{"check-ravi"}; !slices.Equal(got, want) {
		t.Errorf("after deleting the routine: timers %q, want %q", got, want)
	}
	if err := s.DeleteTimer(ctx, bot, f.ID); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 0 {
		t.Errorf("after cancelling the follow-up: timers %q, want none", got)
	}
	if err := s.DeleteTimer(ctx, bot, 9999); !errors.Is(err, ErrNoTimer) {
		t.Errorf("DeleteTimer of an unknown id = %v, want ErrNoTimer", err)
	}
}
