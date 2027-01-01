package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

// claimed stores a message, claims it and returns the run.
func claimed(t *testing.T, s *Store, bot int64, id, text string) Claim {
	t.Helper()
	if err := s.AddMessage(t.Context(), bot, id, text); err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(t.Context(), bot, KindChat)
	if err != nil || c.RunID == 0 {
		t.Fatalf("Claim = %+v, %v", c, err)
	}
	return c
}

func told(c Card) string { return c.State + " " + c.Text }

// proposed makes a pending send card of the run.
func proposed(t *testing.T, s *Store, run int64, text string) Card {
	t.Helper()
	c, existing, err := s.AddCard(t.Context(), run,
		NewCard{Kind: "send", Key: text, Channel: "eng", Text: text}, told)
	if err != nil || existing {
		t.Fatalf("AddCard = %+v, %v, %v", c, existing, err)
	}
	return c
}

func TestCards_eventsRideTheNextMessage(t *testing.T) {
	t.Parallel()
	t.Run("cards.62 an ended card's outcome rides the next message, and a failed run gives it back", func(t *testing.T) {
		s, bot := openBot(t)
		run := claimed(t, s, bot, "m1", "tell eng")
		c := proposed(t, s, run.RunID, "A")
		if err := s.Commit(t.Context(), run.RunID, "tell eng", "Card's up.", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}
		if _, moved, err := s.MoveCard(t.Context(), bot, c.ID, "pending", "discarded", "", "", told); err != nil || !moved {
			t.Fatalf("MoveCard = %v, %v", moved, err)
		}

		if got, err := s.Claim(t.Context(), bot, KindChat); err != nil || got.RunID != 0 {
			t.Fatalf("a card's end alone claimed %+v, %v", got, err)
		}
		chat, err := s.Chat(t.Context(), bot, 40)
		if err != nil || len(chat.Messages) != 2 || len(chat.Cards) != 1 || chat.Cards[0].After != "m1" {
			t.Fatalf("Chat = %+v, %v: the card's event is no message, and the card follows m1", chat, err)
		}
		if bots, err := s.Bots(t.Context()); err != nil || bots[0].Preview != "Card's up." {
			t.Fatalf("preview %q, %v", bots[0].Preview, err)
		}

		if err := s.AddMessage(t.Context(), bot, "m2", "and?"); err != nil {
			t.Fatal(err)
		}
		got, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || len(got.Events) != 2 || got.Events[0].Source != "card" ||
			got.Events[0].Text != "discarded A" || got.Events[1].Text != "and?" {
			t.Fatalf("Claim = %+v, %v, want the update, then the message", got, err)
		}
		// A run that fails gives the update back: the bot has not heard it.
		if err := s.Fail(t.Context(), got.RunID, "stopped"); err != nil {
			t.Fatal(err)
		}
		if err := s.AddMessage(t.Context(), bot, "m3", "again"); err != nil {
			t.Fatal(err)
		}
		got, err = s.Claim(t.Context(), bot, KindChat)
		if err != nil || len(got.Events) != 2 || got.Events[0].Text != "discarded A" || got.Events[1].Text != "again" {
			t.Fatalf("Claim after a failed run = %+v, %v", got, err)
		}
	})
	t.Run("cards.62 a card applied at once that ends done, stale or failed adds no update", func(t *testing.T) {
		s, bot := openBot(t)
		run := claimed(t, s, bot, "m1", "note these")
		for _, to := range []string{"done", "stale", "failed"} {
			c, _, err := s.AddCard(t.Context(), run.RunID, NewCard{Kind: "memory", Key: to, Text: to, Undo: true}, told)
			if err != nil {
				t.Fatal(err)
			}
			if _, moved, err := s.MoveCard(t.Context(), bot, c.ID, "pending", to, "", "", told); err != nil || !moved {
				t.Fatalf("MoveCard to %s = %v, %v", to, moved, err)
			}
		}
		if err := s.Commit(t.Context(), run.RunID, "note these", "Done.", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}
		if err := s.AddMessage(t.Context(), bot, "m2", "and?"); err != nil {
			t.Fatal(err)
		}
		got, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || len(got.Events) != 1 || got.Events[0].Text != "and?" {
			t.Fatalf("Claim = %+v, %v, want the message alone", got, err)
		}
	})
}

