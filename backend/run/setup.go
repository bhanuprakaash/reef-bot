package run

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// Greeting is a new bot's first message, written by Reef with no model call.
func Greeting(name string) string {
	return "Hi, I'm " + name + ". What should I do for you?"
}

// _setPersona is the one tool of the setup server, as the gate sees it.
const _setPersona = "mcp__setup__set_persona"

// setupServer is the bot's tool for its persona: it saves while the persona is empty, and after
// that proposes the new persona as a card. While the persona is empty it also has ask.
func setupServer(owner string, setup bool) protocol.Server {
	srv := protocol.Server{Name: "setup", Tools: []protocol.Tool{{
		Name: "set_persona",
		Description: "Save your job and voice as your persona, replacing the whole text. In setup, only after " +
			owner + " agreed to the brief, and text is that brief copied from your reply exactly: add, drop " +
			"and reword nothing. After setup, this proposes the new whole " +
			"persona as a card they see, so don't describe it. When " + owner + " gives you a standing " +
			"duty (something to watch or do from now on), call this with your whole persona with it " +
			"merged in, and a habit for the start of a chat written as what you do once in your first " +
			"reply of the day, never as opening a chat; loops.md is " +
			"only for one-off promises and people waiting, and how " + owner + " likes things goes to me.md.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},` +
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

// setPersona saves the persona set_persona was given; saved is true when it was.
func (wk *Worker) setPersona(ctx context.Context, b *bot, input json.RawMessage) (res protocol.CallToolResult, saved bool) {
	var in struct {
		Text string `json:"text"`
	}
	text := ""
	if json.Unmarshal(input, &in) == nil {
		text = strings.TrimSpace(in.Text)
	}
	if text == "" {
		return toolText("could not save your persona", true), false
	}
	if _, err := wk.UpdateBot(ctx, b.id, api.UpdateBot{Persona: &text}); err != nil {
		wk.log.Warn("persona not saved", "bot", b.id, "err", err)
		return toolText("could not save your persona", true), false
	}
	return toolText("Saved.", false), true
}

func toolText(s string, isError bool) protocol.CallToolResult {
	return protocol.CallToolResult{
		Content: []protocol.TextContent{{Type: "text", Text: s}}, IsError: isError,
	}
}
