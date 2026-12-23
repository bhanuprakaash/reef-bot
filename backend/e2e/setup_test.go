package e2e

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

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
		t.Run("setup.6 a persona typed in Profile ends setup", func(t *testing.T) {
			if req := sentIn(t, fake.Requests()[0]); !req.setup() {
				t.Fatalf("first run not in setup:\ntools %v\n%s", req.tools, req.system)
			}
			req := sentIn(t, fake.Requests()[4])
			if strings.Contains(req.system, "You are a new personal bot") ||
				!strings.Contains(req.system, "<persona>\nPlan Sam's week.\n</persona>") {
				t.Errorf("still in setup:\ntools %v\n%s", req.tools, req.system)
			}
			if p := fake.Prompts()[4]; !strings.Contains(p, "<recent_chat>") {
				t.Errorf("resumed the setup session:\n%s", p)
			}
		})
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

		t.Run("setup.18 a second ask in a run and a bad ask are refused", func(t *testing.T) {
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
	})

	t.Run("setup.16 text written beside an ask is dropped", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Text: "Here is the brief. Is it right?", Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _ask,
				Input: question}},
			fakeapi.Reply{Text: "Okay."},
		)
		r.send(t, "m1", "Docs")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "reply", got.Messages[2].Text, "")
	})

	t.Run("setup.19 a new session is told the questions it asked", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _ask, Input: question}},
			fakeapi.Reply{Text: "Okay."},
		)
		r.send(t, "m1", "Writing")
		feed.until(t, "the run commits", committed(3))
		ageLastRun(t, r.home, 61*time.Minute)
		fake.Queue(fakeapi.Reply{Text: "Okay."})
		r.send(t, "m2", "Emails")
		feed.until(t, "the run commits", committed(5))
		if p := fake.Prompts()[2]; !strings.Contains(p, "<recent_chat>") ||
			!strings.Contains(p, "I asked: What do you write most? (Emails / Slack replies / Docs)") {
			t.Errorf("the new session was not told the question:\n%s", p)
		}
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

	t.Run("setup.16 text written beside a memory save after an ask is dropped too", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _ask, Input: question}},
			fakeapi.Reply{Text: "Noted.", Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__memory__remember",
				Input: `{"file":"notes.md","line":"Writes mostly docs"}`}},
			fakeapi.Reply{}, fakeapi.Reply{}, // claude asks once more after a reply with no visible output
		)
		r.send(t, "m1", "Docs")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "reply", got.Messages[2].Text, "")
	})

	t.Run("setup.24 a setup run's system prompt has <capabilities> from the bot's switches now", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fakeslack.New(t, fake, fakeslack.Config{})
		r := start(t, t.TempDir(), fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		feed := r.watch(t)
		r.connect(t, `["slack","github","github:code","github:ci"]`)
		if res := r.patch(t, r.bot, `{"coding":"explore"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("coding: %d", res.StatusCode)
		}

		fake.Queue(fakeapi.Reply{Text: "What do you write most?"})
		r.send(t, "m1", "Writing")
		feed.until(t, "the run commits", committed(3))
		want := `<capabilities>
Slack: read channels and threads; a message goes out only after Sam approves it
GitHub code: read repositories, files, branches and commits
GitHub pull requests: Not connected yet
GitHub issues: Not connected yet
GitHub CI: read workflow runs and job logs
Coding: explore jobs that read a repo and answer questions about its code
Web: Not connected yet
</capabilities>`
		if system := sentIn(t, fake.Requests()[0]).system; !strings.Contains(system, want) {
			t.Errorf("system prompt lacks\n%s\n\nin\n%s", want, system)
		}

		r.web(t, true)
		fake.Queue(fakeapi.Reply{Text: "And who do you write for?"})
		r.send(t, "m2", "Docs")
		feed.until(t, "the run commits", committed(5))
		system := sentIn(t, fake.Requests()[1]).system
		if !strings.Contains(system, "\nWeb: search the web, and research jobs that read pages and report\n</capabilities>") {
			t.Errorf("system prompt after turning Web on:\n%s", system)
		}

		r.connect(t, `["slack","github:code","github:ci"]`)
		fake.Queue(fakeapi.Reply{Text: "Who reads them?"})
		r.send(t, "m2b", "Sam")
		feed.until(t, "the run commits", committed(7))
		system = sentIn(t, fake.Requests()[2]).system
		for _, line := range []string{"GitHub code: Not connected yet", "GitHub CI: Not connected yet"} {
			if !strings.Contains(system, "\n"+line+"\n") {
				t.Errorf("system prompt with GitHub groups but no GitHub lacks %q:\n%s", line, system)
			}
		}

		if res := r.patch(t, r.bot, `{"persona":"You draft Sam's docs."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("persona: %d", res.StatusCode)
		}
		fake.Queue(fakeapi.Reply{Text: "Here."})
		r.send(t, "m3", "Hello")
		feed.until(t, "the run commits", committed(9))
		if system := sentIn(t, fake.Requests()[3]).system; strings.Contains(system, "capabilities") {
			t.Errorf("a chat run's system prompt names capabilities:\n%s", system)
		}
	})

	t.Run("setup.25 in setup a brief that doesn't begin with You, or says he, she or her when the owner never did, is refused with why and makes no card", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		const begin = `Not proposed: the brief must begin with "You", addressed to you, the bot: never "I", "my" or ` +
			`anything else. Rewrite it and call set_persona again.`
		propose := func(id, text string) fakeapi.Reply {
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: _setPersona, Input: `{"text":` + quote(text) + `}`}}
		}
		fake.Queue(
			propose("toolu_0", "I track Dana's reports."),
			propose("toolu_1", "You track Dana's reports, and tell Sam when he is late."),
			fakeapi.Reply{Text: "Which reports?"},
		)
		r.send(t, "m1", "Dana sends me reports on Fridays, and she is often late.")
		got := feed.until(t, "the run commits", committed(3))
		results := toolResults(t, fake.Requests()[2])
		equal(t, "a brief that begins with I", results[0], begin)
		equal(t, "a brief with he", results[1], `Not proposed: the brief says "he", a word Sam never wrote. `+
			`Use their name or "they" instead, then call set_persona again.`)
		if len(got.Cards) != 0 {
			t.Errorf("cards %+v, want none", got.Cards)
		}

		// she was said in an earlier run, her never was.
		fake.Queue(
			propose("toolu_2", "You track Dana's reports, and tell Sam when her report is late."),
			propose("toolu_3", "You track Dana's reports, and tell Sam when she is late."),
			fakeapi.Reply{Text: "Is that right?"},
		)
		r.send(t, "m2", "Yes, the Friday ones")
		got = feed.until(t, "the run commits", committed(5))
		results = toolResults(t, fake.Requests()[5])
		equal(t, "her", results[0], `Not proposed: the brief says "her", a word Sam never wrote. `+
			`Use their name or "they" instead, then call set_persona again.`)
		equal(t, "she, said in an earlier run", results[1], _personaHeld)
		if len(got.Cards) != 1 || got.Cards[0].State != api.CardPending ||
			got.Cards[0].Text != "You track Dana's reports, and tell Sam when she is late." {
			t.Errorf("cards %+v, want one pending persona card with she", got.Cards)
		}
		equal(t, "persona", persona(t, r), "")
	})

	t.Run("setup.26 Skip goes on to the next question; on the last one it asks for the brief", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		ask := func(n int) []fakeapi.Reply {
			return []fakeapi.Reply{
				{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", n), Name: _ask,
					Input: fmt.Sprintf(`{"question":"Q%d?","options":["A","B"],"n":%d,"of":2}`, n, n)}},
				{Text: "Okay."},
			}
		}
		fake.Queue(slices.Concat(ask(1), ask(2), []fakeapi.Reply{{Text: "You plan. Right?"}, {Text: "Sure."}})...)
		r.send(t, "m1", "Planning")
		feed.until(t, "question 1", committed(3))
		r.send(t, "m2", "Skip")
		got := feed.until(t, "question 2", committed(5))
		equal(t, "the owner's message in the chat", got.Messages[3].Text, "Skip")
		r.send(t, "m3", "Skip")
		feed.until(t, "the brief", committed(7))
		r.send(t, "m4", "Skip")
		feed.until(t, "the last reply", committed(9))
		p := fake.Prompts()
		for _, tt := range []struct{ name, prompt, want string }{
			{"after question 1", p[2], "Skip\n\n[Sam passed over question 1 of 2 and nothing else. Ask question 2 now with ask; write no brief yet.]"},
			{"after question 2", p[4], "Skip\n\n[Sam passed over question 2 of 2, the last one. Write the brief from what you know.]"},
		} {
			if !strings.Contains(tt.prompt, tt.want) {
				t.Errorf("%s the prompt lacks %q:\n%s", tt.name, tt.want, tt.prompt)
			}
		}
		if strings.Contains(p[5], "passed over") {
			t.Errorf("no question was open, but the prompt says one was skipped:\n%s", p[5])
		}
	})

	t.Run("setup.29 Skip on a question gone back to starts no run while another is open: the next answer's run is told; with none open it asks for the brief", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		ask := func(n int) []fakeapi.Reply {
			return []fakeapi.Reply{
				{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", n), Name: _ask,
					Input: fmt.Sprintf(`{"question":"Q%d?","options":["A","B"],"n":%d,"of":2}`, n, n)}},
				{Text: "Okay."},
			}
		}
		fake.Queue(slices.Concat(ask(1), ask(2), []fakeapi.Reply{{Text: "You plan. Right?"}, {Text: "You plan, then?"}})...)
		answer := func(id, text string, question int64) {
			t.Helper()
			body := fmt.Sprintf(`{"id":%q,"text":%q,"question":%d}`, id, text, question)
			res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/messages", r.url, r.bot), body)
			if res.StatusCode != http.StatusAccepted {
				t.Fatalf("send %s: %d", id, res.StatusCode)
			}
		}
		r.send(t, "m1", "Planning")
		first := feed.until(t, "question 1", committed(3)).Questions[0].ID
		answer("m2", "A", first)
		second := feed.until(t, "question 2", committed(5)).Questions[1].ID
		answer("m3", "Skip", first)
		got := feed.until(t, "the skip in the chat", func(s api.Snapshot) bool { return len(s.Messages) == 6 })
		if m := got.Messages[5]; m.Question != first || got.Running != nil {
			t.Errorf("the skip names question %d, run %+v; want %d and no run", m.Question, got.Running, first)
		}
		answer("m4", "B", second)
		got = feed.until(t, "the brief", committed(8))
		if len(got.Questions) != 2 {
			t.Errorf("questions %+v, want the first two and no new copy", got.Questions)
		}
		answer("m5", "Skip", first)
		feed.until(t, "the brief again", committed(10))
		p := fake.Prompts()
		if len(p) != 6 {
			t.Fatalf("%d calls to the model, want 6: none for the skip while question 2 was open", len(p))
		}
		for _, tt := range []struct{ name, prompt, want string }{
			{"question 1, with 2 open", p[4], "[Sam went back and passed over question 1 of 2: drop any answer they gave to it.]\n\nB"},
			{"question 1, with none open", p[5], "Skip\n\n[Sam went back and passed over question 1 of 2 and nothing else: drop any answer they gave to it. " +
				"Write the brief from what else you know.]"},
		} {
			if !strings.Contains(tt.prompt, tt.want) {
				t.Errorf("%s: the prompt lacks %q:\n%s", tt.name, tt.want, tt.prompt)
			}
		}
	})

	t.Run("setup.32 a routine's message under an open setup question leaves it open: Skip still asks the next one", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		ask := func(n int) []fakeapi.Reply {
			return []fakeapi.Reply{
				{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", n), Name: _ask,
					Input: fmt.Sprintf(`{"question":"Q%d?","options":["A","B"],"n":%d,"of":4}`, n, n)}},
				{Text: "Okay."},
			}
		}
		told := notify("toolu_n", "Standup is at nine.", "[]")
		fake.Queue(slices.Concat(ask(1), ask(2), []fakeapi.Reply{{Tool: &told}, {Text: "Told."}}, ask(3))...)
		answer := func(id, text string, question int64) {
			t.Helper()
			body := fmt.Sprintf(`{"id":%q,"text":%q,"question":%d}`, id, text, question)
			res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/messages", r.url, r.bot), body)
			if res.StatusCode != http.StatusAccepted {
				t.Fatalf("send %s: %d", id, res.StatusCode)
			}
		}
		r.send(t, "m1", "Planning")
		first := feed.until(t, "question 1", committed(3)).Questions[0].ID
		answer("m2", "A", first)
		second := feed.until(t, "question 2", committed(5)).Questions[1].ID
		r.runNow(t, r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Remind me."}).ID)
		feed.until(t, "the routine's message", hasBriefs(1))
		answer("m3", "Skip", second)
		feed.until(t, "question 3", func(s api.Snapshot) bool { return s.Running == nil && len(s.Questions) == 3 })
		want := "Skip\n\n[Sam passed over question 2 of 4 and nothing else. Ask question 3 now with ask; write no brief yet.]"
		if !slices.ContainsFunc(fake.Prompts(), func(p string) bool { return strings.Contains(p, want) }) {
			t.Errorf("no prompt has %q:\n%s", want, strings.Join(fake.Prompts(), "\n---\n"))
		}
	})

	t.Run("setup.23 set_persona in setup makes a persona card and saves nothing; Set saves the card's text as it is", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_0", Name: _setPersona, Input: `{"text":"   "}`}},
			fakeapi.Reply{Text: "Sorry."},
		)
		r.send(t, "m0", "Draft my emails.")
		got := feed.until(t, "the run commits", committed(3))
		equal(t, "blank persona result", toolResults(t, fake.Requests()[1])[0], "could not save your persona")
		if len(got.Notices) != 0 || len(got.Cards) != 0 {
			t.Errorf("notices %+v cards %+v, want none", got.Notices, got.Cards)
		}
		equal(t, "persona", persona(t, r), "")

		brief := "You draft Sam's emails,  short and warm.\n\nNever “formal” — keep it plain."
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _setPersona,
				Input: `{"text":` + quote(brief) + `}`}},
			fakeapi.Reply{Text: "Is that right?"},
		)
		r.send(t, "m1", "Draft my emails, short and warm. Yes, that brief is right.")
		got = feed.until(t, "the run commits", committed(5))
		equal(t, "tool result", toolResults(t, fake.Requests()[3])[0], _personaHeld)
		if len(got.Notices) != 0 {
			t.Errorf("notices %+v, want none", got.Notices)
		}
		if len(got.Cards) != 1 || got.Cards[0].Kind != api.CardPersona || got.Cards[0].State != api.CardPending ||
			got.Cards[0].Text != brief || got.Cards[0].Old != "" {
			t.Fatalf("cards %+v, want one pending persona card with the brief and no old persona", got.Cards)
		}
		equal(t, "persona before the click", persona(t, r), "")

		res := request(t, r.client, http.MethodPost,
			fmt.Sprintf("%s/api/bots/%d/cards/%d", r.url, r.bot, got.Cards[0].ID), `{"accept":true}`)
		var done api.Card
		decode(t, res, &done)
		if done.State != api.CardDone || done.Final != brief {
			t.Fatalf("click: %d %+v", res.StatusCode, done)
		}
		equal(t, "persona", persona(t, r), brief)

		t.Run("setup.8 once the persona is set the next run is normal, and set_persona stays, as a card", func(t *testing.T) {
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _setPersona,
					Input: `{"text":"You draft Sam's emails, shorter."}`}},
				fakeapi.Reply{Text: "Here's a draft."},
			)
			r.send(t, "m2", "Reply to Dana")
			got := feed.until(t, "the run commits", committed(7))
			next := sentIn(t, fake.Requests()[4])
			if strings.Contains(next.system, "You are a new personal bot") || !slices.Contains(next.tools, _setPersona) ||
				!strings.Contains(next.system, "<persona>\n"+brief+"\n</persona>") {
				t.Errorf("next run not normal:\ntools %v\n%s", next.tools, next.system)
			}
			// claude keeps a resumed session's first system prompt and tools, so this is a new session.
			if p := fake.Prompts()[4]; !strings.Contains(p, "<recent_chat>") {
				t.Errorf("next run resumed:\n%s", p)
			}
			if want := _personaHeld; toolResults(t, fake.Requests()[5])[0] != want {
				t.Errorf("set_persona was answered %q, want %q", toolResults(t, fake.Requests()[5])[0], want)
			}
			if n := len(got.Cards); n != 2 || got.Cards[1].Kind != api.CardPersona || got.Cards[1].State != api.CardPending ||
				got.Cards[1].Text != "You draft Sam's emails, shorter." {
				t.Errorf("cards %+v, want the set card, then one pending persona card", got.Cards)
			}
			equal(t, "persona", persona(t, r), brief)
		})
	})
}
