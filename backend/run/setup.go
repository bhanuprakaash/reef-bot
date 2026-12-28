package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"reefbot/api"
	"reefbot/connections"
	"reefbot/protocol"
	"reefbot/store"
)

// Greeting is a new bot's first message, written by Reef with no model call.
func Greeting(name string) string {
	return "Hi, I'm " + name + ". What should I do for you?"
}

// _setPersona is the one tool of the setup server, as the gate sees it.
const _setPersona = "mcp__setup__set_persona"

// _needs are the sources a job can use, by the names Bot has for them: a connection, or its Coding or Web
// switch. GitHub is one of its groups, as each is a switch.
var _needs = []string{"slack", "github:code", "github:pulls", "github:issues", "github:ci", "coding", "web"}

// offNow is the names of those needs the switches leave off: GitHub once when it is off itself, else
// each of its groups that is.
func offNow(needs, on []string, coding string, web bool) []string {
	var off []string
	for _, n := range needs {
		name, is := "", slices.Contains(on, n)
		switch n {
		case "coding":
			name, is = "Coding", coding == api.CodingExplore || coding == api.CodingCode
		case "web":
			name, is = "Web search", web
		case connections.Slack:
			name = "Slack"
		default:
			name = "GitHub"
			if slices.Contains(on, connections.GitHub) {
				name = connections.GroupName(n)
			} else {
				is = false
			}
		}
		if !is && !slices.Contains(off, name) {
			off = append(off, name)
		}
	}
	return off
}

// begins is what tells the bot that the owner set its first job, in the run that Set starts. off are the
// sources the job uses that were off at the click; the owner may turn one on before that run.
func begins(owner string, off []string) string {
	s := "[" + owner + " just set your job. Start on it now: if it needs a routine or a reminder, " +
		"propose that; otherwise do its first piece, or say in one line what you need from them to begin. " +
		"A research or code job needs their word first: offer it in one line."
	if len(off) > 0 {
		s += " Off when they set it: " + strings.Join(off, ", ") + ". Unless you have its tools now, propose no " +
			"routine and start no work that needs it: do the rest, and say in one line that they can turn it on " +
			"under the job they just set, then tell you to go on."
	}
	return s + "]"
}

// setupServer is the bot's tool for its persona, which proposes the new persona as a card. While the
// persona is empty the tool also takes needs, and there is ask. With needs after setup, the bot answers a
// request it lacks a source for with a new persona, for the card's button.
func setupServer(owner string, setup bool) protocol.Server {
	needs := ""
	if setup {
		needs = `,"needs":{"description":"every one of these sources the job uses, also one that is off: the ` +
			`card has a button to turn it on","type":"array","items":{"type":"string","enum":["` +
			strings.Join(_needs, `","`) + `"]}}`
	}
	srv := protocol.Server{Name: "setup", Tools: []protocol.Tool{{
		Name: "set_persona",
		Description: "Propose your job and voice as your persona, replacing the whole text: " + owner +
			" sees it as a card and saves it, so don't describe it. When " + owner + " gives you a standing " +
			"duty (something to watch or do from now on), call this with your whole persona with it " +
			"merged in, and a habit for the start of a chat written as what you do once a day, in your " +
			"first reply, never as opening a chat; loops.md is " +
			"only for one-off promises and people waiting, and how " + owner + " likes things goes to me.md.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}` + needs + `},` +
			`"required":["text"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}
	if setup {
		srv.Tools = append(srv.Tools, protocol.Tool{
			Name: "ask",
			Description: "Ask " + owner + " one setup question with 2 to 4 options to pick from. Each " +
				"option names only what your tools can do now. They answer in their next message: an " +
				"option's words, their own, or \"Skip\". Ask only one question per turn. The text you write " +
				"in a turn that asks is never shown: they see the question and options on their own. If " +
				"they asked something else in this message, put its answer in answer; otherwise leave it out.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"question":{"type":"string"},` +
				`"options":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":4},` +
				`"answer":{"description":"an answer to something else they asked in this message, else leave it out",` +
				`"type":"string"},` +
				`"n":{"description":"which question this is, from 1","type":"integer","minimum":1,"maximum":4},` +
				`"of":{"description":"how many questions you plan in all, 4 at most","type":"integer",` +
				`"minimum":1,"maximum":4}},"required":["question","options","n","of"],` +
				`"$schema":"http://json-schema.org/draft-07/schema#"}`),
		})
	}
	return srv
}

