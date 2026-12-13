package cards

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/store"
)

func TestReadWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give []string // in the order the session read them
		want string
	}{
		{"Slack, GitHub and the web", []string{store.ReadWeb, store.ReadGitHub, store.ReadSlack},
			"read Slack and GitHub and searched the web"},
		{"three names", []string{store.ReadArtifact, store.ReadResearch, store.ReadSlack},
			"read Slack, a research job's report and a file a job made"},
	}
	for _, tt := range tests {
		t.Run("cards.26 a held card names "+tt.name+" in order", func(t *testing.T) {
			t.Parallel()
			var read store.Reads
			for _, source := range tt.give {
				read = read.With(source)
			}
			if got := readWords(read); got != tt.want {
				t.Errorf("readWords(%v) = %q, want %q", read, got, tt.want)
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
