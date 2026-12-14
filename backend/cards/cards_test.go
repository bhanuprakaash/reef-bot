package cards

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/store"
)

func TestHeld(t *testing.T) {
	t.Parallel()

	t.Run("cards.43 a held result is JSON that says the card waits and the owner sees it", func(t *testing.T) {
		t.Parallel()
		want := `{"status":"pending_approval","action":"send","visible_to_owner":true}`
		if got := held(api.CardSend, nil); got != want {
			t.Errorf("held(send) = %s, want %s", got, want)
		}
	})

	tests := []struct {
		name string
		give []string // in the order the session read them
		want string
	}{
		{"Slack, GitHub and the web", []string{store.ReadWeb, store.ReadGitHub, store.ReadSlack},
			`["slack","github","web"]`},
		{"a research report and a job's file", []string{store.ReadArtifact, store.ReadResearch},
			`["research","artifact"]`},
	}
	for _, tt := range tests {
		t.Run("cards.44 a held result names "+tt.name+" in order", func(t *testing.T) {
			t.Parallel()
			var read store.Reads
			for _, source := range tt.give {
				read = read.With(source)
			}
			want := `{"status":"pending_approval","action":"persona","visible_to_owner":true,"read":` + tt.want + `}`
			if got := held(api.CardPersona, read); got != want {
				t.Errorf("held(persona, %v) = %s, want %s", read, got, want)
			}
		})
	}
}

func TestBlock(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	// pending is n send cards, oldest first: card i is (n-i+1)*16 hours old.
	pending := func(n int, label string) []store.Card {
		var cards []store.Card
		for i := 1; i <= n; i++ {
			cards = append(cards, store.Card{Kind: api.CardSend, Channel: "C1", Label: label,
				Text: fmt.Sprintf("card %d", i), At: now.Add(-time.Duration(n-i+1) * 16 * time.Hour)})
		}
		return cards
	}

	t.Run("cards.38 the block lists the 20 newest cards of the last 14 days and counts the rest", func(t *testing.T) {
		t.Parallel()
		// Cards 1 to 4 are over 14 days old; card 5 is the 21st newest.
		got := strings.Split(Block("Sam", pending(25, ""), now), "\n")
		if len(got) != 25 {
			t.Fatalf("%d lines, want 25:\n%s", len(got), strings.Join(got, "\n"))
		}
		want := `- card waiting for Sam's answer since 2026-11-30: send to C1: "card 6"`
		if got[3] != want {
			t.Errorf("first card line %q, want %q", got[3], want)
		}
		want = `- card waiting for Sam's answer since 2026-12-12: send to C1: "card 25"`
		if got[22] != want {
			t.Errorf("last card line %q, want %q", got[22], want)
		}
		if got[23] != "- 5 older pending cards" || got[24] != "</cards>" {
			t.Errorf("end of block %q %q, want the count of 5 and </cards>", got[23], got[24])
		}
	})

	t.Run("cards.38 the block counts one card left out in the singular", func(t *testing.T) {
		t.Parallel()
		old := pending(1, "")
		old[0].At = now.AddDate(0, 0, -20)
		want := "\n<cards>\nWaiting for an answer: don't propose these again.\n- 1 older pending card\n</cards>"
		if got := Block("Sam", old, now); got != want {
			t.Errorf("Block = %q, want %q", got, want)
		}
	})

	t.Run("cards.38 the block stays within 4096 bytes by dropping the oldest lines", func(t *testing.T) {
		t.Parallel()
		got := Block("Sam", pending(25, strings.Repeat("x", 300)), now)
		if len(got) > 4096 {
			t.Errorf("%d bytes, want at most 4096", len(got))
		}
		if shown := strings.Count(got, "- card waiting"); shown != 10 {
			t.Errorf("%d cards shown, want 10", shown)
		}
		for card, want := range map[string]bool{`"card 25"`: true, `"card 16"`: true, `"card 15"`: false} {
			if strings.Contains(got, card) != want {
				t.Errorf("block shows %s = %v, want %v", card, !want, want)
			}
		}
		if !strings.HasSuffix(got, "\n- 15 older pending cards\n</cards>") {
			t.Errorf("block should end with the count of 15, ends %q", got[len(got)-40:])
		}
	})
}
