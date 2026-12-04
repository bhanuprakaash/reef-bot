package store

import (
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

	t.Run("a slot that comes due while its fire waits unclaimed makes no second fire", func(t *testing.T) {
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

	t.Run("pausing a routine drops its queued fire", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		paused := true
		if _, err := s.UpdateRoutine(t.Context(), bot, r.ID, RoutinePatch{Paused: &paused}); err != nil {
			t.Fatal(err)
		}
		if c, err := s.Claim(t.Context(), bot); err != nil || c.RunID != 0 {
			t.Errorf("Claim = run %d, %v; want nothing to run", c.RunID, err)
		}
	})

	t.Run("deleting a routine drops its queued fire", func(t *testing.T) {
		t.Parallel()
		s, bot, r := routine(t)
		if err := s.DeleteTimer(t.Context(), bot, r.ID); err != nil {
			t.Fatal(err)
		}
		if c, err := s.Claim(t.Context(), bot); err != nil || c.RunID != 0 {
			t.Errorf("Claim = run %d, %v; want nothing to run", c.RunID, err)
		}
	})

	t.Run("a fire put back with a card from its first try is dropped by a pause or a delete", func(t *testing.T) {
		t.Parallel()
		for _, drop := range []string{"pause", "delete"} {
			s, bot, r := routine(t)
			c, err := s.Claim(t.Context(), bot)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			proposed(t, s, c.RunID, "Ravi, can you swap on-call?")
			if err := s.Defer(t.Context(), c.RunID, Wait{Until: now.Add(time.Hour), Reason: "rate_limit"}); err != nil {
				t.Fatal(err)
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
	c, err := s.Claim(t.Context(), bot)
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
