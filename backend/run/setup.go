package run

import (
	"context"
	"encoding/json"
	"strings"

	"reefbot/api"
	"reefbot/protocol"
)

// Greeting is a new bot's first message, written by Reef with no model call.
func Greeting(name string) string {
	return "Hi, I'm " + name + ". What should I do for you?"
}

// _setPersona is the one tool of the setup server, as the gate sees it.
const _setPersona = "mcp__setup__set_persona"

// setupServer is the bot's tool for its persona: it saves while the persona is empty, and after
// that proposes the new persona as a card.
func setupServer(owner string) protocol.Server {
	return protocol.Server{Name: "setup", Tools: []protocol.Tool{{
		Name: "set_persona",
		Description: "Save your job and voice as your persona, replacing the whole text. Only after " +
			owner + " agreed to the brief; in their words. After setup, this proposes the new whole " +
			"persona as a card for them to set. When " + owner + " gives you a standing duty (something " +
			"to watch or do from now on), call this with your whole persona with it merged in; loops.md is " +
			"only for one-off promises and people waiting, and how " + owner + " likes things goes to me.md.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},` +
			`"required":["text"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}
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
