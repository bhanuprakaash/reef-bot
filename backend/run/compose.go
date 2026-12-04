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
	"time"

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

// tools returns the tools of the claimed run: memory and progress, set_persona, the connectors of
// the bot's connections, and a send card tool for a bot with Slack.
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

// spec is the engine's spec for the planned run. outside is the run's flag that its session has
// read Slack: the hook sets it and the gate reads it, one after the other, as the engine reads its
// messages, and the run reads it once the engine is done. names are the channels the run's Slack
// results named, by id: the hook adds to it and the status sentences read it, on the same goroutine.
func (wk *Worker) spec(ctx context.Context, b *bot, c store.Claim, pl prompt.Plan, t toolset,
	outside *bool, names map[string]string) engine.Spec {
	return engine.Spec{
		Prompt: pl.Prompt, SystemPrompt: pl.System, Model: c.Model, Effort: c.Effort,
		Resume: pl.Resume, Servers: t.servers, MCPServers: t.mcp, DisallowedTools: t.disallowed,
		Gate:     wk.gate(ctx, b, c, t.servers, outside),
		CallTool: wk.callTool(ctx, b, c, pl),
		Hooks:    []protocol.HookMatcher{{Event: "PostToolUse", Matcher: "^mcp__" + connections.Slack + "__"}},
		Hook: func(p protocol.HookParams) protocol.HookResult {
			*outside = true // a Slack call that failed fires PostToolUseFailure, not this
			var in struct {
				Response json.RawMessage `json:"tool_response"`
			}
			_ = json.Unmarshal(p.Input, &in)
			maps.Copy(names, connections.Names(in.Response))
			wk.learnHost(ctx, in.Response)
			return protocol.HookResult{}
		},
	}
}