// ask stores the setup question the run asked, to show after its reply.
func (wk *Worker) ask(ctx context.Context, b *bot, runID int64, input json.RawMessage) protocol.CallToolResult {
	var in struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
		Answer   string   `json:"answer"`
		N        int      `json:"n"`
		Of       int      `json:"of"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return toolText("the input is not a question with options, n and of", true)
	}
	q := store.Question{Question: strings.TrimSpace(in.Question), Answer: strings.TrimSpace(in.Answer),
		N: in.N, Total: in.Of}
	for _, o := range in.Options {
		if o = strings.TrimSpace(o); o != "" && !slices.Contains(q.Options, o) {
			q.Options = append(q.Options, o)
		}
	}
	switch {
	case q.Question == "":
		return toolText("the question is empty", true)
	case len(q.Options) < 2 || len(q.Options) > 4:
		return toolText("give 2 to 4 different options", true)
	case q.N < 1 || q.Total < q.N || q.Total > 4:
		return toolText("n is which question this is, from 1, and of is how many you plan, n to 4", true)
	}
	switch err := wk.store.AddQuestion(context.WithoutCancel(ctx), runID, q); {
	case errors.Is(err, store.ErrAsked):
		return toolText("You already asked this turn. End your turn with no more text.", true)
	case err != nil:
		wk.log.Warn("question not stored", "bot", b.id, "run", runID, "err", err)
		return toolText("could not show your question", true)
	}
	b.changed()
	return toolText("Asked: they see the question and its options. Their answer comes as their next message. End your turn now: any text you write is not shown.", false)
}

// skipped is what a setup run is told when the owner's message only skips a question the bot asked:
// a bare "Skip" reads to the model as "stop asking", so it is told to go on to the next question. When
// no question is open the owner may have gone back to an earlier one: then it is told which. It is ""
// for any other message. It goes in the prompt alone: the chat keeps the owner's word.
func (wk *Worker) skipped(ctx context.Context, c store.Claim) (string, error) {
	events := slices.DeleteFunc(slices.Clone(c.Events), func(e store.Event) bool { return e.Held })
	if c.Timer != nil || strings.TrimSpace(c.Persona) != "" || len(events) != 1 ||
		events[0].Source != "chat" || !store.Skips(events[0].Text) {
		return "", nil
	}
	open, err := wk.store.OpenQuestion(ctx, c.Bot)
	if err != nil {
		return "", err
	}
	if open.ID == 0 {
		back, err := wk.store.AskedQuestion(ctx, c.Bot, events[0].Question)
		if err != nil || back.ID == 0 {
			return "", err
		}
		return fmt.Sprintf("\n\n[%s went back and passed over question %d of %d and nothing else: drop any "+
			"answer they gave to it. Propose the brief from what else you know.]", c.Owner, back.N, back.Total), nil
	}
	if open.N < open.Total {
		return fmt.Sprintf("\n\n[%s passed over question %d of %d and nothing else. Ask question %d now with ask; "+
			"propose no brief yet.]", c.Owner, open.N, open.Total, open.N+1), nil
	}
	return fmt.Sprintf("\n\n[%s passed over question %d of %d, the last one. Propose the brief from what you know.]",
		c.Owner, open.N, open.Total), nil
}

// heldSkips is the run's events with each held skip said in full: a bare "Skip" beside the owner's
// answer would read as part of it. One whose question they have answered since is left out.
func (wk *Worker) heldSkips(ctx context.Context, c store.Claim) ([]store.Event, error) {
	var out []store.Event
	for i, e := range c.Events {
		if !e.Held {
			out = append(out, e)
			continue
		}
		if slices.ContainsFunc(c.Events[i+1:], func(later store.Event) bool { return later.Question == e.Question }) {
			continue
		}
		back, err := wk.store.AskedQuestion(ctx, c.Bot, e.Question)
		if err != nil {
			return nil, err
		}
		e.Text = fmt.Sprintf("[%s went back and passed over question %d of %d: drop any answer they gave to it.]",
			c.Owner, back.N, back.Total)
		out = append(out, e)
	}
	return out, nil
}

var (
	_you      = regexp.MustCompile(`^You\b`)
	_gendered = regexp.MustCompile(`(?i)\b(he|she|his|her|him|hers|himself|herself)\b`)
)

// _saidExchanges is how many earlier exchanges count as what the owner said: far more than setup's
// four questions, and few enough that a word from an old topic doesn't count.
const _saidExchanges = 20

// badBrief is why a setup brief can't be proposed, "" when it can: it begins with the word You. The
// model is told why and writes it again.
func badBrief(text string) string {
	if !_you.MatchString(text) {
		return `Not proposed: the brief must begin with "You", addressed to you, the bot: never "I", "my" or ` +
			`anything else. Rewrite it and call set_persona again.`
	}
	return ""
}

// badPronoun is why text can't be proposed for the persona or me.md, "" when it can: it has no
// gendered pronoun (_gendered) that isn't in said, the owner's words and the text it replaces.
func badPronoun(owner, text string, said []string) string {
	wrote := map[string]bool{}
	for _, s := range said {
		for _, w := range _gendered.FindAllString(s, -1) {
			wrote[strings.ToLower(w)] = true
		}
	}
	for _, w := range _gendered.FindAllString(text, -1) {
		if !wrote[strings.ToLower(w)] {
			return fmt.Sprintf(`Not proposed: it says "%s", a word %s hasn't written recently. Use their name or `+
				`"they" instead, then propose it again.`, w, owner)
		}
	}
	return ""
}

// ownerSaid is what the owner wrote to the bot: this run's messages and those of its last exchanges.
func (wk *Worker) ownerSaid(ctx context.Context, c store.Claim) ([]string, error) {
	said, err := wk.store.OwnerSaid(ctx, c.Bot, _saidExchanges)
	if err != nil {
		return nil, err
	}
	for _, e := range c.Events {
		if e.Source == "chat" {
			said = append(said, e.Text)
		}
	}
	return said, nil
}

func toolText(s string, isError bool) protocol.CallToolResult {
	return protocol.CallToolResult{
		Content: []protocol.TextContent{{Type: "text", Text: s}}, IsError: isError,
	}
}
