package store

import (
	"slices"
	"testing"
	"time"
)

func TestSetPersonaCard(t *testing.T) {
	t.Parallel()
	const start = "[Start.]"
	told := func(c Card) string { return "[card " + c.State + "]" }
	// clicked is a new bot whose setup run read Slack, proposed a persona and committed, with the
	// card's click begun.
	clicked := func(t *testing.T) (*Store, int64, Card) {
		t.Helper()
		s, bot := openBot(t)
		none := ""
		if _, err := s.UpdateBot(t.Context(), bot, BotPatch{Persona: &none}, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
		if err := s.AddMessage(t.Context(), bot, "m1", "plan my day"); err != nil {
			t.Fatal(err)
		}
		run := nextRun(t, s, bot)
		c, _, err := s.AddCard(t.Context(), run.RunID, NewCard{Kind: "persona", Key: "k", Text: "You plan."}, told)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Commit(t.Context(), run.RunID, "plan my day", "Press Set.", Meta{},
			Session{ID: "s1", Outside: Reads{ReadSlack}}); err != nil {
			t.Fatal(err)
		}
		if _, moved, err := s.MoveCard(t.Context(), bot, c.ID, "pending", "answered", c.Text, "", told); err != nil || !moved {
			t.Fatalf("MoveCard = %v, %v", moved, err)
		}
		return s, bot, c
	}
	empty := func(persona string) bool { return persona == "" }
	texts := func(c Claim) []string {
		var out []string
		for _, e := range c.Events {
			out = append(out, e.Text)
		}
		return out
	}

	t.Run("setup.35 the persona, the card's end and the start land together", func(t *testing.T) {
		t.Parallel()
		s, bot, c := clicked(t)
		got, err := s.SetPersonaCard(t.Context(), bot, c.ID, empty, "You plan.", start, told)
		if err != nil || got.State != "done" {
			t.Fatalf("SetPersonaCard = %+v, %v", got, err)
		}
		if p, err := s.Persona(t.Context(), bot); err != nil || p != "You plan." {
			t.Errorf("persona %q, %v", p, err)
		}
		if got := texts(nextRun(t, s, bot)); !slices.Equal(got, []string{"[card done]", start}) {
			t.Errorf("the run is over %q", got)
		}
	})

	t.Run("setup.35 when the start can't be stored the persona and the card stay as they were", func(t *testing.T) {
		t.Parallel()
		s, bot, c := clicked(t)
		if _, err := s.db.ExecContext(t.Context(), `CREATE TRIGGER no_start BEFORE INSERT ON events
			WHEN NEW.source = 'start' BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetPersonaCard(t.Context(), bot, c.ID, empty, "You plan.", start, told); err == nil {
			t.Fatal("no error")
		}
		now, err := s.Card(t.Context(), bot, c.ID)
		if err != nil || now.State != "answered" {
			t.Errorf("card %+v, %v, want it answered", now, err)
		}
		if p, err := s.Persona(t.Context(), bot); err != nil || p != "" {
			t.Errorf("persona %q, %v, want none", p, err)
		}
	})

	t.Run("setup.33 a persona that replaces another starts nothing, and one that changed since is kept", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, state, persona string
			same                 bool
		}{
			{"replaced", "done", "You plan.", true},
			{"changed since", "stale", "You draft.", false},
		} {
			s, bot, c := clicked(t)
			had := "You draft."
			if _, err := s.UpdateBot(t.Context(), bot, BotPatch{Persona: &had}, time.Now(), nil); err != nil {
				t.Fatal(err)
			}
			got, err := s.SetPersonaCard(t.Context(), bot, c.ID, func(string) bool { return tt.same }, "You plan.", start, told)
			if err != nil || got.State != tt.state {
				t.Errorf("%s: card %+v, %v", tt.name, got, err)
			}
			if p, err := s.Persona(t.Context(), bot); err != nil || p != tt.persona {
				t.Errorf("%s: persona %q, %v", tt.name, p, err)
			}
			if c, err := s.Claim(t.Context(), bot, KindChat); err != nil || c.RunID != 0 {
				t.Errorf("%s: Claim = %+v, %v, want no run", tt.name, c, err)
			}
		}
	})

	t.Run("setup.35 a start is told by itself after a wait or a restart, and with the owner's next message after a stop", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name  string
			end   func(s *Store, run int64) error
			alone bool
		}{
			{"wait", func(s *Store, run int64) error {
				return s.Defer(t.Context(), run, Wait{Until: time.Now().Add(-time.Second)})
			}, true},
			{"restart", func(s *Store, _ int64) error { return recoverRuns(t.Context(), s.db) }, true},
			{"stop", func(s *Store, run int64) error { return s.Fail(t.Context(), run, "stopped") }, false},
		} {
			s, bot, c := clicked(t)
			if _, err := s.SetPersonaCard(t.Context(), bot, c.ID, empty, "You plan.", start, told); err != nil {
				t.Fatal(err)
			}
			if err := tt.end(s, nextRun(t, s, bot).RunID); err != nil {
				t.Fatal(err)
			}
			want := []string{"[card done]", start}
			if !tt.alone {
				if c, err := s.Claim(t.Context(), bot, KindChat); err != nil || c.RunID != 0 {
					t.Errorf("%s: Claim = %+v, %v, want no run", tt.name, c, err)
				}
				if err := s.AddMessage(t.Context(), bot, "m2", "hello?"); err != nil {
					t.Fatal(err)
				}
				want = []string{"[card done]", "hello?", start}
			}
			if got := texts(nextRun(t, s, bot)); !slices.Equal(got, want) {
				t.Errorf("%s: the next run is over %q, want %q", tt.name, got, want)
			}
			if reads, err := s.ChatReads(t.Context(), bot); err != nil || !slices.Equal(reads, Reads{ReadSlack}) {
				t.Errorf("%s: reads %v, %v, want setup's", tt.name, reads, err)
			}
		}
	})
}

// nextRun is the chat run the bot starts now.
func nextRun(t *testing.T, s *Store, bot int64) Claim {
	t.Helper()
	c, err := s.Claim(t.Context(), bot, KindChat)
	if err != nil || c.RunID == 0 {
		t.Fatalf("Claim = %+v, %v, want a run", c, err)
	}
	return c
}
