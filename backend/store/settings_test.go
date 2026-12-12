package store

import (
	"slices"
	"testing"

	"reefbot/api"
)

func TestOpen_avatarVaries(t *testing.T) {
	t.Parallel()
	t.Run("avatar.1 a fresh home's avatar is one of the 12, picked at random", func(t *testing.T) {
		seen := map[string]bool{}
		for range 40 {
			s := open(t, t.TempDir())
			got, err := s.OwnerAvatar(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(api.Avatars, got) {
				t.Fatalf("avatar %q is not one of api.Avatars", got)
			}
			seen[got] = true
		}
		if len(seen) < 2 {
			t.Errorf("40 fresh homes all got %v, want a spread over the 12", seen)
		}
	})
}

// addTidyEvent inserts a bot's system tidy event: with a run, ended or open, or with none and
// notBefore when Defer put it back; queued has neither.
func addTidyEvent(t *testing.T, s *Store, bot, at int64, run, notBefore any) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO events (bot_id, source, source_id, payload, run_id, not_before, created_at)
		VALUES (?, 'timer', ?, '{"kind":"system"}', ?, ?, ?)`, bot, at, run, notBefore, at)
	if err != nil {
		t.Fatal(err)
	}
}

// addTidy inserts a tidy that ended at ended, failed with the error when it is not "".
func addTidy(t *testing.T, s *Store, bot, ended int64, failed string) {
	t.Helper()
	var errText any
	if failed != "" {
		errText = failed
	}
	res, err := s.db.ExecContext(t.Context(),
		"INSERT INTO runs (bot_id, started_at, ended_at, error) VALUES (?, ?, ?, ?)", bot, ended-1, ended, errText)
	if err != nil {
		t.Fatal(err)
	}
	run, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	addTidyEvent(t, s, bot, ended, run, nil)
}

func TestTidies(t *testing.T) {
	t.Parallel()

	t.Run("settings.10 Tidies gives each bot's latest tidy, so a bot that failed after an ok one is failed", func(t *testing.T) {
		s, first := openBot(t)
		second, err := s.CreateBot(t.Context(), NewBot{Name: "Two"}, "")
		if err != nil {
			t.Fatal(err)
		}
		addTidy(t, s, first, 1000, "")
		addTidy(t, s, second.ID, 2000, "")
		addTidy(t, s, second.ID, 3000, "boom")

		got, err := s.Tidies(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want := []api.BotTidy{
			{Bot: "Reef", State: api.TidyOK, At: 1000},
			{Bot: "Two", State: api.TidyFailed, At: 3000, Error: "boom"},
		}
		if !slices.Equal(got, want) {
			t.Errorf("Tidies = %+v, want %+v", got, want)
		}
	})

	t.Run("settings.24 each bot's latest tidy is ok, failed or retrying; a queued or running one counts for nothing", func(t *testing.T) {
		s, ok := openBot(t)
		mk := func(name string) int64 {
			t.Helper()
			b, err := s.CreateBot(t.Context(), NewBot{Name: name}, "")
			if err != nil {
				t.Fatal(err)
			}
			return b.ID
		}
		failed, retrying, queued := mk("Failed"), mk("Retrying"), mk("Queued")
		mk("None")
		addTidy(t, s, ok, 1000, "boom")
		addTidy(t, s, ok, 2000, "")
		addTidy(t, s, failed, 1000, "")
		addTidy(t, s, failed, 2000, "model error")
		addTidy(t, s, retrying, 1000, "")
		// What Defer leaves of a rate-limited run: the run ended with the reason, and its event waiting.
		if _, err := s.db.ExecContext(t.Context(),
			"INSERT INTO runs (bot_id, started_at, ended_at, error) VALUES (?, 1999, 2000, 'rate limited')", retrying); err != nil {
			t.Fatal(err)
		}
		addTidyEvent(t, s, retrying, 2000, nil, 5000)
		addTidy(t, s, queued, 1000, "")
		addTidyEvent(t, s, queued, 2000, nil, nil)
		res, err := s.db.ExecContext(t.Context(), "INSERT INTO runs (bot_id, started_at) VALUES (?, 2500)", queued)
		if err != nil {
			t.Fatal(err)
		}
		open, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		addTidyEvent(t, s, queued, 2500, open, nil)

		got, err := s.Tidies(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want := []api.BotTidy{
			{Bot: "Reef", State: api.TidyOK, At: 2000},
			{Bot: "Failed", State: api.TidyFailed, At: 2000, Error: "model error"},
			{Bot: "Retrying", State: api.TidyRetrying, At: 5000},
			{Bot: "Queued", State: api.TidyOK, At: 1000},
		}
		if !slices.Equal(got, want) {
			t.Errorf("Tidies = %+v, want %+v", got, want)
		}
	})
}
