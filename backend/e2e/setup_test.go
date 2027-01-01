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
		newSlack(t, fake, fakeslack.Config{})
		r := start(t, t.TempDir(), fake)
		res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`)
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		return r, fake, r.watch(t)
	}

	t.Run("setup.41 a new bot's chat opens with the greeting, with no model call", func(t *testing.T) {
		t.Parallel()
		_, fake, feed := newBot(t)
		got := feed.until(t, "the first snapshot", first)
		assertMessages(t, got.Messages, []api.Message{
			{From: api.FromBot, Text: "Hi, I'm Scout."},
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

	t.Run("setup.44 an ask is stored and shows after the run's reply, also to a later watcher", func(t *testing.T) {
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
		newSlack(t, fake, fakeslack.Config{})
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
		equal(t, "a brief with he", results[1], `Not proposed: it says "he", a word Sam hasn't written recently. `+
			`Use their name or "they" instead, then propose it again.`)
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
		equal(t, "her", results[0], `Not proposed: it says "her", a word Sam hasn't written recently. `+
			`Use their name or "they" instead, then propose it again.`)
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
			{"after question 1", p[2], "Skip\n\n[Sam passed over question 1 of 2 and nothing else. Ask question 2 now with ask; propose no brief yet.]"},
			{"after question 2", p[4], "Skip\n\n[Sam passed over question 2 of 2, the last one. Propose the brief from what you know.]"},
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
				"Propose the brief from what else you know.]"},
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
		want := "Skip\n\n[Sam passed over question 2 of 4 and nothing else. Ask question 3 now with ask; propose no brief yet.]"
		if !slices.ContainsFunc(fake.Prompts(), func(p string) bool { return strings.Contains(p, want) }) {
			t.Errorf("no prompt has %q:\n%s", want, strings.Join(fake.Prompts(), "\n---\n"))
		}
	})

	// set is the owner's Set on a persona card.
	set := func(t *testing.T, r *reefd, card int64) api.Card {
		t.Helper()
		res := request(t, r.client, http.MethodPost,
			fmt.Sprintf("%s/api/bots/%d/cards/%d", r.url, r.bot, card), `{"accept":true}`)
		var c api.Card
		decode(t, res, &c)
		return c
	}
	// propose has the bot propose text as its persona and returns the pending card.
	propose := func(t *testing.T, r *reefd, fake *fakeapi.Server, feed *feed, id, text string, messages int) api.Card {
		t.Helper()
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_" + id, Name: _setPersona, Input: `{"text":` + quote(text) + `}`}},
			fakeapi.Reply{Text: "Press Set and I start."},
		)
		r.send(t, id, "Remind me to plan my day.")
		snap := feed.until(t, "the card", committed(messages))
		if len(snap.Cards) == 0 || snap.Cards[len(snap.Cards)-1].State != api.CardPending {
			t.Fatalf("cards %+v, want a pending one last", snap.Cards)
		}
		return snap.Cards[len(snap.Cards)-1]
	}
	const began = "[Sam just set your job."

	t.Run("setup.33 Set on the setup persona starts one run by itself, told the job was just set; a second click, a persona typed in Profile and a later persona card start none", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		card := propose(t, r, fake, feed, "m1", "You remind Sam to plan the day.", 3)
		fake.Queue(fakeapi.Reply{Text: "Shall I do that at 9?"})
		set(t, r, card.ID)
		set(t, r, card.ID)
		got := feed.until(t, "the first run on the job commits", committed(4))
		if m := got.Messages[3]; m.From != api.FromBot || m.Text != "Shall I do that at 9?" {
			t.Errorf("message %+v, want the bot's", m)
		}
		p := fake.Prompts()[2]
		if !strings.Contains(p, began) || !strings.Contains(p, "<recent_chat>") {
			t.Errorf("want a new session told the job was set:\n%s", p)
		}
		if req := sentIn(t, fake.Requests()[2]); req.setup() || !strings.Contains(req.system, "You remind Sam to plan the day.") {
			t.Errorf("the run is not on the job:\n%s", req.system)
		}

		// After an outside read a later persona waits on a card.
		r.connect(t, `["slack"]`)
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_read", Name: "mcp__slack__slack_read_channel",
			Input: `{"channel_id":"eng"}`}})
		later := propose(t, r, fake, feed, "m2", "You remind Sam to plan the week.", 6)
		set(t, r, later.ID)
		// A run that a click started would take this reply, or come before it in the chat.
		fake.Queue(fakeapi.Reply{Text: "Hello."})
		r.send(t, "m3", "hi")
		feed.until(t, "the owner's own run commits", committed(8))

		for _, typed := range []string{"", "You plan."} {
			res := request(t, r.client, http.MethodPatch, fmt.Sprintf("%s/api/bots/%d", r.url, r.bot), `{"persona":`+quote(typed)+`}`)
			if res.StatusCode >= 300 {
				t.Fatalf("persona %q in Profile: %d", typed, res.StatusCode)
			}
		}
		fake.Queue(fakeapi.Reply{Text: "Hello again."})
		r.send(t, "m4", "hi")
		feed.until(t, "the owner's own run commits", committed(10))
		n := 0
		for _, p := range fake.Prompts() {
			// A later run has the line only in <recent_chat>, before its own events.
			if _, own, ok := strings.Cut(p, "</recent_chat>"); ok && strings.Contains(own, began) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d runs were told the job was set, want 1", n)
		}
	})

	t.Run("setup.33 Set starts the first run also when the bot's persona was only spaces", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		res := request(t, r.client, http.MethodPatch, fmt.Sprintf("%s/api/bots/%d", r.url, r.bot), `{"persona":" \n"}`)
		if res.StatusCode >= 300 {
			t.Fatalf("a blank persona in Profile: %d", res.StatusCode)
		}
		card := propose(t, r, fake, feed, "m1", "You plan.", 3)
		fake.Queue(fakeapi.Reply{Text: "Shall I do that at 9?"})
		set(t, r, card.ID)
		feed.until(t, "the first run on the job commits", committed(4))
	})

	t.Run("briefs.40 a run with no message of the owner, such as the one Set starts, closes nothing", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		card := propose(t, r, fake, feed, "m1", "You remind Sam to plan the day.", 3)
		const lena = "gmail:t_lena"
		ledgerRow(t, r.home, r.bot, lena, "Lena waits for the invoice", "open", 3, 1)
		use := resolveCall(1, lena, "Invoice for Lena. Sent.")
		fake.Queue(fakeapi.Reply{Tool: &use}, fakeapi.Reply{Text: "Shall I do that at 9?"})
		set(t, r, card.ID)
		feed.until(t, "the first run on the job commits", committed(4))
		reqs := fake.Requests()
		want := []string{"only Sam's own message can close an item, and this run has none"}
		if got := toolResults(t, reqs[len(reqs)-1]); len(got) == 0 || !slices.Equal(got[len(got)-1:], want) {
			t.Errorf("resolve_item answered %q, want %q", got, want)
		}
		if got := column(t, r.home, "SELECT status FROM ledger"); !slices.Equal(got, []string{"open"}) {
			t.Errorf("the item is %q, want open", got)
		}
	})

	// needing has a new bot propose a job that uses needs, with only Slack on, and returns the card.
	needing := func(t *testing.T, r *reefd, fake *fakeapi.Server, feed *feed, needs string) api.Card {
		t.Helper()
		r.connect(t, `["slack","github:pulls"]`)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: _setPersona,
				Input: `{"text":"You write Sam's update.","needs":` + needs + `}`}},
			fakeapi.Reply{Text: "Press Set and I start."},
		)
		r.send(t, "m1", "Write my weekly update.")
		snap := feed.until(t, "the card", committed(3))
		if len(snap.Cards) != 1 {
			t.Fatalf("cards %+v, want one", snap.Cards)
		}
		return snap.Cards[0]
	}
	t.Run("setup.36 a persona card keeps the sources its job uses, and the bot is told which are off; one Reef doesn't have is refused with why", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		card := needing(t, r, fake, feed, `["slack","github:pulls","github:ci","coding","web"]`)
		if want := []string{"slack", "github:pulls", "github:ci", "coding", "web"}; !slices.Equal(card.Needs, want) {
			t.Errorf("needs %v, want %v", card.Needs, want)
		}
		equal(t, "the answer", toolResults(t, fake.Requests()[1])[0],
			`{"status":"pending_approval","action":"persona","visible_to_owner":true,"off":["GitHub","Coding","Web search"]}`)

		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _setPersona,
				Input: `{"text":"You sort Sam's mail.","needs":["gmail"]}`}},
			fakeapi.Reply{Text: "I can't read email."},
		)
		r.send(t, "m2", "Sort my mail.")
		if n := len(feed.until(t, "the run commits", committed(5)).Cards); n != 1 {
			t.Errorf("%d cards, want 1", n)
		}
		equal(t, "the refusal", toolResults(t, fake.Requests()[3])[0], `Not proposed: needs has "gmail". It takes only `+
			"slack, github:code, github:pulls, github:issues, github:ci, coding, web; leave out any other source.")

		r.connect(t, `["github","github:pulls"]`)
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_3", Name: _setPersona,
				Input: `{"text":"You write Sam's update.","needs":["github:pulls","github:ci"]}`}},
			fakeapi.Reply{Text: "Press Set and I start."},
		)
		r.send(t, "m3", "No Slack, please.")
		cards := feed.until(t, "the run commits", committed(7)).Cards
		if len(cards) != 2 || cards[0].State != api.CardReplaced || !slices.Equal(cards[1].Needs, []string{"github:pulls", "github:ci"}) {
			t.Errorf("cards %+v, want the same persona with other needs in place of the first", cards)
		}
		equal(t, "the answer with GitHub on", toolResults(t, fake.Requests()[5])[0],
			`{"status":"pending_approval","action":"persona","visible_to_owner":true,"off":["GitHub CI"]}`)
	})
	t.Run("setup.37 the run that Set starts is told which sources its job uses were off at the click, and can name none itself", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct{ name, needs, want string }{
			{"off", `["slack","web","coding"]`, "Off when they set it: Coding."},
			{"none off", `["slack","web"]`, ""},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				r, fake, feed := newBot(t)
				card := needing(t, r, fake, feed, tt.needs)
				r.web(t, true) // off when the job was proposed, on at the click
				fake.Queue(fakeapi.Reply{Text: "Here's a draft."})
				set(t, r, card.ID)
				feed.until(t, "the first run on the job commits", committed(4))
				if reqs := fake.Requests(); !strings.Contains(string(reqs[0]), `"needs":{`) || strings.Contains(string(reqs[2]), `"needs":{`) {
					t.Error("want set_persona to take needs in setup, and not after it")
				}
				p := fake.Prompts()[2]
				if !strings.Contains(p, began) || strings.Contains(p, "Off when they set it") != (tt.want != "") ||
					!strings.Contains(p, tt.want) {
					t.Errorf("want the job set and %q:\n%s", tt.want, p)
				}
			})
		}
	})

	// readThenSet has setup search the web, sets its persona, and wants the follow-up that the bot then
	// schedules to be a card: in the run Set starts, or when that one fails in the owner's next.
	readThenSet := func(t *testing.T, fails bool) {
		t.Helper()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		r.web(t, true)
		c := newTalk(t, r, fake)
		c.search("fares BLR to DEL", "Fares start at 4,100 rupees.")
		c.say(t, call{_setPersona, `{"text":"You find fares for Sam."}`})
		card := c.feed.until(t, "the chat", first).Cards[0]

		_, at, _ := inDays(2)
		f := scheduleCall("Fares", at, "Check the fares.")
		schedules := func() {
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_f", Name: f.name, Input: f.input}},
				fakeapi.Reply{Text: "I'd check again in two days."},
			)
		}
		held := func(t *testing.T, snap api.Snapshot) {
			t.Helper()
			if n := len(snap.Cards); n != 2 || snap.Cards[1].Kind != api.CardFollowup || snap.Cards[1].State != api.CardPending {
				t.Errorf("cards %+v, want the set one, then a pending follow-up card", snap.Cards)
			}
		}
		if fails {
			n := len(fake.Requests())
			fake.Queue(fakeapi.Reply{Status: http.StatusForbidden})
			set(t, r, card.ID)
			c.feed.until(t, "the run fails", func(s api.Snapshot) bool { return s.Running == nil && len(fake.Requests()) == n+1 })
			schedules()
			r.send(t, "again", "hello?")
			held(t, c.feed.until(t, "the owner's run commits", committed(5)))
			return
		}
		schedules()
		set(t, r, card.ID)
		held(t, c.feed.until(t, "the first run on the job commits", committed(4)))
	}
	t.Run("setup.34 the run that Set starts keeps what setup read from outside: a follow-up it schedules is a card", func(t *testing.T) {
		t.Parallel()
		readThenSet(t, false)
	})
	t.Run("setup.35 when the run that Set started fails, the owner's next message keeps what setup read from outside too", func(t *testing.T) {
		t.Parallel()
		readThenSet(t, true)
	})

	t.Run("setup.35 when the run that Set started fails, no other starts by itself; the owner's next message is told", func(t *testing.T) {
		t.Parallel()
		r, fake, feed := newBot(t)
		card := propose(t, r, fake, feed, "m1", "You remind Sam to plan the day.", 3)
		fake.Queue(fakeapi.Reply{Status: http.StatusForbidden})
		set(t, r, card.ID)
		feed.until(t, "the run fails", func(s api.Snapshot) bool { return s.Running == nil && len(fake.Requests()) == 3 })
		fake.Queue(fakeapi.Reply{Text: "Shall I do that at 9?"})
		r.send(t, "m2", "hello?")
		feed.until(t, "the owner's run commits", committed(5))
		ps := fake.Prompts()
		if len(ps) != 4 || !strings.Contains(ps[3], "hello?") || !strings.Contains(ps[3], began) {
			t.Errorf("want one more run, told of both:\n%s", strings.Join(ps[2:], "\n---\n"))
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
			fakeapi.Reply{Text: "Press Set and I start."},
		)
		r.send(t, "m1", "Draft my emails, short and warm.")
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

		fake.Queue(fakeapi.Reply{Text: "Paste me the first email."})
		if done := set(t, r, got.Cards[0].ID); done.State != api.CardDone || done.Final != brief {
			t.Fatalf("click: %+v", done)
		}
		equal(t, "persona", persona(t, r), brief)
		feed.until(t, "the first run on the job commits", committed(6))

		t.Run("setup.8 once the persona is set the next run is normal, and set_persona stays, as a card", func(t *testing.T) {
			// After an outside read a later persona waits on a card.
			r.connect(t, `["slack"]`)
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_read", Name: "mcp__slack__slack_read_channel",
					Input: `{"channel_id":"eng"}`}},
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: _setPersona,
					Input: `{"text":"You draft Sam's emails, shorter."}`}},
				fakeapi.Reply{Text: "Here's a draft."},
			)
			r.send(t, "m2", "Reply to Dana")
			got := feed.until(t, "the run commits", committed(8))
			next := sentIn(t, fake.Requests()[5])
			if strings.Contains(next.system, "You are a new personal bot") || !slices.Contains(next.tools, _setPersona) ||
				!strings.Contains(next.system, "<persona>\n"+brief+"\n</persona>") {
				t.Errorf("next run not normal:\ntools %v\n%s", next.tools, next.system)
			}
			if want := _personaHeld; toolResults(t, fake.Requests()[7])[1] != want {
				t.Errorf("set_persona was answered %q, want %q", toolResults(t, fake.Requests()[7])[1], want)
			}
			if n := len(got.Cards); n != 2 || got.Cards[1].Kind != api.CardPersona || got.Cards[1].State != api.CardPending ||
				got.Cards[1].Text != "You draft Sam's emails, shorter." {
				t.Errorf("cards %+v, want the set card, then one pending persona card", got.Cards)
			}
			equal(t, "persona", persona(t, r), brief)
		})
	})
}