func TestAddCard_input(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	run := claimed(t, s, bot, "m1", "tell eng")
	bare := proposed(t, s, run.RunID, "A")
	given, _, err := s.AddCard(t.Context(), run.RunID, NewCard{Kind: "send", Key: "B", Channel: "eng", Text: "B",
		Input: json.RawMessage(`{"schedule":"daily 09:00"}`)}, told)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(bare.Input); got != `{}` {
		t.Errorf("a card made with no input has %q, want {}", got)
	}
	if got := string(given.Input); got != `{"schedule":"daily 09:00"}` {
		t.Errorf("a card made with input has %q, want it kept", got)
	}
}

func TestCards_clickOnce(t *testing.T) {
	t.Parallel()
	t.Run("cards.2 a second click on a card changes nothing", func(t *testing.T) {
		s, bot := openBot(t)
		c := proposed(t, s, claimed(t, s, bot, "m1", "tell eng").RunID, "A")

		first, moved, err := s.MoveCard(t.Context(), bot, c.ID, "pending", "answered", "A!", "", told)
		if err != nil || !moved || first.State != "answered" || first.Final != "A!" {
			t.Fatalf("first click = %+v, %v, %v", first, moved, err)
		}
		second, moved, err := s.MoveCard(t.Context(), bot, c.ID, "pending", "answered", "B", "", told)
		if err != nil || moved || second.State != "answered" || second.Final != "A!" {
			t.Fatalf("second click = %+v, %v, %v: want the card as it is", second, moved, err)
		}
		if _, _, err := s.MoveCard(t.Context(), bot+1, c.ID, "pending", "discarded", "", "", told); !errors.Is(err, ErrNoCard) {
			t.Fatalf("another bot's click = %v, want ErrNoCard", err)
		}
		if answered, err := s.AnsweredCards(t.Context()); err != nil || len(answered) != 1 || answered[0].Bot != bot {
			t.Fatalf("AnsweredCards = %+v, %v", answered, err)
		}
	})
}

