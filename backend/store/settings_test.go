package store

import (
	"slices"
	"testing"
	"time"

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

func TestTidyLast_latestSuccessfulOfAnyBot(t *testing.T) {
	t.Parallel()
	t.Run("settings.10 the daily tidy time is the latest tidy that did not fail, of any bot", func(t *testing.T) {
		s, first := openBot(t)
		second, err := s.CreateBot(t.Context(), NewBot{Name: "Two"}, "")
		if err != nil {
			t.Fatal(err)
		}
		tidy := func(bot, ended int64, failed bool) {
			t.Helper()
			var errText any
			if failed {
				errText = "boom"
			}
			res, err := s.db.ExecContext(t.Context(),
				"INSERT INTO runs (bot_id, started_at, ended_at, error) VALUES (?, ?, ?, ?)",
				bot, ended-1, ended, errText)
			if err != nil {
				t.Fatal(err)
			}
			run, err := res.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.db.ExecContext(t.Context(), `INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
				VALUES (?, 'timer', ?, '{"kind":"system"}', ?, ?)`, bot, ended, run, ended)
			if err != nil {
				t.Fatal(err)
			}
		}
		tidy(first, 1000, false)
		tidy(second.ID, 2000, false)
		tidy(first, 3000, true)

		got, err := s.TidyLast(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if want := time.UnixMilli(2000); !got.Equal(want) {
			t.Errorf("TidyLast = %v, want %v: the latest tidy that did not fail, of any bot", got, want)
		}
	})
}
