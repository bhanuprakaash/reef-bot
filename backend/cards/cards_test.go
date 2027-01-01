package cards

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

func TestHeld(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give []string // in the order the session read them
		want string
	}{
		{"Slack, GitHub and the web", []string{store.ReadWeb, store.ReadGitHub, store.ReadSlack},
			`["slack","github","web"]`},
		{"a research report and a job's file", []string{store.ReadArtifact, store.ReadResearch},
			`["research","artifact"]`},
		{"earlier messages, both job reports and a job's file",
			[]string{store.ReadChat, store.ReadArtifact, store.ReadExplore, store.ReadResearch},
			`["research","explore","artifact","chat"]`},
	}
	for _, tt := range tests {
		t.Run("cards.72 a held result names "+tt.name+" in order", func(t *testing.T) {
			t.Parallel()
			var read store.Reads
			for _, source := range tt.give {
				read = read.With(source)
			}
			want := `{"status":"pending_approval","action":"persona","visible_to_owner":true,"read":` + tt.want + `}`
			if got := held(api.CardPersona, false, read, nil); got != want {
				t.Errorf("held(persona, %v) = %s, want %s", read, got, want)
			}
		})
	}
}

func TestPropose(t *testing.T) {
	t.Parallel()

	t.Run("cards.43 a held result is the same JSON for every kind of card, and a card waiting, declined or already proposed keeps its sentence", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		st, err := store.Open(ctx, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		bots, err := st.Bots(ctx)
		if err != nil || len(bots) != 1 {
			t.Fatalf("Bots = %v, %v", bots, err)
		}
		if err := st.AddMessage(ctx, bots[0].ID, "m1", "Go."); err != nil {
			t.Fatal(err)
		}
		c, err := st.Claim(ctx, bots[0].ID, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		slack := store.Reads{}.With(store.ReadSlack)
		want := func(kind, read string) string {
			return `{"status":"pending_approval","action":"` + kind + `","visible_to_owner":true` + read + `}`
		}
		if got := held(api.CardSend, false, nil, nil); got != want("send", "") {
			t.Errorf("held(send) = %s, want %s", got, want("send", ""))
		}
		for _, tt := range []struct {
			name string
			do   func() (protocol.CanUseToolResult, error)
			want string
		}{
			{"a me.md change", func() (protocol.CanUseToolResult, error) {
				return only(ProposeMemory(ctx, st, c.RunID, "Sam", MemoryChange{File: "me.md", Text: "- Sam likes DMs.\n", Date: "2026-12-14"}, nil, false))
			}, want("memory", "")},
			{"a persona", func() (protocol.CanUseToolResult, error) {
				return only(ProposePersona(ctx, st, c.RunID, "Sam", PersonaChange{Text: "You draft Sam's emails."}, nil, false))
			}, want("persona", "")},
			{"a routine", func() (protocol.CanUseToolResult, error) {
				return only(ProposeRoutine(ctx, st, c.RunID, "Sam", api.RoutineChange{Name: "digest", Schedule: "daily 8:00"}, "Send the digest.", false))
			}, want("routine", "")},
			{"a routine's removal", func() (protocol.CanUseToolResult, error) {
				return only(ProposeRoutine(ctx, st, c.RunID, "Sam", api.RoutineChange{Name: "digest", Remove: true}, "", false))
			}, want("routine", "")},
			{"a follow-up", func() (protocol.CanUseToolResult, error) {
				return only(ProposeFollowup(ctx, st, c.RunID, "Sam", api.FollowupChange{Name: "ping", At: 1}, "Ping Dana.", slack, false))
			}, want("followup", `,"read":["slack"]`)},
			{"a skill", func() (protocol.CanUseToolResult, error) {
				return only(ProposeSkill(ctx, st, c.RunID, "Sam", api.SkillChange{Name: "triage", Description: "Sort mail.", Text: "Sort it."}, slack, false))
			}, want("skill", `,"read":["slack"]`)},
			{"a job", func() (protocol.CanUseToolResult, error) {
				return ProposeJob(ctx, st, c.RunID, "Sam", "Add a.txt", JobStart{Repo: "app", Path: "/work/app"}, slack)
			}, want("job", `,"read":["slack"]`)},
			{"a job's follow-up", func() (protocol.CanUseToolResult, error) {
				return ProposeJobFollowUp(ctx, st, c.RunID, "Sam", store.Job{ID: "j1", Kind: "research"}, "Fares to Delhi?", nil, slack)
			}, want("job", `,"read":["slack"]`)},
		} {
			got, err := tt.do()
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			if got.Behavior != "deny" || got.Message != tt.want {
				t.Errorf("%s: %q %q, want deny %q", tt.name, got.Behavior, got.Message, tt.want)
			}
		}

		memory := func(text string) string {
			t.Helper()
			got, _, err := ProposeMemory(ctx, st, c.RunID, "Sam", MemoryChange{File: "me.md", Text: text, Date: "2026-12-14"}, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			return got.Message
		}
		answer := func(text, to string) {
			t.Helper()
			pending, err := st.PendingCards(ctx, bots[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range pending {
				if p.Kind == api.CardMemory && p.Text == text {
					if _, _, err := st.MoveCard(ctx, bots[0].ID, p.ID, api.CardPending, to, text, "", Told("Sam")); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		const approved, discarded = "- Sam likes DMs.\n", "- Sam likes email.\n"
		memory(discarded)
		if got, want := memory(approved), "This change to me.md is already waiting for Sam's answer."; got != want {
			t.Errorf("a card waiting: %q, want %q", got, want)
		}
		answer(discarded, api.CardDiscarded)
		if got, want := memory(discarded), "Sam already declined this change to me.md; don't propose it again."; got != want {
			t.Errorf("a card declined: %q, want %q", got, want)
		}
		answer(approved, api.CardDone)
		if got, want := memory(approved), "This was already proposed: Sam approved your change to me.md: \"- Sam likes DMs.\n\". Don't propose it again."; got != want {
			t.Errorf("a card already proposed: %q, want %q", got, want)
		}
	})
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

// only is the answer of a Propose whose card the test doesn't read.
func only(res protocol.CanUseToolResult, _ store.Card, err error) (protocol.CanUseToolResult, error) {
	return res, err
}

func TestIsNamed(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		to   string
		want bool
	}{
		{"you", true},
		{"Yourself", true},
		{" ME ", true},
		{"myself", true},
		{"@sam", true},
		{"#Bhanu Kumar", true},
		{"me, in a thread", true},
		{"Sam (DM)", true},
		{"you: a note", true},
		{"Priya Shah", false},
		{"Sam Lee", false},
		{"Meera", false},
		{"Youssef", false},
		{"(no name)", false}, // a name not known matches nothing
	} {
		t.Run("cards.78 whether the bot's word "+strconv.Quote(tt.to)+" means the owner", func(t *testing.T) {
			t.Parallel()
			if got := isNamed(tt.to, "you", "yourself", "me", "myself", "Sam", "Bhanu Kumar", ""); got != tt.want {
				t.Errorf("isNamed(%q) = %v, want %v", tt.to, got, tt.want)
			}
		})
	}
}