func TestCards_retryFindsItsCard(t *testing.T) {
	t.Parallel()
	t.Run("cards.8 a retried run that proposes the same send finds its card", func(t *testing.T) {
		s, bot := openBot(t)
		run := claimed(t, s, bot, "m1", "tell eng")
		c := proposed(t, s, run.RunID, "A")
		wait := Wait{Until: time.Now(), Reason: "server_error", ServerError: true}
		if err := s.Defer(t.Context(), run.RunID, wait); err != nil {
			t.Fatal(err)
		}
		retry, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || retry.RunID == run.RunID {
			t.Fatalf("Claim = %+v, %v", retry, err)
		}

		same, existing, err := s.AddCard(t.Context(), retry.RunID,
			NewCard{Kind: "send", Key: "A", Channel: "eng", Text: "A"}, told)
		if err != nil || !existing || same.ID != c.ID {
			t.Fatalf("the retry's AddCard = %+v, %v, %v, want card %d", same, existing, err, c.ID)
		}
		other, existing, err := s.AddCard(t.Context(), retry.RunID,
			NewCard{Kind: "send", Key: "B", Channel: "eng", Text: "B"}, told)
		if err != nil || existing || other.ID == c.ID {
			t.Fatalf("another send's AddCard = %+v, %v, %v", other, existing, err)
		}
	})

	reask := func(t *testing.T, tea NewCard, asked bool) {
		s, bot := openBot(t)
		run := claimed(t, s, bot, "m1", "I like tea")
		c, _, err := s.AddCard(t.Context(), run.RunID, tea, told)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.MoveCard(t.Context(), bot, c.ID, "pending", "discarded", "", "", told); err != nil {
			t.Fatal(err)
		}
		again := func(runID int64) (Claim, Card, bool) {
			t.Helper()
			if err := s.Defer(t.Context(), runID, Wait{Until: time.Now(), Reason: "server_error", ServerError: true}); err != nil {
				t.Fatal(err)
			}
			retry, err := s.Claim(t.Context(), bot, KindChat)
			if err != nil {
				t.Fatal(err)
			}
			got, existing, err := s.AddCard(t.Context(), retry.RunID, tea, told)
			if err != nil {
				t.Fatal(err)
			}
			return retry, got, existing
		}
		retry, got, existing := again(run.RunID)
		if !existing || got.ID != c.ID {
			t.Errorf("the retry's card %+v, existing %v, want the discarded card %d", got, existing, c.ID)
		}
		if err := s.AddMessage(t.Context(), bot, "m2", "do keep that"); err != nil {
			t.Fatal(err)
		}
		// A quick message can come in the millisecond of the discard.
		if _, err := s.db.ExecContext(t.Context(), "UPDATE events SET created_at = (SELECT updated_at FROM cards)"); err != nil {
			t.Fatal(err)
		}
		if _, got, existing = again(retry.RunID); existing == asked || (got.ID == c.ID) == asked {
			t.Errorf("with a later message the card is %+v, existing %v, want a new one: %v", got, existing, asked)
		}
	}
	t.Run("cards.57 a retried run finds a card discarded meanwhile, but not once it also holds a later message", func(t *testing.T) {
		reask(t, NewCard{Kind: "memory", Key: "tea", Text: "Prefers tea"}, true)
	})
	t.Run("cards.8 a retried run finds a send discarded meanwhile, also when it holds a later message", func(t *testing.T) {
		reask(t, NewCard{Kind: "send", Key: "tea", Channel: "eng", Text: "Tea?"}, false)
	})
}

func TestChat_cardsOutlivingTheWindow(t *testing.T) {
	t.Parallel()
	t.Run("cards.28 a pending card stays in the chat after its message leaves the last 40, and can still be answered", func(t *testing.T) {
		s, bot := openBot(t)
		run := claimed(t, s, bot, "m1", "tell eng")
		pending := proposed(t, s, run.RunID, "A")
		ended := proposed(t, s, run.RunID, "B")
		if err := s.Commit(t.Context(), run.RunID, "tell eng", "Cards.", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.MoveCard(t.Context(), bot, ended.ID, "pending", "discarded", "", "", told); err != nil {
			t.Fatal(err)
		}
		// Ended before the window: a fast computer writes the messages in the same millisecond.
		if _, err := s.db.ExecContext(t.Context(), "UPDATE cards SET updated_at = updated_at - 1 WHERE id = ?", ended.ID); err != nil {
			t.Fatal(err)
		}
		for i := range 45 {
			if err := s.AddMessage(t.Context(), bot, fmt.Sprintf("n%d", i), "more"); err != nil {
				t.Fatal(err)
			}
		}

		chat, err := s.Chat(t.Context(), bot, 40)
		if err != nil || len(chat.Messages) != 40 || chat.Messages[0].ID == "m1" {
			t.Fatalf("Chat = %d messages, %v: want m1 scrolled out", len(chat.Messages), err)
		}
		if len(chat.Cards) != 1 || chat.Cards[0].ID != pending.ID {
			t.Fatalf("cards = %+v, want only the pending card %d", chat.Cards, pending.ID)
		}
		if _, moved, err := s.MoveCard(t.Context(), bot, pending.ID, "pending", "answered", "", "", told); err != nil || !moved {
			t.Fatalf("answering the scrolled-out card = %v, %v", moved, err)
		}
		if chat, err = s.Chat(t.Context(), bot, 40); err != nil || len(chat.Cards) != 1 {
			t.Fatalf("an answered card left the snapshot: %+v, %v", chat.Cards, err)
		}
		if got := chat.Cards[0]; got.ID != pending.ID || got.State != "answered" {
			t.Errorf("card = %d %q, want %d answered", got.ID, got.State, pending.ID)
		}
	})
}
