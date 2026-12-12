package store

import (
	"slices"
	"testing"
	"time"
)

// firedRoutine is a routine that has fired once, a minute after its slot.
func firedRoutine(t *testing.T, s *Store, bot int64) Timer {
	t.Helper()
	now := time.Now()
	r, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
		Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
		t.Fatal(err)
	}
	return r
}

func outcomeOf(t *testing.T, s *Store, bot, id int64) (string, bool) {
	t.Helper()
	got, err := s.Timer(t.Context(), bot, id)
	if err != nil {
		t.Fatal(err)
	}
	return got.LastOutcome, !got.LastOutcomeAt.IsZero()
}

func TestClaim_liveTimer(t *testing.T) {
	t.Parallel()
	t.Run("timers.53 a routine edited while its fire waits runs the edited prompt and skills", func(t *testing.T) {
		s, bot := openBot(t)
		r := firedRoutine(t, s, bot)
		prompt, skills := "Poll Slack and Gmail.", []string{"triage"}
		if _, err := s.UpdateRoutine(t.Context(), bot, r.ID, RoutinePatch{Prompt: &prompt, Skills: &skills}); err != nil {
			t.Fatal(err)
		}
		c, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || c.Timer == nil {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		if c.Timer.Prompt != prompt || !slices.Equal(c.Timer.Skills, skills) {
			t.Errorf("the run has prompt %q and skills %q, want %q and %q", c.Timer.Prompt, c.Timer.Skills, prompt, skills)
		}
	})
}

func TestRecoverRuns_spentFire(t *testing.T) {
	t.Parallel()
	t.Run("timers.52 a routine's fire cut off three times tells the owner once, however often recovery runs", func(t *testing.T) {
		s, bot := openBot(t)
		r := firedRoutine(t, s, bot)
		for range 3 {
			if c, err := s.Claim(t.Context(), bot, KindTimer); err != nil || c.Timer == nil {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			if err := recoverRuns(t.Context(), s.db); err != nil {
				t.Fatal(err)
			}
		}
		if err := recoverRuns(t.Context(), s.db); err != nil {
			t.Fatal(err)
		}
		chat, err := s.Chat(t.Context(), bot, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(chat.Messages) != 1 || chat.Messages[0].Brief == nil ||
			chat.Messages[0].Brief.Error != "Couldn't run: interrupted" || chat.Messages[0].Brief.Timer != r.ID {
			t.Fatalf("messages %+v, want one brief of the routine saying %q", chat.Messages, "Couldn't run: interrupted")
		}
		if outcome, at := outcomeOf(t, s, bot, r.ID); outcome != "failed" || !at {
			t.Errorf("last outcome %q (timed %t), want failed and timed", outcome, at)
		}
	})
}

func TestOutcomes(t *testing.T) {
	t.Parallel()
	t.Run("timers.54 told, quiet and failed are written by the run's end", func(t *testing.T) {
		for _, tt := range []struct {
			end  func(s *Store, runID int64) error
			want string
		}{
			{func(s *Store, id int64) error {
				return s.CommitTimer(t.Context(), id, "", &Said{Reply: "Two PRs."}, Wrote{}, Meta{})
			}, "told"},
			{func(s *Store, id int64) error { return s.CommitTimer(t.Context(), id, "", nil, Wrote{}, Meta{}) }, "quiet"},
			{func(s *Store, id int64) error {
				return s.FailTimer(t.Context(), id, "stopped", Said{Error: "Couldn't run: stopped"})
			}, "failed"},
		} {
			s, bot := openBot(t)
			r := firedRoutine(t, s, bot)
			c, err := s.Claim(t.Context(), bot, KindTimer)
			if err != nil || c.Timer == nil {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			if err := tt.end(s, c.RunID); err != nil {
				t.Fatal(err)
			}
			if outcome, at := outcomeOf(t, s, bot, r.ID); outcome != tt.want || !at {
				t.Errorf("last outcome %q (timed %t), want %s and timed", outcome, at, tt.want)
			}
		}
	})

	t.Run("timers.54 a rate limit puts the fire back as waiting, a server error does not", func(t *testing.T) {
		for _, tt := range []struct {
			serverError bool
			want        string
		}{{false, "waiting"}, {true, ""}} {
			s, bot := openBot(t)
			r := firedRoutine(t, s, bot)
			c, err := s.Claim(t.Context(), bot, KindTimer)
			if err != nil || c.Timer == nil {
				t.Fatalf("Claim = %+v, %v", c, err)
			}
			wait := Wait{Until: time.Now().Add(time.Hour), Reason: "rate_limit", ServerError: tt.serverError}
			if err := s.Defer(t.Context(), c.RunID, wait); err != nil {
				t.Fatal(err)
			}
			if outcome, _ := outcomeOf(t, s, bot, r.ID); outcome != tt.want {
				t.Errorf("after a wait with server error %t: last outcome %q, want %q", tt.serverError, outcome, tt.want)
			}
		}
	})

	t.Run("timers.54 a slot the rule skips is written as skipped and fires nothing", func(t *testing.T) {
		s, bot := openBot(t)
		now := time.Now()
		r, err := s.CreateRoutine(t.Context(), bot, NewRoutine{
			Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: now.Add(-time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		skip := func(t Timer, _ string, _ time.Time) (Due, error) {
			return Due{Slot: t.Next, Next: t.Next.Add(30 * time.Minute)}, nil
		}
		if _, err := s.FireDue(t.Context(), bot, now, skip); err != nil {
			t.Fatal(err)
		}
		if outcome, at := outcomeOf(t, s, bot, r.ID); outcome != "skipped" || !at {
			t.Errorf("last outcome %q (timed %t), want skipped and timed", outcome, at)
		}
		if n := queuedFires(t, s, bot); n != 0 {
			t.Errorf("%d fires queued, want none", n)
		}
	})
}