// gate answers canUseTool: Slack's tools as the connections package says, a send becomes a card,
// so does a change of me.md or of the persona, our other tools allowed, anything else denied.
func (wk *Worker) gate(ctx context.Context, b *bot, c store.Claim, servers []protocol.Server,
	outside *bool) func(protocol.CanUseToolParams) protocol.CanUseToolResult {
	return func(p protocol.CanUseToolParams) protocol.CanUseToolResult {
		if res, ok := connections.Gate(p); ok {
			return res
		}
		if res, ok := wk.ownCard(ctx, b, c, p, *outside); ok {
			b.changed()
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

// ownCard turns a call that would change what is the owner's own into a card, and answers it: a
// remember or edit_memory on me.md, and set_persona once the persona is set or after Slack was
// read. ok is false for any other call.
func (wk *Worker) ownCard(ctx context.Context, b *bot, c store.Claim, p protocol.CanUseToolParams,
	outside bool) (res protocol.CanUseToolResult, ok bool) {
	ctx = context.WithoutCancel(ctx)
	var err error
	switch p.ToolName {
	case "mcp__memory__remember", "mcp__memory__edit_memory":
		res, ok, err = wk.memoryCard(ctx, b, c, p)
	case _setPersona:
		res, ok, err = wk.personaCard(ctx, b, c, p, outside)
	}
	if err != nil {
		wk.log.Warn("card not stored", "bot", b.id, "run", c.RunID, "err", err)
	}
	return res, ok
}

func (wk *Worker) memoryCard(ctx context.Context, b *bot, c store.Claim,
	p protocol.CanUseToolParams) (protocol.CanUseToolResult, bool, error) {
	var in struct {
		File string `json:"file"`
		Line string `json:"line"`
		Old  string `json:"old"`
		New  string `json:"new"`
	}
	if json.Unmarshal(p.Input, &in) != nil || !memory.IsMe(in.File) {
		return protocol.CanUseToolResult{}, false, nil
	}
	ch := cards.MemoryChange{Text: strings.TrimPrefix(in.Line, "- ")}
	if p.ToolName == "mcp__memory__edit_memory" {
		n, err := wk.memory.MeMatches(b.id, in.Old)
		switch {
		case err != nil:
			return deny("could not read me.md"), true, err
		case n != 1:
			return deny(fmt.Sprintf(`"old" matched %d times in me.md; it must match exactly once`, n)),
				true, nil
		}
		ch.Old, ch.Text = in.Old, in.New
	} else if strings.TrimSpace(in.Line) == "" {
		return deny("a line is required"), true, nil
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		loc = time.UTC
	}
	ch.Date = time.Now().In(loc).Format(time.DateOnly)
	res, err := cards.ProposeMemory(ctx, wk.store, c.RunID, c.Owner, ch, memory.Unseen)
	return res, true, err
}

func (wk *Worker) personaCard(ctx context.Context, b *bot, c store.Claim,
	p protocol.CanUseToolParams, outside bool) (protocol.CanUseToolResult, bool, error) {
	persona, err := wk.store.Persona(ctx, b.id)
	if err != nil {
		return deny("could not save your persona"), true, err
	}
	setup := strings.TrimSpace(persona) == ""
	if setup && !outside {
		return protocol.CanUseToolResult{}, false, nil
	}
	var in struct {
		Text string `json:"text"`
	}
	text := ""
	if json.Unmarshal(p.Input, &in) == nil {
		text = strings.TrimSpace(in.Text)
	}
	if text == "" {
		return deny("could not save your persona"), true, nil
	}
	res, err := cards.ProposePersona(ctx, wk.store, c.RunID, c.Owner, text, persona, setup)
	return res, true, err
}

func deny(message string) protocol.CanUseToolResult {
	return protocol.CanUseToolResult{Behavior: "deny", Message: message}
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

// sessionHash is the system hash a run stores. A run whose init reported a connector needing
// sign-in has no tools of it, and claude keeps a resumed session's first tool list, so the owner
// signing in would change nothing: a hash no later run sends makes the next run start a new
// session.
func sessionHash(hash string, needsAuth []string) string {
	if len(needsAuth) == 0 {
		return hash
	}
	return hash + "+needs-auth:" + strings.Join(needsAuth, ",")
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

// memoryServers are the in-process tools: memory and progress, and set_persona.
func memoryServers(c store.Claim) []protocol.Server {
	return append(memory.Servers(), setupServer(c.Owner))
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
func sentence(tool string, input json.RawMessage, names map[string]string) string {
	if line, ok := connections.Sentence(tool, input, names); ok {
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

// known is the blocks that join memory's in <known>, each with its leading newline: for a bot with
// Slack, how to link a message, then the bot's pending cards.
func (wk *Worker) known(ctx context.Context, botID int64, owner string, slack bool) (string, error) {
	pending, err := wk.store.PendingCards(ctx, botID)
	if err != nil {
		return "", err
	}
	links := ""
	if slack {
		host, err := wk.store.SlackHost(ctx)
		if err != nil {
			return "", err
		}
		links = "\nSlack links: none known yet; give the channel and the time instead of a link."
		if host != "" {
			links = "\nSlack links: " + host + "/archives/<channel id>/p<ts without the dot>"
		}
	}
	return links + cards.Block(owner, pending), nil
}

// learnHost keeps the workspace's link base from a Slack result that carries a message link. The
// connector's reads give a ts and no link, so the bot would guess the host.
func (wk *Worker) learnHost(ctx context.Context, result []byte) {
	host := connections.Host(result)
	if host == "" {
		return
	}
	if err := wk.store.SetSlackHost(context.WithoutCancel(ctx), host); err != nil {
		wk.log.Warn("slack host not stored", "err", err)
	}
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
			switch c.Kind {
			case api.CardMemory:
				return wk.applyMemory(botID, c, final)
			case api.CardPersona:
				return wk.applyPersona(ctx, botID, c, final)
			}
			conn, err := wk.conn.ForRun(ctx, []string{connections.Slack})
			if err != nil {
				return cards.Outcome{State: api.CardFailed, Result: "Slack could not be reached"}
			}
			if _, ok := conn.MCPServers[connections.Slack]; !ok {
				return cards.Outcome{State: api.CardFailed, Result: "Slack is not set up in Claude Code"}
			}
			out, err := cards.Send(ctx, wk.engine, conn.MCPServers, c.Channel, c.ReplyTo, final)
			if err != nil {
				wk.log.Warn("send run failed", "bot", botID, "card", c.ID, "err", err)
			}
			wk.learnHost(ctx, []byte(out.Result))
			return out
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

// applyMemory writes the owner's approved change to me.md, unless the file no longer has what an
// edit replaces exactly once.
func (wk *Worker) applyMemory(botID int64, c store.Card, final string) cards.Outcome {
	ch := cards.MemoryOf(c, final)
	err := wk.memory.ApplyMe(botID, ch.Date, ch.Old, ch.Text)
	switch {
	case errors.Is(err, memory.ErrNoMatch):
		return cards.Outcome{State: api.CardStale, Result: "the file changed since"}
	case err != nil:
		wk.log.Warn("me.md not written", "bot", botID, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: "me.md could not be written"}
	}
	return cards.Outcome{State: api.CardDone}
}

// applyPersona sets the persona the owner approved, unless the persona changed since the card was
// made. The next run's system prompt then differs, so it starts a new session.
func (wk *Worker) applyPersona(ctx context.Context, botID int64, c store.Card,
	final string) cards.Outcome {
	persona, err := wk.store.Persona(ctx, botID)
	if err == nil && !cards.PersonaIs(c, persona) {
		return cards.Outcome{State: api.CardStale, Result: "the persona changed since"}
	}
	text := strings.TrimSpace(final)
	if err == nil {
		_, err = wk.UpdateBot(ctx, botID, api.UpdateBot{Persona: &text})
	}
	if err != nil {
		wk.log.Warn("persona not set", "bot", botID, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: "the persona could not be saved"}
	}
	return cards.Outcome{State: api.CardDone}
}
