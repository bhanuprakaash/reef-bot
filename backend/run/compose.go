package run

// compose.go is the one file in run that knows the features: the tools a run has, the gate that
// answers each tool call before it runs, the dispatch of a tool call to the package that owns it,
// the status sentences and what a finished run's reply gets from them. A feature adds its line here;
// worker.go keeps no feature logic.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"reefbot/api"
	"reefbot/cards"
	"reefbot/connections"
	"reefbot/engine"
	"reefbot/memory"
	"reefbot/prompt"
	"reefbot/protocol"
	"reefbot/store"
)

// toolset is the tools of one run.
type toolset struct {
	servers    []protocol.Server          // ours, served in the engine
	mcp        map[string]json.RawMessage // connectors claude connects to itself
	disallowed []string                   // tools hidden from the model
	// described is the tool list as bytes for the session hash: claude keeps a resumed session's
	// first tool list, so a run with other tools must not resume it.
	described []byte
}

// tools returns the tools of the claimed run: memory and progress, set_persona while the persona
// is empty, the connectors of the bot's connections, and a send card tool for a bot with Slack.
func (wk *Worker) tools(ctx context.Context, c store.Claim) (toolset, error) {
	t := toolset{servers: memoryServers(c)}
	conn, err := wk.conn.ForRun(ctx, c.Connections)
	if err != nil {
		return toolset{}, err
	}
	t.mcp, t.disallowed = conn.MCPServers, conn.Disallowed
	if _, ok := t.mcp[connections.Slack]; ok {
		t.servers = append(t.servers, cards.Servers()...)
	}
	t.described, err = json.Marshal(struct {
		Servers     []protocol.Server `json:"servers"`
		Connections []string          `json:"connections"`
	}{t.servers, slices.Sorted(maps.Keys(t.mcp))})
	if err != nil {
		return toolset{}, fmt.Errorf("describe tools: %w", err)
	}
	return t, nil
}

// spec is the engine's spec for the planned run.
func (wk *Worker) spec(ctx context.Context, b *bot, c store.Claim, pl prompt.Plan,
	t toolset) engine.Spec {
	return engine.Spec{
		Prompt: pl.Prompt, SystemPrompt: pl.System, Model: c.Model, Effort: c.Effort,
		Resume: pl.Resume, Servers: t.servers, MCPServers: t.mcp, DisallowedTools: t.disallowed,
		Gate:     wk.gate(ctx, b, c, t.servers),
		CallTool: wk.callTool(ctx, b, c, pl),
	}
}

// gate answers canUseTool: Slack's tools as the connections package says, a send becomes a card,
// our other tools allowed, anything else denied.
func (wk *Worker) gate(ctx context.Context, b *bot, c store.Claim,
	servers []protocol.Server) func(protocol.CanUseToolParams) protocol.CanUseToolResult {
	return func(p protocol.CanUseToolParams) protocol.CanUseToolResult {
		if res, ok := connections.Gate(p); ok {
			return res
		}
		if p.ToolName == cards.SendTool {
			res, err := cards.Propose(context.WithoutCancel(ctx), wk.store, c.RunID, c.Owner, p,
				func(text string) cards.Draft {
					id, hash := wk.memory.DraftFor(b.id, text)
					return cards.Draft{ID: id, Hash: hash}
				})
			if err != nil {
				wk.log.Warn("card not stored", "bot", b.id, "run", c.RunID, "err", err)
			}
			b.changed()
			return res
		}
		for _, s := range servers {
			if strings.HasPrefix(p.ToolName, "mcp__"+s.Name+"__") {
				return protocol.CanUseToolResult{Behavior: "allow"}
			}
		}
		return protocol.CanUseToolResult{Behavior: "deny", Message: "No tools in this run."}
	}
}

// callTool passes a call of one of our tools to the package that owns it.
func (wk *Worker) callTool(ctx context.Context, b *bot, c store.Claim,
	pl prompt.Plan) func(protocol.CallToolParams) protocol.CallToolResult {
	return func(p protocol.CallToolParams) protocol.CallToolResult {
		if p.Server == "setup" && p.Tool == "set_persona" {
			res, saved := wk.setPersona(context.WithoutCancel(ctx), b, p.Input)
			if saved {
				wk.notice(ctx, b, c.RunID, p.Tool, "persona")
			}
			return res
		}
		res, saved := wk.memory.Call(b.id, c.Timezone, p, pl.Seen)
		if saved != "" {
			wk.notice(ctx, b, c.RunID, p.Tool, saved)
		}
		return res
	}
}

