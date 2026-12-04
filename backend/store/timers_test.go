package store

import (
	"testing"
	"time"
)

// every30 is the rule of an `every 30m` routine: its slot fires, and the next is 30 minutes on.
func every30(t Timer, _ string, now time.Time) (Due, error) {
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
}
