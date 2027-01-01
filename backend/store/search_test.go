package store

import (
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestSearchChat(t *testing.T) {
	t.Parallel()

	t.Run("memory.46 a search gives the bot's own exchanges, those with more of the words first, then the newest", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		other, err := s.CreateBot(t.Context(), NewBot{Name: "Other"}, "Hi")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		say := func(bot int64, said, reply string) {
			t.Helper()
			n++
			if err := s.AddMessage(t.Context(), bot, strconv.Itoa(n), said); err != nil {
				t.Fatal(err)
			}
			c, err := s.Claim(t.Context(), bot, KindChat)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Commit(t.Context(), c.RunID, said, reply, Meta{}, Session{}); err != nil {
				t.Fatal(err)
			}
		}
		say(bot, "The plumber quoted 14,500 for the tap.", "Steep.")
		say(bot, "Call the PLUMBER tomorrow.", "Noted.")
		say(bot, "ÉMILE fixed it.", "Good.")
		say(bot, "Unrelated.", "The plumber again.")
		say(bot, "HR wants the form, and the PRs are open.", "Filed.")
		say(bot, "Three went through a problem.", "Solved.")
		say(other.ID, "The plumber quoted 99 for the tap.", "Cheap.")
		now := time.Now()
		if _, err := s.CreateRoutine(t.Context(), bot, NewRoutine{Name: "Watch", Schedule: "every 30m",
			Prompt: "Look for the plumber.", Next: now.Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
			t.Fatal(err)
		}
		c, err := s.Claim(t.Context(), bot, KindTimer)
		if err != nil || c.Timer == nil {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		// A brief's words are its reply: the timer's prompt was never said in the chat.
		if err := s.CommitTimer(t.Context(), c.RunID, "Look for the plumber.", &Said{Reply: "A new tap came."},
			Wrote{}, Meta{}); err != nil {
			t.Fatal(err)
		}

		for _, q := range []struct {
			name  string
			words []string
			n     int
			want  []string
		}{
			{"more words first, then newest", []string{"plumber", "tap"}, 10,
				[]string{"Steep.", "A new tap came.", "The plumber again.", "Noted."}},
			{"at most n", []string{"plumber", "tap"}, 2, []string{"Steep.", "A new tap came."}},
			{"a word twice counts once", []string{"noted", "noted"}, 10, []string{"Noted."}},
			{"any case beyond ASCII", []string{"Émile"}, 10, []string{"Good."}},
			{"% and _ are only themselves", []string{"%", "_"}, 10, nil},
			{"a short word only as a whole one", []string{"hr"}, 10, []string{"Filed."}},
			{"or with an s", []string{"pr"}, 10, []string{"Filed."}},
			{"a longer one inside another", []string{"roblem"}, 10, []string{"Solved."}},
			{"no such word", []string{"landlord"}, 10, nil},
		} {
			found, err := s.SearchChat(t.Context(), bot, q.words, q.n)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range found {
				got = append(got, f.Reply)
				if f.At.Before(now.Add(-time.Minute)) || f.At.After(time.Now()) {
					t.Errorf("%s: %q is dated %s", q.name, f.Reply, f.At)
				}
			}
			if !slices.Equal(got, q.want) {
				t.Errorf("%s: replies %q, want %q", q.name, got, q.want)
			}
		}
	})

	t.Run("memory.47 a found exchange is tainted by a run that read from outside, only from the chat, or before reads were kept", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		want := map[string]bool{}
		for i, r := range []struct {
			reads   any
			tainted bool
		}{{"[]", false}, {`["slack"]`, true}, {`["chat"]`, true}, {nil, true}} {
			id := strconv.Itoa(i)
			if err := s.AddMessage(t.Context(), bot, id, "the plumber "+id); err != nil {
				t.Fatal(err)
			}
			c, err := s.Claim(t.Context(), bot, KindChat)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Commit(t.Context(), c.RunID, "the plumber "+id, "Ok.", Meta{}, Session{}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.ExecContext(t.Context(), "UPDATE runs SET reads = ? WHERE id = ?", r.reads, c.RunID); err != nil {
				t.Fatal(err)
			}
			want["the plumber "+id] = r.tainted
		}
		found, err := s.SearchChat(t.Context(), bot, []string{"plumber"}, 10)
		if err != nil || len(found) != len(want) {
			t.Fatalf("found %+v, %v", found, err)
		}
		for _, f := range found {
			if f.Tainted != want[f.Say] {
				t.Errorf("%q is tainted %t, want %t", f.Say, f.Tainted, want[f.Say])
			}
		}
	})
}
