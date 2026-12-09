package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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

	const _ask = "mcp__setup__ask"
	const question = `{"question":"What do you write most?","options":["Emails","Slack replies","Docs"],"n":1,"of":3}`

	t.Run("setup.10 while the persona is empty a run has ask; once it is set it has none", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		bad := []string{
			`{"question":"Q?","options":["A","B"],"n":3,"of":2}`,
			`{"question":"Q?","options":["A","B"],"n":1,"of":5}`,
			`{"question":"Q?","options":["A","B"],"n":0,"of":2}`,
		}
		for i, in := range bad {
			fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i), Name: _ask, Input: in}})
		}
		fake.Queue(fakeapi.Reply{Text: "What do you write most?"}, fakeapi.Reply{Text: "Sure."})
		r.send(t, "m1", "Writing")
		got := feed.until(t, "the run commits", committed(3))
		if req := sentIn(t, fake.Requests()[0]); !slices.Contains(req.tools, _ask) || !slices.Contains(req.tools, _setPersona) {
			t.Errorf("setup run lacks ask or set_persona: %v", req.tools)
		}
		for i, in := range bad {
			rs := toolResults(t, fake.Requests()[i+1])
			equal(t, "ask "+in, rs[len(rs)-1], "n is which question this is, from 1, and of is how many you plan, n to 4")
		}
		if len(got.Questions) != 0 {
			t.Errorf("questions %+v, want none", got.Questions)
		}
		if res := r.patch(t, r.bot, `{"persona":"Plan Sam's week."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		r.send(t, "m2", "hello again")
		feed.until(t, "the run commits", committed(5))
		if req := sentIn(t, fake.Requests()[4]); slices.Contains(req.tools, _ask) {
			t.Errorf("a run with a persona has ask: %v", req.tools)
		}
	})

	t.Run("setup.11 an ask is stored and shows after the run's reply, also to a later watcher", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _ask, Input: question}},
			fakeapi.Reply{Text: "Okay."},
		)
		r.send(t, "m1", "Writing")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "tool result", toolResults(t, fake.Requests()[1])[0],
			"Asked: they see the question and its options. Their answer comes as their next message. End your turn now: any text you write is not shown.")
		want := api.Question{After: got.Messages[2].ID, Question: "What do you write most?",
			Options: []string{"Emails", "Slack replies", "Docs"}, N: 1, Of: 3}
		for _, s := range []api.Snapshot{got, r.watch(t).until(t, "a later snapshot", first)} {
			if len(s.Questions) != 1 {
				t.Fatalf("questions %+v, want one", s.Questions)
			}
			q := s.Questions[0]
			q.ID = 0
			if !reflect.DeepEqual(q, want) {
				t.Errorf("question %+v, want %+v", q, want)
			}
		}

		t.Run("a second ask in a run and a bad ask are refused", func(t *testing.T) {
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _ask, Input: question}},
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_3", Name: _ask, Input: question}},
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_4", Name: _ask,
					Input: `{"question":"Q?","options":["Only one"],"n":1,"of":2}`}},
				fakeapi.Reply{Text: "Okay."},
			)
			r.send(t, "m2", "Emails")
			got := feed.until(t, "the run commits", committed(5))
			last := func(i int) string { rs := toolResults(t, fake.Requests()[i]); return rs[len(rs)-1] }
			equal(t, "second ask", last(4), "You already asked this turn. End your turn with no more text.")
			equal(t, "bad ask", last(5), "give 2 to 4 different options")
			if len(got.Questions) != 2 {
				t.Errorf("questions %+v, want two", got.Questions)
			}
		})

		t.Run("text written beside an ask is dropped", func(t *testing.T) {
			fake.Queue(
				fakeapi.Reply{Text: "Here is the brief. Is it right?", Tool: &fakeapi.ToolUse{ID: "toolu_5", Name: _ask,
					Input: question}},
				fakeapi.Reply{Text: "Okay."},
			)
			r.send(t, "m3", "Docs")
			got := feed.until(t, "the run commits", committed(7))
			equal(t, "reply", got.Messages[6].Text, "")
		})

		t.Run("a new session is told the questions it asked", func(t *testing.T) {
			ageLastRun(t, r.home, 61*time.Minute)
			fake.Queue(fakeapi.Reply{Text: "Okay."})
			r.send(t, "m4", "Emails")
			feed.until(t, "the run commits", committed(9))
			if p := fake.Prompts()[8]; !strings.Contains(p, "<recent_chat>") ||
				!strings.Contains(p, "I asked: What do you write most? (Emails / Slack replies / Docs)") {
				t.Errorf("the new session was not told the question:\n%s", p)
			}
		})
	})

	t.Run("setup.16 a run that asked replies with its answer or nothing, not its own closing text", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _ask,
				Input: `{"question":"What do you write most?","options":["Emails","Docs"],"answer":"  15% of 240 is 36.  ","n":1,"of":2}`}},
			fakeapi.Reply{Text: "I've asked a question above."},
		)
		r.send(t, "m1", "Writing. Also, what's 15% of 240?")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "reply", got.Messages[2].Text, "15% of 240 is 36.")
		if len(got.Questions) != 1 || got.Questions[0].After != got.Messages[2].ID {
			t.Errorf("questions %+v, want one after the reply", got.Questions)
		}

		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _ask,
				Input: `{"question":"How should you sound?","options":["Warm","Formal"],"n":2,"of":2}`}},
			fakeapi.Reply{Text: "I've asked a question above."},
		)
		r.send(t, "m2", "Emails")
		got = feed.until(t, "the run commits", committed(5))
		equal(t, "reply", got.Messages[4].Text, "")
		if len(got.Questions) != 2 || got.Questions[1].After != got.Messages[4].ID {
			t.Errorf("questions %+v, want a second after the empty reply", got.Questions)
		}
	})

	t.Run("setup.15 set_persona saves the persona with a set_persona notice and the profile shows it", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_0", Name: _setPersona, Input: `{"text":"   "}`}},
			fakeapi.Reply{Text: "Sorry."},
		)
		r.send(t, "m0", "Draft my emails.")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "blank persona result", toolResults(t, fake.Requests()[1])[0], "could not save your persona")
		if len(got.Notices) != 0 {
			t.Errorf("notices %+v, want none", got.Notices)
		}
		equal(t, "persona", persona(t, r), "")

		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _setPersona,
				Input: `{"text":"  Draft Sam's emails, short and warm.  "}`}},
			fakeapi.Reply{Text: "Saved; I'm ready."},
		)
		r.send(t, "m1", "Draft my emails, short and warm. Yes, that brief is right.")
		got = feed.until(t, "the run commits", committed(5))
		equal(t, "tool result", toolResults(t, fake.Requests()[3])[0], "Saved.")
		if len(got.Notices) != 1 || got.Notices[0].File != "persona" || got.Notices[0].Tool != "set_persona" ||
			got.Notices[0].After != "m1" {
			t.Errorf("notices %+v, want one set_persona notice for persona after m1", got.Notices)
		}
		equal(t, "persona", persona(t, r), "Draft Sam's emails, short and warm.")

		t.Run("setup.8 once the persona is set the next run is normal, and set_persona stays, as a card", func(t *testing.T) {
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _setPersona,
					Input: `{"text":"Draft Sam's emails, shorter."}`}},
				fakeapi.Reply{Text: "Here's a draft."},
			)
			r.send(t, "m2", "Reply to Dana")
			got := feed.until(t, "the run commits", committed(7))
			next := sentIn(t, fake.Requests()[4])
			if strings.Contains(next.system, "You're new") || !slices.Contains(next.tools, _setPersona) ||
				!strings.Contains(next.system, "<persona>\nDraft Sam's emails, short and warm.\n</persona>") {
				t.Errorf("next run not normal:\ntools %v\n%s", next.tools, next.system)
			}
			// claude keeps a resumed session's first system prompt and tools, so this is a new session.
			if p := fake.Prompts()[4]; !strings.Contains(p, "<recent_chat>") {
				t.Errorf("next run resumed:\n%s", p)
			}
			if want := "Not set yet: Sam sees a card for it. Don't retry, don't say it is set, and don't " +
				"mention the card, approving or waiting: a word like \"Got it.\" is enough for it."; toolResults(t, fake.Requests()[5])[0] != want {
				t.Errorf("set_persona was answered %q, want %q", toolResults(t, fake.Requests()[5])[0], want)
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
