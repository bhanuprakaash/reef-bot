package e2e

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

const _setPersona = "mcp__setup__set_persona"

// sent is what a model request carried: its system prompt and its tools' names.
type sent struct {
	system string
	tools  []string
}

func sentIn(t *testing.T, req json.RawMessage) sent {
	t.Helper()
	var body struct {
		System []block `json:"system"`
		Tools  []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	s := sent{system: body.System[len(body.System)-1].Text}
	for _, tool := range body.Tools {
		s.tools = append(s.tools, tool.Name)
	}
	return s
}

func (s sent) setup() bool {
	return strings.Contains(s.system, "<persona>\nYou're new, and Sam hasn't told you your job yet.") &&
		slices.Contains(s.tools, _setPersona)
}

func TestSetup(t *testing.T) {
	t.Parallel()

	// newBot starts reefd with the owner Sam and creates Scout, a bot with no persona.
	newBot := func(t *testing.T) (*reefd, *fakeapi.Server, *feed) {
		t.Helper()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`)
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		return r, fake, r.watch(t)
	}

	t.Run("setup.1 a new bot's chat opens with the greeting, with no model call", func(t *testing.T) {
		t.Parallel()
		_, fake, feed := newBot(t)
		got := feed.until(t, "the first snapshot", first)
		assertMessages(t, got.Messages, []api.Message{
			{From: api.FromBot, Text: "Hi, I'm Scout. What should I do for you?"},
		})
		if n := len(fake.Requests()); n != 0 {
			t.Errorf("%d model calls", n)
		}
	})

	t.Run("setup.3 while the persona is empty a run gets setup.md and set_persona", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(fakeapi.Reply{Text: "What do you write most?"})
		r.send(t, "m1", "Writing")
		feed.until(t, "the run commits", committed(3))
		req := sentIn(t, fake.Requests()[0])
		if !req.setup() {
			t.Errorf("no setup.md or set_persona:\ntools %v\n%s", req.tools, req.system)
		}
		t.Run("setup.7 the greeting is not sent to the model as chat", func(t *testing.T) {
			if p := fake.Prompts()[0]; strings.Contains(p, "Hi, I'm Scout") || strings.Contains(p, "<recent_chat>") {
				t.Errorf("the greeting reached the model:\n%s", p)
			}
		})
	})

	t.Run("setup.4 set_persona saves the persona with a notice and Profile shows it", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _setPersona,
				Input: `{"text":"  Draft Sam's emails, short and warm.  "}`}},
			fakeapi.Reply{Text: "Saved; I'm ready."},
		)
		r.send(t, "m1", "Draft my emails, short and warm. Yes, that brief is right.")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "tool result", toolResults(t, fake.Requests()[1])[0], "Saved.")
		if len(got.Notices) != 1 || got.Notices[0].File != "persona" || got.Notices[0].After != "m1" {
			t.Errorf("notices %+v, want one for persona after m1", got.Notices)
		}
		equal(t, "persona", persona(t, r), "Draft Sam's emails, short and warm.")

		t.Run("setup.8 once the persona is set the next run is normal, and set_persona stays, as a card", func(t *testing.T) {
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _setPersona,
					Input: `{"text":"Draft Sam's emails, shorter."}`}},
				fakeapi.Reply{Text: "Here's a draft."},
			)
			r.send(t, "m2", "Reply to Dana")
			got := feed.until(t, "the run commits", committed(5))
			next := sentIn(t, fake.Requests()[2])
			if strings.Contains(next.system, "You're new") || !slices.Contains(next.tools, _setPersona) ||
				!strings.Contains(next.system, "<persona>\nDraft Sam's emails, short and warm.\n</persona>") {
				t.Errorf("next run not normal:\ntools %v\n%s", next.tools, next.system)
			}
			// claude keeps a resumed session's first system prompt and tools, so this is a new session.
			if p := fake.Prompts()[2]; !strings.Contains(p, "<recent_chat>") {
				t.Errorf("next run resumed:\n%s", p)
			}
			if want := "Not set yet. A card with this persona is waiting for Sam's answer, and it is set " +
				"when they click Set. Don't retry, and don't say it is set."; toolResults(t, fake.Requests()[3])[0] != want {
				t.Errorf("set_persona was answered %q, want %q", toolResults(t, fake.Requests()[3])[0], want)
			}
			if len(got.Cards) != 1 || got.Cards[0].Kind != api.CardPersona || got.Cards[0].State != api.CardPending ||
				got.Cards[0].Text != "Draft Sam's emails, shorter." {
				t.Errorf("cards %+v, want one pending persona card", got.Cards)
			}
			equal(t, "persona", persona(t, r), "Draft Sam's emails, short and warm.")
		})
	})

	t.Run("setup.6 a persona typed in Profile ends setup", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(fakeapi.Reply{Text: "What should I do?"}, fakeapi.Reply{Text: "Sure."})
		r.send(t, "m1", "hello")
		feed.until(t, "the run commits", committed(3))
		if req := sentIn(t, fake.Requests()[0]); !req.setup() {
			t.Fatalf("first run not in setup:\ntools %v\n%s", req.tools, req.system)
		}
		if res := r.patch(t, r.bot, `{"persona":"Plan Sam's week."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		r.send(t, "m2", "hello again")
		feed.until(t, "the run commits", committed(5))
		req := sentIn(t, fake.Requests()[1])
		if strings.Contains(req.system, "You're new") ||
			!strings.Contains(req.system, "<persona>\nPlan Sam's week.\n</persona>") {
			t.Errorf("still in setup:\ntools %v\n%s", req.tools, req.system)
		}
		if p := fake.Prompts()[1]; !strings.Contains(p, "<recent_chat>") {
			t.Errorf("resumed the setup session:\n%s", p)
		}
	})
}

// persona is the bot's persona as the bot list gives it.
func persona(t *testing.T, r *reefd) string {
	t.Helper()
	for _, b := range r.bots(t) {
		if b.ID == r.bot {
			return b.Persona
		}
	}
	t.Fatalf("bot %d not listed", r.bot)
	return ""
}