// reply is the run's reply, with the line a connector adds when its sign-in has expired.
func reply(res engine.Result) string {
	line := connections.SignIn(res.NeedsAuth)
	switch {
	case line == "":
		return res.Reply
	case res.Reply == "":
		return line
	}
	return res.Reply + "\n\n" + line
}

// Connections are the owner's connections as last probed; the first call probes.
func (wk *Worker) Connections(ctx context.Context) ([]api.Connection, error) {
	return wk.conn.List(ctx)
}

// RefreshConnections probes the owner's connections again.
func (wk *Worker) RefreshConnections(ctx context.Context) ([]api.Connection, error) {
	return wk.conn.Refresh(ctx)
}

// validConnections checks that every name is a connection Reef knows and returns them sorted, each
// once.
func validConnections(names []string) ([]string, error) {
	for _, n := range names {
		if !connections.Valid(n) {
			return nil, fmt.Errorf("%w: connection %q is not one Reef knows", ErrInvalid, n)
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(names))), nil
}

// memoryServers are the in-process tools: memory and progress, and set_persona while the persona
// is empty.
func memoryServers(c store.Claim) []protocol.Server {
	s := memory.Servers()
	if strings.TrimSpace(c.Persona) == "" {
		s = append(s, setupServer(c.Owner))
	}
	return s
}

// _sentences are the mock-up's status lines, word for word, by tool name without its server.
var _sentences = map[string]string{
	"read_memory":   "Checking your notes…",
	"remember":      "Updating your notes…",
	"edit_memory":   "Updating your notes…",
	"read_progress": "Opening a saved draft…",
	"save_progress": "Saving a draft…",
	"drop_progress": "Removing a draft…",
	"set_persona":   "Saving your job…",
}

// sentence is the status line for a tool call ("server.tool"), written by our code; a tool without
// one is "Working…".
func sentence(tool string, input json.RawMessage) string {
	if line, ok := connections.Sentence(tool, input); ok {
		return line
	}
	if line, ok := cards.Sentence(tool, input); ok {
		return line
	}
	_, name, _ := strings.Cut(tool, ".")
	if s, ok := _sentences[name]; ok {
		return s
	}
	return "Working…"
}

// known is the index blocks that join memory's in <known>: the bot's pending cards.
func (wk *Worker) known(ctx context.Context, botID int64, owner string) (string, error) {
	pending, err := wk.store.PendingCards(ctx, botID)
	if err != nil {
		return "", err
	}
	return cards.Block(owner, pending), nil
}

// AnswerCard is the owner's click on one of the bot's cards. It runs in reefd's context, so it has
// none of its own: a click that began must end, whether or not the page that made it stays.
// ErrInvalid for an edit with no text, ErrNoCard for no such card.
func (wk *Worker) AnswerCard(botID, id int64, req api.AnswerCard) (api.Card, error) {
	b, err := wk.bot(botID)
	if err != nil {
		return api.Card{}, err
	}
	wk.mu.Lock()
	parent := wk.ctx
	wk.mu.Unlock()
	if parent == nil {
		return api.Card{}, fmt.Errorf("%w: reefd is not running bots", ErrInvalid)
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	c, err := cards.Answer(ctx, wk.store, botID, id, req, cards.Effects{
		Act: func(ctx context.Context, c store.Card, final string) cards.Outcome {
			conn, err := wk.conn.ForRun(ctx, []string{connections.Slack})
			if err != nil {
				return cards.Outcome{State: api.CardFailed, Result: "Slack could not be reached"}
			}
			return cards.Send(ctx, wk.engine, conn.MCPServers, c.Channel, c.ReplyTo, final)
		},
		DraftHash: func(id string) string { return wk.memory.DraftHash(botID, id) },
		DropDraft: func(id string) { wk.memory.DropDraft(botID, id) },
		Changed:   b.changed,
	})
	switch {
	case errors.Is(err, cards.ErrBlank):
		return api.Card{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	case err != nil:
		return api.Card{}, err
	}
	return apiCard(c), nil
}
