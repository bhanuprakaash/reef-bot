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
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/briefs"
	"reefbot/cards"
	"reefbot/connections"
	"reefbot/engine"
	"reefbot/jobs"
	"reefbot/memory"
	"reefbot/prompt"
	"reefbot/protocol"
	"reefbot/skills"
	"reefbot/store"
	"reefbot/timers"
)

// toolset is the tools of one run.
type toolset struct {
	servers    []protocol.Server          // ours, served in the engine
	mcp        map[string]json.RawMessage // connectors claude connects to itself
	disallowed []string                   // tools hidden from the model
	builtin    []string                   // the built-in tools the model gets
	github     []string                   // the GitHub tools the model may use
	signedOut  []string                   // connections that are on but have no usable sign-in
	slackURL   string                     // the Slack workspace's address, "" when the run has none
	statuses   map[string]string          // each connection's status, as <known> tells it
	tokens     map[string]string          // the token each connection's server got
	slackUser  string                     // the owner's Slack user id, "" when not known
	staged     *briefs.Staged             // what the run has told notify_owner; nil in a chat run
	reads      *briefs.Reads              // what the run read of its sources; nil in a chat run
	lands      *jobs.Landings             // where the code jobs the run started leave their work
	// blocks are the <bookmarks> and <ledger> of a timer run's first message, with their newlines.
	blocks string
	// described is the tool list as bytes for the session hash: claude keeps a resumed session's
	// first tool list, so a run with other tools must not resume it.
	described []byte
}

// ruleError is a refusal written for the owner (a skill's rule, a name that is taken) as the owner's
// fault: it reads as its rule alone and is ErrInvalid.
type ruleError struct{ error }

// ownerError is a ruleError that says text, which the app shows the owner as it is.
func ownerError(text string) error { return ruleError{errors.New(text)} }

func (ruleError) Is(target error) bool { return target == ErrInvalid }

// tools returns the tools of the claimed run: memory and progress, set_persona, the skill tools, the
// timer tools, the connectors of the bot's connections, a send card tool for a bot with Slack, the
// job tools for a bot whose Coding isn't off or whose Web is on, the owner tools of its kind of run, and
// the built-in tools for its artifacts and ToolSearch, with WebSearch for a bot with Web on.
func (wk *Worker) tools(ctx context.Context, c store.Claim) (toolset, error) {
	t := toolset{servers: append(memoryServers(c), timers.Servers()...), lands: &jobs.Landings{}}
	if c.Timer != nil {
		followup := c.Timer.Kind == api.TimerFollowup
		t.servers = append(t.servers, briefs.Servers(c.Owner, followup)...)
		var (
			open  []store.Reported
			marks map[string]time.Time
			err   error
		)
		if !followup {
			if open, err = wk.store.OpenItems(ctx, c.Bot); err != nil {
				return toolset{}, err
			}
		}
		if c.Timer.Kind == api.TimerRoutine {
			if marks, err = wk.store.Bookmarks(ctx, c.Timer.Timer); err != nil {
				return toolset{}, err
			}
		}
		t.staged = briefs.NewStaged(open)
		t.reads = briefs.NewReads(briefs.Sources(c.Connections), marks, c.Started)
		t.blocks = timerBlocks(c, marks, open)
	} else {
		t.servers = append(t.servers, briefs.ChatServers(c.Owner)...)
	}
	wk.setWorked(wk.conn.Statuses()) // before ForRun, which may find a sign-in lost
	conn := wk.conn.ForRun(ctx, c.Connections)
	t.mcp, t.disallowed, t.statuses = conn.MCPServers, conn.Disallowed, wk.conn.Statuses()
	wk.setWorked(t.statuses)
	t.github, t.signedOut, t.tokens = conn.GitHub, conn.SignedOut, conn.Tokens
	t.slackURL, t.slackUser = conn.SlackURL, conn.SlackUser
	if _, ok := t.mcp[connections.Slack]; ok {
		t.servers = append(t.servers, cards.Servers()...)
	}
	if c.Coding != api.CodingOff || c.Web {
		t.servers = append(t.servers, jobs.Servers(jobs.Access{Coding: c.Coding, Web: c.Web})...)
	}
	t.builtin = append(artifacts.Tools(), _toolSearch)
	if c.Web {
		t.builtin = append(t.builtin, _webSearch)
	}
	var err error
	t.described, err = json.Marshal(struct {
		Servers     []protocol.Server `json:"servers"`
		Connections []string          `json:"connections"`
		GitHub      []string          `json:"github,omitempty"`
		Builtin     []string          `json:"builtin,omitempty"`
	}{t.servers, slices.Sorted(maps.Keys(t.mcp)), t.github, t.builtin})
	if err != nil {
		return toolset{}, fmt.Errorf("describe tools: %w", err)
	}
	return t, nil
}

// spec is the engine's spec for the planned run. outside is what its session has read through a
// connection, the web, an explore or research job or a job's file, or from earlier messages that did:
// the hook adds to it and the gate reads it,
// one after the other, as the engine reads its messages, and the run reads it once the engine is
// done. names are the channels the run's Slack results named, by id: the hook adds to it
// and the status sentences read it, on the same goroutine.
func (wk *Worker) spec(ctx context.Context, b *bot, c store.Claim, pl prompt.Plan, t toolset,
	outside *store.Reads, names map[string]string) engine.Spec {
	read := &routinesRead{names: map[string]bool{}} // one for the gate and the calls it lets through
	return engine.Spec{
		Prompt: pl.Prompt, SystemPrompt: pl.System, Model: c.Model, Effort: c.Effort,
		Resume: pl.Resume, Servers: t.servers, MCPServers: t.mcp, DisallowedTools: t.disallowed,
		Tools:    t.builtin,
		Gate:     wk.gate(ctx, b, c, t.servers, t.github, t.builtin, t.slackUser, outside, read),
		CallTool: wk.callTool(ctx, b, c, pl, t, outside, read),
		Hooks: []protocol.HookMatcher{
			{Event: "PostToolUse", Matcher: _outsideReads},
			{Event: "PostToolUseFailure", Matcher: _outsideReads},
			{Event: "PostToolUse", Matcher: _artifactCalls},
			{Event: "PreToolUse", Matcher: _artifactTools},
		},
		Settings: json.RawMessage(`{"autoMemoryEnabled":false}`),
		Hook: func(p protocol.HookParams) protocol.HookResult {
			if p.Event == "PreToolUse" {
				return wk.artifactGuard(b.id, p.Input)
			}
			var in struct {
				Tool  string `json:"tool_name"`
				Input struct {
					Path string `json:"file_path"`
					ID   string `json:"id"`
				} `json:"tool_input"`
				Response json.RawMessage `json:"tool_response"`
			}
			_ = json.Unmarshal(p.Input, &in)
			if slices.Contains(artifacts.Tools(), in.Tool) {
				if wk.artifactCall(ctx, b, c, in.Tool, in.Input.Path, outside) {
					return spotlight(store.ReadArtifact, p.ToolUseID, in.Response)
				}
				return protocol.HookResult{}
			}
			if t.reads != nil {
				t.reads.Hook(p)
			}
			if p.Event == "PostToolUseFailure" {
				return protocol.HookResult{} // a failed call read nothing: it sets no flag
			}
			var source string
			switch name, isConn := connections.Of(in.Tool); {
			case in.Tool == jobs.ReadTool:
				source = wk.jobRead(ctx, b.id, in.Input.ID)
			case in.Tool == _webSearch:
				source = store.ReadWeb
			case isConn:
				source = name
				if name == connections.Slack {
					maps.Copy(names, connections.Names(in.Response))
					wk.learnNames(ctx, in.Tool, p.Input, in.Response)
				}
			}
			if source == "" {
				return protocol.HookResult{}
			}
			*outside = outside.With(source)
			return spotlight(source, p.ToolUseID, in.Response)
		},
	}
}

var _closeTag = regexp.MustCompile(`(?i)<(/external_content)`)

// spotlight wraps each text of an outside read's response in <external_content>, so the model reads
// it as data: the response keeps its own shape, which is the only shape the SDK takes back for a
// built-in tool. source is the kind of read (store.ReadKinds). A "</external_content" inside the
// text, in any case, is escaped, so the text can't close the tag itself. A response of a shape it
// doesn't know is left as it is: a replacement in another shape would be dropped or break the result.
func spotlight(source, id string, response json.RawMessage) protocol.HookResult {
	wrapped := false
	wrap := func(text string) string {
		wrapped = true
		text = _closeTag.ReplaceAllString(text, "&lt;$1")
		return fmt.Sprintf("<external_content source=%q id=%q trust=\"untrusted\">\n%s\n</external_content>",
			source, id, text)
	}
	var v any
	if json.Unmarshal(response, &v) != nil {
		return protocol.HookResult{}
	}
	switch r := v.(type) {
	case []any: // an MCP tool's content blocks
		for _, b := range r {
			if m, ok := b.(map[string]any); ok && m["type"] == "text" {
				if text, ok := m["text"].(string); ok {
					m["text"] = wrap(text)
				}
			}
		}
	case map[string]any:
		if f, ok := r["file"].(map[string]any); ok { // Read
			if text, ok := f["content"].(string); ok {
				f["content"] = wrap(text)
			}
		}
		if rs, ok := r["results"].([]any); ok { // WebSearch
			for i, x := range rs {
				if s, ok := x.(string); ok {
					rs[i] = wrap(s)
				}
			}
		}
	}
	if !wrapped {
		return protocol.HookResult{}
	}
	out, _ := json.Marshal(v)
	return protocol.HookResult{HookSpecificOutput: &protocol.HookOutput{HookEventName: "PostToolUse",
		UpdatedToolOutput: out}}
}

// jobRead is the kind of outside read that reading the bot's job id is, "" for none. An explore or
// research job's report holds text from a repo's files or from pages, which others write, and a job
// the store can't read may be one; a code job's is not one, nor is a job the bot hasn't.
func (wk *Worker) jobRead(ctx context.Context, bot int64, id string) string {
	j, ok, err := wk.store.Job(ctx, bot, id)
	switch {
	case err == nil && (!ok || j.Kind == jobs.KindCode):
		return ""
	case j.Kind == jobs.KindExplore:
		return store.ReadExplore
	}
	return store.ReadResearch
}

// _webSearch is the built-in tool of a bot with Web on. WebFetch is never given: a fetch can leak
// through the address it opens.
const _webSearch = "WebSearch"

// _toolSearch loads the schema of a connector tool the run starts without.
const _toolSearch = "ToolSearch"

// _outsideReads matches the tools of every connection, WebSearch and the jobs tool that reads a job,
// in a hook: each is an outside read, the last when the job is an explore or research job.
var _outsideReads = "^(mcp__(" + strings.Join(connections.All, "|") + ")__|" +
	_webSearch + "$|" + jobs.ReadTool + "$)"

// _artifactCalls matches the artifact tools the hook acts on after a call; a Glob needs no hook.
const _artifactCalls = "^(Read|Write|Edit)$"

// _artifactTools matches the artifact tools the hook checks before a call.
const _artifactTools = "^(Read|Write|Edit|Glob)$"

// artifactGuard denies a call of an artifact tool that the gate would deny, and a Write or Edit that
// adds a password or key. Claude Code allows a Read or Glob in its working folder, which every bot
// shares, and any call in its project folder, where the transcripts and the auto-memory of every bot
// are, without asking the gate; a hook's deny beats that.
func (wk *Worker) artifactGuard(botID int64, input json.RawMessage) protocol.HookResult {
	var in struct {
		Tool  string          `json:"tool_name"`
		Input json.RawMessage `json:"tool_input"`
	}
	_ = json.Unmarshal(input, &in)
	why := wk.art.Check(botID, in.Tool, in.Input)
	if why == "" && (in.Tool == "Write" || in.Tool == "Edit") {
		why = secretWritten(in.Tool, in.Input)
	}
	if why == "" {
		return protocol.HookResult{}
	}
	return protocol.HookResult{HookSpecificOutput: &protocol.HookOutput{
		HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: why}}
}

// _plainText writes curly quotes as straight ones and every line end as one newline.
var _plainText = strings.NewReplacer("\r\n", "\n", "‘", "'", "’", "'", "“", `"`, "”", `"`)

// secretWritten is why a Write or Edit of an artifact is refused for a password or key it adds, ""
// when it adds none.
func secretWritten(tool string, input json.RawMessage) string {
	var in struct {
		Path    string `json:"file_path"`
		Content string `json:"content"`
		Old     string `json:"old_string"`
		New     string `json:"new_string"`
		All     bool   `json:"replace_all"`
	}
	_ = json.Unmarshal(input, &in)
	// A file that isn't there, or can't be read, compares as "".
	body, _ := os.ReadFile(filepath.Clean(in.Path))
	before, after := string(body), in.Content
	if tool == "Edit" {
		times := 1
		if in.All {
			times = -1
		}
		// Edit also matches text that differs only in its quotes or line ends.
		before, in.Old = _plainText.Replace(before), _plainText.Replace(in.Old)
		if after = strings.Replace(before, in.Old, in.New, times); !strings.Contains(before, in.Old) {
			after = in.New
		}
	}
	return memory.SecretAdded(before, after)
}

// artifactCall is what a finished Read, Write or Edit of the bot's artifacts leaves: a Write or Edit
// is committed and noticed, and a Read of a file a job made is an outside read, as its content may
// come from the web. The notice's tool is Write for a file it added, else Edit; not_committed when the
// commit failed, so the file is saved but not in History. It says whether the call was a Read of a
// file a job made, the one the hook wraps as outside content.
func (wk *Worker) artifactCall(ctx context.Context, b *bot, c store.Claim, tool, path string, outside *store.Reads) bool {
	if tool == "Read" {
		made := wk.art.MadeByJob(b.id, path)
		if made {
			*outside = outside.With(store.ReadArtifact)
		}
		return made
	}
	ch, err := wk.art.Commit(ctx, b.id, path)
	switch {
	case err != nil:
		wk.log.Warn("artifact not committed", "bot", b.id, "run", c.RunID, "err", err)
		wk.notice(ctx, b, c.RunID, "not_committed", "artifacts/"+filepath.Base(path))
	case ch.Name != "" && ch.Added:
		wk.notice(ctx, b, c.RunID, "Write", "artifacts/"+ch.Name)
	case ch.Name != "":
		wk.notice(ctx, b, c.RunID, "Edit", "artifacts/"+ch.Name)
	}
	return false
}

// gate answers canUseTool: Slack's and GitHub's tools as the connections package says (github is
// the GitHub tools the bot has), a call the policy holds for the owner becomes a card (ownCard), our
// other tools, also one whose change is saved at once, and the run's built-in tools (builtin)
// allowed, those for artifacts only inside the bot's folder, anything else denied.
func (wk *Worker) gate(ctx context.Context, b *bot, c store.Claim, servers []protocol.Server,
	github, builtin []string, slackUser string, outside *store.Reads,
	read *routinesRead) func(protocol.CanUseToolParams) protocol.CanUseToolResult {
	return func(p protocol.CanUseToolParams) protocol.CanUseToolResult {
		if res, ok := connections.Gate(p, github); ok {
			return res
		}
		if slices.Contains(builtin, p.ToolName) {
			if res, ok := wk.art.Gate(b.id, p); ok {
				return res
			}
			return protocol.CanUseToolResult{Behavior: "allow"}
		}
		if p.ToolName == timers.ListTimers {
			read.all = true
		}
		// A retried run's call whose card is already applied goes through, to be answered as it was.
		if res, card, ok := wk.ownCard(ctx, b, c, p, slackUser, *outside, read, false); ok &&
			(!card.Applied || card.State == api.CardPending) {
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

// ownCard turns a call that would change what is the owner's own, or speak as them, into a card, and
// answers it, as the run's policy says. A call it does not hold for the owner, or refuses, is no card:
// ok is false and the call itself answers it. A follow-up or a skill that adds a password or key is
// refused here, whether or not it would be a card. running says the call is one the gate let through:
// then a change the policy saves at once gets its card too, for saveOwn to apply. card is the card
// made or found.
func (wk *Worker) ownCard(ctx context.Context, b *bot, c store.Claim, p protocol.CanUseToolParams,
	slackUser string, outside store.Reads, read *routinesRead,
	running bool) (res protocol.CanUseToolResult, card store.Card, ok bool) {
	write := context.WithoutCancel(ctx)
	var a Action
	var persona, file string
	var brief jobs.Brief
	var job store.Job
	var up struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	var err error
	switch p.ToolName {
	case cards.SendTool:
		a = Action{Kind: api.CardSend}
	case "mcp__memory__remember", "mcp__memory__edit_memory":
		var in struct {
			File string `json:"file"`
		}
		_ = json.Unmarshal(p.Input, &in)
		var shared bool
		if file, shared = memory.SharedName(in.File); !shared {
			return res, card, false
		}
		a = Action{Kind: api.CardMemory}
		if file != "me.md" {
			a.Kind = _peopleChange
		}
	case _setPersona:
		if persona, err = wk.store.Persona(write, b.id); err != nil {
			wk.log.Warn("card not stored", "bot", b.id, "run", c.RunID, "err", err)
			return deny("could not save your persona"), card, true
		}
		a = Action{Kind: api.CardPersona, First: strings.TrimSpace(persona) == ""}
	case timers.SetRoutine:
		a = Action{Kind: api.CardRoutine}
	case timers.ScheduleFollowup:
		var in struct {
			Name   string `json:"name"`
			Prompt string `json:"prompt"`
		}
		_ = json.Unmarshal(p.Input, &in)
		if why := memory.SecretAdded("", in.Name+"\n"+in.Prompt); why != "" {
			return deny(why), card, true
		}
		a = Action{Kind: api.CardFollowup}
	case skills.SetSkill:
		sk := skills.Parse(p.Input)
		// A skill that can't be read compares as "", so what it holds counts as added.
		old, _ := wk.skills.Raw(b.id, sk.Name)
		if why := memory.SecretAdded(old, sk.Name+"\n"+sk.Description+"\n"+sk.Text); why != "" {
			return deny(why), card, true
		}
		a = Action{Kind: api.CardSkill}
	case jobs.StartTool:
		if brief, err = jobs.ParseBrief(p.Input); err != nil {
			return res, card, false
		}
		a = Action{Kind: api.CardJob, Job: brief.Kind}
	case jobs.FollowUpTool:
		if json.Unmarshal(p.Input, &up) != nil {
			return res, card, false
		}
		j, found, err := wk.store.Job(write, b.id, up.ID)
		if err != nil { // whether it needs a card isn't known, so it doesn't run
			wk.log.Warn("card not stored", "bot", b.id, "run", c.RunID, "err", err)
			return deny("could not read job " + up.ID), card, true
		}
		if !found {
			return res, card, false
		}
		job, a = j, Action{Kind: _jobFollowUp, Job: j.Kind}
	default:
		return res, card, false
	}
	v := claimPolicy(c).Check(a, time.Now(), Options{Outside: outside, Owner: len(ownerEvents(c)) > 0})
	// A call for people.md that was let through writes it itself.
	if !v.Card && (!running || !v.Undo) || running && a.Kind == _peopleChange {
		return res, card, false
	}
	switch p.ToolName {
	case cards.SendTool:
		res, err = cards.Propose(write, wk.store, c.RunID, c.Owner, slackUser, p, func(text string) cards.Draft {
			id, hash := wk.memory.DraftFor(b.id, text)
			return cards.Draft{ID: id, Hash: hash}
		})
		ok = true
	case "mcp__memory__remember", "mcp__memory__edit_memory":
		res, card, err = wk.memoryCard(write, b, c, p, file, outside, v.Undo)
		ok = true
	case _setPersona:
		res, card, ok, err = wk.personaCard(write, c, p, persona, outside, v.Undo)
	case timers.SetRoutine:
		res, card, ok, err = wk.routineCard(write, b, c, p, read, v.Undo)
	case timers.ScheduleFollowup:
		res, card, ok, err = wk.followupCard(write, b, c, p, outside, v.Undo)
	case skills.SetSkill:
		res, card, ok, err = wk.skillCard(write, b, c, p, outside, v.Undo)
	case jobs.StartTool:
		res, ok, err = wk.jobCard(ctx, c, p, brief, outside)
	case jobs.FollowUpTool:
		res, ok, err = wk.followUpCard(write, c, job, up.Text, outside)
	}
	// A card a cut-off run left to apply waits like any other once this call may not save at once.
	if v.Card && card.Applied && card.State == api.CardPending {
		err = errors.Join(err, wk.store.WaitCard(write, card.ID))
		card = store.Card{}
	}
	if err != nil {
		wk.log.Warn("card not stored", "bot", b.id, "run", c.RunID, "err", err)
	}
	return res, card, ok
}

// saveOwn runs a call of a tool whose change the gate lets through to be saved at once: the same
// checks and card makers run again, and the card is applied. A read that landed since the gate leaves
// the card waiting. ok is false for a call its own server answers. answered are the cards this try of
// the run has been answered with: a call that finds a done one again, as after the change was changed
// back, writes nothing, so it must not read as saved.
func (wk *Worker) saveOwn(ctx context.Context, b *bot, c store.Claim, p protocol.CallToolParams,
	outside store.Reads, read *routinesRead,
	answered map[int64]bool) (res protocol.CallToolResult, ok bool) {
	name := "mcp__" + p.Server + "__" + p.Tool
	switch name {
	case "mcp__memory__remember", "mcp__memory__edit_memory", _setPersona, timers.SetRoutine,
		timers.ScheduleFollowup, skills.SetSkill:
	default:
		return res, false
	}
	said, card, ok := wk.ownCard(ctx, b, c, protocol.CanUseToolParams{ToolName: name, Input: p.Input},
		"", outside, read, true)
	switch {
	case !ok && name == skills.SetSkill: // a skill saved as it already is makes no card
		return toolText("Saved.", false), true
	case !ok:
		return res, false
	}
	defer b.changed() // not before the card is applied, or it shows with buttons
	if !card.Applied {
		// A card still pending here was made to wait: a read landed since the gate.
		return toolText(said.Message, card.State != api.CardPending), true
	}
	if card.State == api.CardPending {
		_, err := wk.AnswerCard(b.id, card.ID, api.AnswerCard{Accept: true})
		if err == nil {
			card, err = wk.store.Card(context.WithoutCancel(ctx), b.id, card.ID)
		}
		if err != nil {
			wk.log.Warn("card not applied", "bot", b.id, "run", c.RunID, "card", card.ID, "err", err)
			return toolText("could not save it", true), true
		}
	} else if card.State == api.CardDone && !card.Undone && answered[card.ID] {
		return toolText("Not made again: you already made this same change earlier in this turn. Tell "+
			c.Owner+" how it stands now.", true), true
	}
	answered[card.ID] = true
	return wk.saved(context.WithoutCancel(ctx), c, card), true
}

// saved is what the model reads of a card that applies at once, once it has ended.
func (wk *Worker) saved(ctx context.Context, c store.Claim, card store.Card) protocol.CallToolResult {
	switch {
	case card.Undone:
		return toolText(c.Owner+" undid this change. Don't make it again.", true)
	case card.State != api.CardDone:
		return toolText(cards.DescribedOwn(c.Owner, card), true)
	case card.Kind == api.CardFollowup:
		_, after, err := wk.store.Kept(ctx, card.ID)
		var t store.Timer
		if err == nil {
			t, _, err = store.ImageTimer(after)
		}
		if err != nil {
			wk.log.Warn("follow-up not read back", "run", c.RunID, "card", card.ID, "err", err)
			return toolText("could not read the follow-up back; check list_timers", true)
		}
		return toolText(timers.Scheduled(t.ID, time.UnixMilli(cards.FollowupOf(card).At), c.Timezone), false)
	case card.Kind == api.CardMemory || card.Kind == api.CardSkill:
		return toolText("Saved.", false)
	}
	return toolText("Set.", false)
}

// applied is the card of the kind an earlier try of this run applied that match picks, else the zero
// Card.
func (wk *Worker) applied(ctx context.Context, run int64, kind string,
	match func(store.Card) bool) (store.Card, error) {
	made, err := wk.store.RunCards(ctx, run, kind)
	if err != nil {
		return store.Card{}, err
	}
	i := slices.IndexFunc(made, func(c store.Card) bool {
		return c.Applied && c.State == api.CardDone && match(c)
	})
	if i < 0 {
		return store.Card{}, nil
	}
	return made[i], nil
}

// memoryCard makes the card of a remember or edit_memory on file, a shared one. outside is what the
// session has read, and undo says the card applies at once.
func (wk *Worker) memoryCard(ctx context.Context, b *bot, c store.Claim, p protocol.CanUseToolParams,
	file string, outside store.Reads, undo bool) (protocol.CanUseToolResult, store.Card, error) {
	var none store.Card
	var in struct {
		Line string `json:"line"`
		Old  string `json:"old"`
		New  string `json:"new"`
	}
	// The error is ignored: a field of the wrong type must not send the call on to the tool, which
	// writes, and the other fields are still read.
	_ = json.Unmarshal(p.Input, &in)
	// One line, as the tool saves it.
	in.Line = strings.Join(strings.Fields(in.Line), " ")
	ch := cards.MemoryChange{File: file, Text: strings.TrimPrefix(in.Line, "- ")}
	if p.ToolName == "mcp__memory__edit_memory" {
		n, secret, err := wk.memory.SharedMatches(b.id, file, in.Old, in.New)
		ch.Old, ch.Text = in.Old, in.New
		switch {
		case err != nil:
			return deny("could not read " + file), none, err
		case n != 1:
			// A retried run's edit has already taken old out of the file.
			done, err := wk.applied(ctx, c.RunID, api.CardMemory, func(card store.Card) bool {
				return card.Key == cards.MemoryKey(ch)
			})
			return deny(fmt.Sprintf(`"old" matched %d times in %s; it must match exactly once`, n, file)), done, err
		case secret != "":
			return deny(secret), none, nil
		}
	} else if strings.TrimSpace(in.Line) == "" {
		return deny("a line is required"), none, nil
	} else if _, secret, err := wk.memory.SharedMatches(b.id, file, "", in.Line); err != nil {
		return deny("could not read " + file), none, err
	} else if secret != "" {
		return deny(secret), none, nil
	}
	// A me.md change's held result names no read: one from a tidy or a routine waits whatever it read.
	read := outside
	if file == "me.md" {
		read = nil
		said, err := wk.ownerSaid(ctx, c)
		if err != nil {
			return deny("could not propose the change to me.md"), none, err
		}
		if why := badPronoun(c.Owner, ch.Text, append(said, ch.Old)); why != "" {
			return deny(why), none, nil
		}
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		loc = time.UTC
	}
	ch.Date = time.Now().In(loc).Format(time.DateOnly)
	return cards.ProposeMemory(ctx, wk.store, c.RunID, c.Owner, ch, read, undo)
}

func (wk *Worker) personaCard(ctx context.Context, c store.Claim, p protocol.CanUseToolParams,
	persona string, outside store.Reads, undo bool) (protocol.CanUseToolResult, store.Card, bool, error) {
	var none store.Card
	var in struct {
		Text  string   `json:"text"`
		Needs []string `json:"needs"`
	}
	text := ""
	if json.Unmarshal(p.Input, &in) == nil {
		text = strings.TrimSpace(in.Text)
	}
	if text == "" {
		return deny("could not save your persona"), none, true, nil
	}
	if why := memory.SecretAdded(persona, text); why != "" {
		return deny(why), none, true, nil
	}
	var read store.Reads // set during setup, as what the session read
	if strings.TrimSpace(persona) == "" {
		read = outside
		if why := badBrief(text); why != "" {
			return deny(why), none, true, nil
		}
	}
	said, err := wk.ownerSaid(ctx, c)
	if err != nil {
		return deny("could not save your persona"), none, true, err
	}
	if why := badPronoun(c.Owner, text, append(said, persona)); why != "" {
		return deny(why), none, true, nil
	}
	if i := slices.IndexFunc(in.Needs, func(n string) bool { return !slices.Contains(prompt.Needs(), n) }); i >= 0 {
		return deny(fmt.Sprintf("Not proposed: needs has %q. It takes only %s; leave out any other source.",
			in.Needs[i], strings.Join(prompt.Needs(), ", "))), none, true, nil
	}
	res, card, err := cards.ProposePersona(ctx, wk.store, c.RunID, c.Owner, cards.PersonaChange{
		Old: persona, Text: text, Needs: in.Needs, Off: prompt.Off(in.Needs, prompt.Switches{Connections: c.Connections, Coding: c.Coding, Web: c.Web}),
	}, read, undo)
	return res, card, true, err
}

// routinesRead is the routines whose instructions a run was shown: all of them by list_timers, else
// those a refused set_routine named.
type routinesRead struct {
	all   bool
	names map[string]bool
}

// routineCard makes the card of a set_routine. One that replaces instructions the run was not shown is
// answered with them instead: <timers> leaves them out, so the bot would write over words it never saw.
func (wk *Worker) routineCard(ctx context.Context, b *bot, c store.Claim, p protocol.CanUseToolParams,
	read *routinesRead, undo bool) (protocol.CanUseToolResult, store.Card, bool, error) {
	var none store.Card
	done, err := wk.movedRoutine(ctx, c.RunID, p.Input)
	if err != nil || done.ID != 0 {
		return deny("could not read your routines"), done, true, err
	}
	prop, why, err := timers.Propose(ctx, wk.store, b.id, c.Timezone, p.Input, time.Now(),
		wk.unknownSkills(b.id))
	switch {
	case err != nil:
		return deny("could not read your routines"), none, true, err
	case why != "":
		return deny(why), none, true, nil
	}
	before := ""
	if old := prop.Change.Old; old != nil {
		before = old.Name + "\n" + old.Prompt
	}
	if why := memory.SecretAdded(before, prop.Change.Name+"\n"+prop.Change.RenameTo+"\n"+prop.Prompt); why != "" {
		return deny(why), none, true, nil
	}
	if old := prop.Change.Old; old != nil && !prop.Change.Remove && prop.Prompt != old.Prompt &&
		!read.all && !read.names[old.Name] {
		read.names[old.Name] = true
		return deny(fmt.Sprintf("Not proposed yet: this replaces the routine's instructions, which are now:\n%s\n"+
			"Call set_routine again with these word for word, except for what %s asked to change.", old.Prompt, c.Owner)), none, true, nil
	}
	res, card, err := cards.ProposeRoutine(ctx, wk.store, c.RunID, c.Owner, prop.Change, prop.Prompt, undo)
	return res, card, true, err
}

// movedRoutine is the card of a removal or rename an earlier try of the run applied, else the zero
// Card: the routine is no longer there under its old name, or its id now finds it already renamed.
func (wk *Worker) movedRoutine(ctx context.Context, run int64, input json.RawMessage) (store.Card, error) {
	var in struct {
		Name     string `json:"name"`
		Schedule string `json:"schedule"`
		Prompt   string `json:"prompt"`
		Paused   bool   `json:"paused"`
		RenameTo string `json:"rename_to"`
		Remove   bool   `json:"remove"`
	}
	_ = json.Unmarshal(input, &in)
	name, to := strings.TrimSpace(in.Name), strings.TrimSpace(in.RenameTo)
	if !in.Remove && to == "" {
		return store.Card{}, nil
	}
	var failed error
	card, err := wk.applied(ctx, run, api.CardRoutine, func(card store.Card) bool {
		ch := cards.RoutineOf(card)
		if ch.Remove != in.Remove || !in.Remove && (ch.RenameTo != to || ch.Paused != in.Paused ||
			ch.Schedule != strings.TrimSpace(in.Schedule) || card.Text != strings.TrimSpace(in.Prompt)) {
			return false
		}
		if strings.EqualFold(ch.Name, name) {
			return true
		}
		before, _, err := wk.store.Kept(ctx, card.ID)
		if err != nil {
			failed = err
			return false
		}
		was, ok, err := store.ImageTimer(before)
		failed = errors.Join(failed, err)
		return ok && timers.ID(was) == name
	})
	return card, errors.Join(failed, err)
}

func (wk *Worker) followupCard(ctx context.Context, b *bot, c store.Claim, p protocol.CanUseToolParams,
	read store.Reads, undo bool) (protocol.CanUseToolResult, store.Card, bool, error) {
	f, why := timers.ParseFollowup(p.Input, c.Timezone, time.Now(), wk.unknownSkills(b.id))
	if why != "" {
		return deny(why), store.Card{}, true, nil
	}
	res, card, err := cards.ProposeFollowup(ctx, wk.store, c.RunID, c.Owner,
		api.FollowupChange{Name: f.Name, At: f.At.UnixMilli(), Skills: append([]string{}, f.Skills...)},
		f.Prompt, read, undo)
	return res, card, true, err
}

func (wk *Worker) skillCard(ctx context.Context, b *bot, c store.Claim, p protocol.CanUseToolParams,
	read store.Reads, undo bool) (protocol.CanUseToolResult, store.Card, bool, error) {
	var none store.Card
	sk := skills.Parse(p.Input)
	if err := skills.Validate(sk); err != nil {
		return deny(err.Error()), none, true, nil
	}
	old, err := wk.skills.Raw(b.id, sk.Name)
	if err != nil {
		return deny("could not read skill " + sk.Name), none, true, err
	}
	if skills.Same(sk, old) {
		return protocol.CanUseToolResult{}, none, false, nil
	}
	res, card, err := cards.ProposeSkill(ctx, wk.store, c.RunID, c.Owner, api.SkillChange{
		Name: sk.Name, Description: strings.Join(strings.Fields(sk.Description), " "),
		Text: strings.TrimSpace(sk.Text), Old: old}, read, undo)
	return res, card, true, err
}

// jobCard makes the card of a code or research start, after the same checks the start makes, which
// run git and end with ctx; the card is stored even then.
func (wk *Worker) jobCard(ctx context.Context, c store.Claim,
	p protocol.CanUseToolParams, brief jobs.Brief, read store.Reads) (protocol.CanUseToolResult, bool, error) {
	owner := ownerEvents(c)
	repo, why, err := wk.jobs.Check(ctx, jobs.Access{Coding: c.Coding, Web: c.Web}, owner, brief)
	switch {
	case err != nil:
		return deny("could not read your repos"), true, err
	case why != "":
		return deny(why), true, nil
	}
	res, err := cards.ProposeJob(context.WithoutCancel(ctx), wk.store, c.RunID, c.Owner, brief.Goal, cards.JobStart{
		Brief: p.Input, Events: owner, Repo: repo.Name, Path: repo.Path}, read)
	return res, true, err
}

// followUpCard makes the card of a follow_up to job j. A run with no owner's message makes
// no card: the call itself answers it.
func (wk *Worker) followUpCard(ctx context.Context, c store.Claim, j store.Job, text string,
	read store.Reads) (protocol.CanUseToolResult, bool, error) {
	owner := ownerEvents(c)
	if len(owner) == 0 {
		return protocol.CanUseToolResult{}, false, nil
	}
	res, err := cards.ProposeJobFollowUp(ctx, wk.store, c.RunID, c.Owner, j, text, owner, read)
	return res, true, err
}

// ownerEvents are the ids of the owner's messages the run holds: what a job start is keyed by, and
// what lets one start.
func ownerEvents(c store.Claim) []int64 {
	var ids []int64
	for _, e := range c.Events {
		if e.Source == "chat" {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// unknownSkills is the check that names are the bot's skills, for the timer tools to refuse a
// timer that names one it hasn't.
func (wk *Worker) unknownSkills(botID int64) func(names []string) string {
	return func(names []string) string { return wk.skills.Unknown(botID, names) }
}

func deny(message string) protocol.CanUseToolResult {
	return protocol.CanUseToolResult{Behavior: "deny", Message: message}
}

// callTool passes a call of one of our tools to the package that owns it, but for a change that is
// saved at once (saveOwn). outside and read are the gate's.
func (wk *Worker) callTool(ctx context.Context, b *bot, c store.Claim, pl prompt.Plan, t toolset,
	outside *store.Reads, read *routinesRead) func(protocol.CallToolParams) protocol.CallToolResult {
	answered := map[int64]bool{}
	return func(p protocol.CallToolParams) protocol.CallToolResult {
		if res, ok := wk.saveOwn(ctx, b, c, p, *outside, read, answered); ok {
			return res
		}
		if p.Server == briefs.Server {
			if t.staged != nil {
				return t.staged.Call(c.Owner, p)
			}
			if len(ownerEvents(c)) == 0 {
				return protocol.CallToolResult{IsError: true, Content: []protocol.TextContent{{Type: "text",
					Text: "only " + c.Owner + "'s own message can close an item, and this run has none"}}}
			}
			res, listed, err := briefs.Close(context.WithoutCancel(ctx), wk.store, c, p.Input)
			if err != nil {
				wk.log.Warn("item not closed", "bot", b.id, "run", c.RunID, "err", err)
			}
			if listed {
				*outside = outside.With(store.ReadChat)
			}
			b.changed()
			return res
		}
		if p.Server == timers.Server {
			res, cancelled, err := timers.Call(context.WithoutCancel(ctx), wk.store, b.id, c, p)
			if err != nil {
				wk.log.Warn("timer tool failed", "bot", b.id, "run", c.RunID, "tool", p.Tool, "err", err)
			}
			if cancelled != "" {
				wk.notice(ctx, b, c.RunID, p.Tool, cancelled)
			}
			if p.Tool != "list_timers" {
				b.nudge()
			}
			return res
		}
		if p.Server == jobs.Server {
			return wk.jobs.Call(ctx, b.id, jobs.Access{Coding: c.Coding, Web: c.Web}, ownerEvents(c), p, t.lands)
		}
		if p.Server == skills.Server {
			return wk.skills.Call(b.id, c.Owner, p)
		}
		if p.Server == "setup" && p.Tool == "ask" {
			return wk.ask(ctx, b, c.RunID, p.Input)
		}
		if p.Server == "memory" && p.Tool == "search_chat" {
			res, reads, err := prompt.SearchChat(ctx, wk.store, c, p.Input, *outside)
			if err != nil {
				wk.log.Warn("chat not searched", "bot", b.id, "run", c.RunID, "err", err)
			}
			*outside = reads
			return res
		}
		res, saved := wk.memory.Call(b.id, c.Timezone, p, pl.Seen)
		if saved != "" {
			wk.notice(ctx, b, c.RunID, p.Tool, saved)
		}
		return res
	}
}

// said is what the run's events say to the model: the owner's messages with the card updates, or a
// timer's text with the skills it names and a notice for each that is gone or broken, which the
// chat shows too.
func (wk *Worker) said(ctx context.Context, b *bot, c store.Claim) (string, error) {
	if c.Timer == nil {
		events, err := wk.heldSkips(ctx, c)
		if err != nil {
			return "", err
		}
		loc, err := time.LoadLocation(c.Timezone)
		if err != nil {
			return "", fmt.Errorf("time zone %q: %w", c.Timezone, err)
		}
		return eventsText(events, c.Started, loc), nil
	}
	loaded, gone, err := wk.skills.Loaded(c.Bot, c.Owner, c.Timer.Skills)
	if err != nil {
		return "", err
	}
	if !c.Timer.Offline { // the try before the wait left the notice, and an outage has hundreds of tries
		for _, name := range gone {
			wk.notice(ctx, b, c.RunID, "skill_gone", timers.Gone(*c.Timer, name))
		}
	}
	return timers.Prompt(c.Owner, *c.Timer, loaded, gone), nil
}

// engineFor is the engine config for the run: connector tools are deferred behind ToolSearch. A
// timer run starts a session nothing resumes, so its prompt is cached for 5 minutes, not an hour.
func (wk *Worker) engineFor(c store.Claim) engine.Config {
	cfg := wk.engine
	cfg.Env = append(slices.Clone(cfg.Env), "ENABLE_TOOL_SEARCH=true")
	if c.Timer != nil {
		cfg.Env = append(cfg.Env,
			"CLAUDE_CODE_PROMPT_CACHE_TTL=5m", "CLAUDE_CODE_MESSAGES_PROMPT_CACHE_TTL=5m")
	}
	return cfg
}

// commit ends a run that got a reply. A chat run leaves its reply and its session. A timer run
// leaves only what notify_owner was told, with its brief status lines. When it told the owner
// nothing it leaves its failed-read or skipped line or the lines of the items it closed alone, or
// nothing at all.
func (wk *Worker) commit(ctx context.Context, c store.Claim, events string, res engine.Result,
	pl prompt.Plan, outside store.Reads, t toolset) error {
	meta := store.Meta{CostUSD: res.CostUSD - pl.Spent, Duration: res.Duration, Turns: res.Turns}
	var rejected []string // asked after a timer run too: a bot that only has routines finds a lost sign-in
	for _, name := range res.Down {
		if token, ok := t.tokens[name]; ok && wk.conn.Rejected(ctx, name, token) {
			rejected = append(rejected, name)
		}
	}
	if c.Timer == nil {
		answer, asked, err := wk.store.Answer(ctx, c.RunID)
		if err != nil {
			return err
		}
		if asked {
			res.Reply, res.LastTool = answer, ""
		}
		signIn := slices.Concat(res.NeedsAuth, t.signedOut, rejected)
		noSlack := wk.noSlack(c, res, t, signIn) // before the quiet ones leave signIn
		signIn = slices.DeleteFunc(signIn, func(name string) bool { return wk.quiet(c, t, name) })
		base := pl.Base
		if pl.Resume == "" {
			base = res.FirstTokens
		}
		err = wk.store.Commit(ctx, c.RunID, events, reply(res, signIn, noSlack, t.lands), meta,
			store.Session{ID: res.SessionID, Tokens: res.Tokens, Base: base, Mark: pl.Mark, Date: pl.Date,
				Timezone: c.Timezone, Seen: pl.Seen, System: sessionHash(pl.Hash, lost(res)),
				Outside: outside})
		if err != nil {
			return err
		}
		wk.setSaid(signIn)
		return nil
	}
	// A connection that is on but has no sign-in is never among the run's servers, so the run counts it down.
	down := res.Down
	if _, ok := t.mcp[connections.Slack]; !ok && slices.Contains(c.Connections, connections.Slack) {
		down = append(down, connections.Slack)
	}
	failed, half, read := t.reads.Outcome(down)
	skipped := t.reads.Skipped()
	told := &store.Said{Reply: t.staged.Text(), Failed: failed, Half: half, Skipped: skipped}
	if told.Reply == "" && len(failed) == 0 && len(skipped) == 0 {
		told.Quiet = true
	}
	wrote := store.Wrote{Items: t.staged.Items, Reads: outside}
	if c.Timer.Kind == api.TimerRoutine {
		wrote.Sources, wrote.Moved = briefs.Sources(c.Connections), read
	}
	return wk.store.CommitTimer(ctx, c.RunID, events, told, wrote, meta)
}

// timerBlocks are the blocks a timer run adds to <known> after the features': a routine's
// <bookmarks>, then the bot's <ledger> of open items.
func timerBlocks(c store.Claim, marks map[string]time.Time, open []store.Reported) string {
	blocks := ""
	if c.Timer.Kind == api.TimerRoutine {
		blocks = briefs.Bookmarks(briefs.Sources(c.Connections), marks, c.Started, c.Timezone)
	}
	return blocks + briefs.Ledger(open, c.Timezone)
}

// fail ends the run failed with reason. A timer run also leaves its error row in the same
// transaction, so the chat shows why it couldn't run, unless its timer was deleted or paused while
// it ran, or already said that there is no internet.
func (wk *Worker) fail(ctx context.Context, c store.Claim, reason string) error {
	if c.Timer == nil {
		return wk.store.Fail(ctx, c.RunID, reason)
	}
	text := briefs.Error(reason)
	if reason == _outageLine {
		text = briefs.Outage(c.Timer.Kind)
	}
	said := store.Said{Error: text}
	if reason == _offlineLine {
		var err error
		if said.Quiet, err = wk.store.Repeats(ctx, c.RunID, reason); err != nil {
			return err
		}
	}
	return wk.store.FailTimer(ctx, c.RunID, reason, said)
}

// stopped ends a run the owner stopped. A timer run leaves its error box when fail would.
func (wk *Worker) stopped(ctx context.Context, runID int64, timer bool) error {
	reason := errStopped.Error()
	if !timer {
		return wk.store.Fail(ctx, runID, reason)
	}
	return wk.store.FailTimer(ctx, runID, reason, store.Said{Error: briefs.Error(reason)})
}

// fire turns the bot's due timers into events and, when a timer moved on, tells watchers and wakes
// the bot's timer runs.
func (wk *Worker) fire(ctx context.Context, b *bot) error {
	f, err := wk.store.FireDue(ctx, b.id, time.Now(), timers.Rule)
	if err == nil && f.Moved {
		b.changed()
		select {
		case b.timerWake <- struct{}{}:
		default:
		}
	}
	return err
}

// ensureTidy gives the bot its nightly memory tidy, a system timer, unless it has one.
func (wk *Worker) ensureTidy(ctx context.Context, botID int64) error {
	return wk.store.EnsureTidy(ctx, botID, timers.TidySchedule, func(zone string) (time.Time, error) {
		return timers.TidyNext(zone, time.Now())
	})
}

// tidying is whether the claimed run is a bot's nightly memory tidy.
func tidying(c store.Claim) bool {
	return c.Timer != nil && c.Timer.Kind == store.TimerSystem
}

// tidy is the nightly memory tidy: the files that changed since the last one are claimed, the code
// pass and the roll of done.md run, new repeats in me.md become a card, deleted bots' folders older
// than 30 days go, and the model, with read_memory and edit_memory alone, tidies the claimed files in
// passes (memory.TidyPasses). Nothing reaches the chat but a me.md card: no notice and no outbox row. The fire is consumed whatever
// happens: a rate-limited tidy is put back until the limit ends, any other failure is not retried. The
// claim on the shared files is given back however the tidy ends.
func (wk *Worker) tidy(ctx context.Context, b *bot, c store.Claim, first func(json.RawMessage)) error {
	now := time.Now()
	files, left, release, err := wk.memory.TidyClaim(b.id)
	if err != nil {
		return err
	}
	defer release()
	if err := wk.memory.TidyCode(b.id, now, c.Timezone, left); err != nil {
		return err
	}
	if err := wk.proposeRepeats(ctx, b, c, now); err != nil {
		return err
	}
	if err := wk.memory.ClearDeleted(now); err != nil {
		wk.log.Warn("deleted folders not cleared", "err", err)
	}
	if err := wk.jobs.Tidy(ctx, b.id, now); err != nil {
		wk.log.Warn("job worktrees not removed", "bot", b.id, "err", err)
	}
	b.changed()
	passes := wk.memory.TidyPasses(b.id, files)
	for i, pass := range passes {
		if err := wk.tidyModel(ctx, b, c, pass, left, first); err != nil {
			// The passes before this one are done: only the files still to tidy stay unmarked.
			for _, rest := range passes[i:] {
				for _, name := range rest {
					delete(left, name)
				}
			}
			if saveErr := wk.memory.TidySave(b.id, left); saveErr != nil {
				wk.log.Warn("tidy marks not saved", "bot", b.id, "err", saveErr)
			}
			return err
		}
	}
	return wk.memory.TidySave(b.id, left)
}

// proposeRepeats makes the card that removes me.md's repeated entries, when it has any.
func (wk *Worker) proposeRepeats(ctx context.Context, b *bot, c store.Claim, now time.Time) error {
	if !wk.memory.HoldsMe(b.id) {
		return nil
	}
	asked, err := wk.askedRepeats(ctx)
	if err != nil {
		return err
	}
	old, text, ok, err := wk.memory.MeRepeats(b.id, asked)
	if err != nil || !ok {
		return err
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return err
	}
	ch := cards.MemoryChange{File: "me.md", Old: old, Text: text, Date: now.In(loc).Format(time.DateOnly)}
	_, _, err = cards.ProposeMemory(ctx, wk.store, c.RunID, c.Owner, ch, nil, false)
	return err
}

// askedRepeats is the repeated lines of me.md that a waiting card of any bot would take a copy of, or
// that the owner declined, each with how often it was there: no tidy asks about that repeat again.
func (wk *Worker) askedRepeats(ctx context.Context) (map[string]int, error) {
	put, err := wk.store.WaitingOrDiscarded(ctx, api.CardMemory)
	if err != nil {
		return nil, err
	}
	asked := map[string]int{}
	for _, card := range put {
		if ch := cards.MemoryOf(card, card.Text); ch.File == "me.md" {
			for l, n := range memory.Repeats(ch.Old, ch.Text) {
				asked[l] = max(asked[l], n)
			}
		}
	}
	return asked, nil
}

// tidyGate is gate for the tidy's model. Every bot's model is shown me.md, so an edit of it is refused
// when another bot's tidy has the file, and when it takes a copy of a repeat, which proposeRepeats asks
// about, once.
func (wk *Worker) tidyGate(botID int64,
	gate func(protocol.CanUseToolParams) protocol.CanUseToolResult) func(protocol.CanUseToolParams) protocol.CanUseToolResult {
	return func(p protocol.CanUseToolParams) protocol.CanUseToolResult {
		var in struct {
			File string `json:"file"`
			Old  string `json:"old"`
			New  string `json:"new"`
		}
		_ = json.Unmarshal(p.Input, &in)
		if file, _ := memory.SharedName(in.File); p.ToolName != "mcp__memory__edit_memory" || file != "me.md" {
			return gate(p)
		}
		if !wk.memory.HoldsMe(botID) {
			return deny("another bot has me.md to tidy tonight: leave it as it is")
		}
		repeat, err := wk.memory.DropsRepeat(botID, in.Old, in.New)
		if err != nil {
			wk.log.Warn("me.md change not checked", "bot", botID, "err", err)
			return deny("could not propose the change to me.md")
		}
		if repeat {
			return deny("the owner has their own card for a repeated line of me.md: leave it as it is")
		}
		return gate(p)
	}
}

// _tidyUSD is what one pass of the tidy's model may cost; the next pass has its own.
const _tidyUSD = 0.50

// tidyModel runs the model over the files to tidy, in a new session with read_memory and edit_memory only.
// Its writes to me.md become cards, as in any run; its other writes show nowhere. A pass that reaches
// its cost limit has written its edits already: that is logged and is not an error.
func (wk *Worker) tidyModel(ctx context.Context, b *bot, c store.Claim, files []string,
	left map[string]string, first func(json.RawMessage)) error {
	pending, err := wk.store.PendingCards(ctx, c.Bot)
	if err != nil {
		return err
	}
	// The tidy writes people.md with no card, so it isn't shown a change the owner hasn't approved.
	pending = slices.DeleteFunc(pending, func(c store.Card) bool {
		return c.Kind == api.CardMemory && cards.MemoryOf(c, "").File != "me.md"
	})
	pl, err := prompt.Tidy(wk.memory, b.id, c, cards.Block(c.Owner, pending, time.Now()),
		memory.TidyPrompt(c.Owner, files), time.Now())
	if err != nil {
		return err
	}
	servers := slices.DeleteFunc(memory.Servers(), func(s protocol.Server) bool { return s.Name != "memory" })
	servers[0].Tools = slices.DeleteFunc(servers[0].Tools, func(t protocol.Tool) bool {
		return t.Name != "read_memory" && t.Name != "edit_memory"
	})
	var outside store.Reads
	overBudget := false
	res, err := engine.Run(ctx, wk.engineFor(c), engine.Spec{
		Prompt: pl.Prompt, SystemPrompt: pl.System, Model: c.Model, Effort: c.Effort,
		Servers: servers,
		Gate: wk.tidyGate(b.id,
			wk.gate(ctx, b, c, servers, nil, nil, "", &outside, &routinesRead{names: map[string]bool{}})),
		MaxBudgetUSD: _tidyUSD,
		Message: func(raw json.RawMessage) {
			first(raw)
			var m struct {
				Type    string `json:"type"`
				Subtype string `json:"subtype"`
			}
			if json.Unmarshal(raw, &m) == nil && m.Type == "result" && m.Subtype == "error_max_budget_usd" {
				overBudget = true
			}
		},
		Settings: json.RawMessage(`{"autoMemoryEnabled":false}`),
		CallTool: func(p protocol.CallToolParams) protocol.CallToolResult {
			res, saved := wk.memory.TidyCall(b.id, c.Timezone, p, left)
			if saved != "" {
				b.changed()
			}
			return res
		},
	}, func(engine.Update) {})
	wk.addCost(ctx, b, c.RunID, res.CostUSD)
	if err == nil {
		wk.answered(ctx, c)
	}
	if err != nil && overBudget && ctx.Err() == nil {
		wk.log.Warn("tidy pass reached its cost limit", "bot", b.id, "files", files, "cost", res.CostUSD)
		return nil
	}
	return err
}

// CreateRoutine makes a routine in Work. ErrInvalid for a blank name or prompt, a schedule that is
// none of the three, or a name the bot's routine has; ErrNoBot for no such bot.
func (wk *Worker) CreateRoutine(ctx context.Context, botID int64, req api.NewRoutine) (store.Timer, error) {
	b, err := wk.bot(botID)
	if err != nil {
		return store.Timer{}, err
	}
	if why := wk.skills.Unknown(botID, req.Skills); why != "" {
		return store.Timer{}, ruleError{errors.New(why)}
	}
	t, err := timers.Create(ctx, wk.store, botID, req, time.Now())
	if err != nil {
		return store.Timer{}, routineError(err)
	}
	b.nudge()
	return t, nil
}

// UpdateRoutine changes the routine's set fields at once. ErrInvalid as for CreateRoutine; ErrNoBot
// or ErrNoTimer for no such bot or routine.
func (wk *Worker) UpdateRoutine(ctx context.Context, botID, id int64,
	req api.UpdateRoutine) (store.Timer, error) {
	b, err := wk.bot(botID)
	if err != nil {
		return store.Timer{}, err
	}
	if req.Skills != nil {
		if why := wk.skills.Unknown(botID, *req.Skills); why != "" {
			return store.Timer{}, ruleError{errors.New(why)}
		}
	}
	t, err := timers.Update(ctx, wk.store, botID, id, req, time.Now())
	if err != nil {
		return store.Timer{}, routineError(err)
	}
	b.nudge()
	return t, nil
}

// DeleteTimer deletes the routine, or cancels the follow-up. ErrNoBot or ErrNoTimer for no such bot
// or timer, ErrFollowupOver for a follow-up that already ran or was cancelled.
func (wk *Worker) DeleteTimer(ctx context.Context, botID, id int64) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	if err := wk.store.DeleteTimer(ctx, botID, id); err != nil {
		return err
	}
	b.nudge()
	return nil
}

// RunNow starts one run of the routine at once and leaves its next slot as it was. ErrNoBot or
// ErrNoTimer for no such bot or routine.
func (wk *Worker) RunNow(ctx context.Context, botID, id int64) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	if err := wk.store.RunNow(ctx, botID, id, time.Now()); err != nil {
		return err
	}
	b.nudge()
	return nil
}

// routineError is err as the owner's fault (ErrInvalid) when a routine's fields are what is wrong.
func routineError(err error) error {
	if errors.Is(err, store.ErrRoutineName) {
		return ownerError("This bot already has a routine of that name. Choose another name.")
	}
	if errors.Is(err, timers.ErrSchedule) || errors.Is(err, timers.ErrBlank) {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return err
}

// lost are the connections whose server was not connected when the run ended, needing a sign-in or
// not: claude reports a token the server rejected as not connected, since the server's config holds
// the Authorization header and it then doesn't ask for OAuth. The session lacks their tools either
// way.
func lost(res engine.Result) []string {
	names := slices.Clone(res.NeedsAuth)
	for _, name := range connections.All {
		if slices.Contains(res.Down, name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// quiet is whether a reply leaves out the line for a connection without a sign-in: the bot was told of it
// in <known>, so it says it when a request needs it. Only a working sign-in that was lost, not one the
// owner ended, gets the line, and once, but for a run that began before the loss was found: its bot was
// not told. A bot in setup is not told either, so it always gets it.
func (wk *Worker) quiet(c store.Claim, t toolset, name string) bool {
	if strings.TrimSpace(c.Persona) == "" || !prompt.NoSignIn(name, t.statuses[name]) {
		return false
	}
	wk.mu.Lock()
	defer wk.mu.Unlock()
	ended := t.statuses[name] != api.ConnectionNeedsAuth
	return ended || !wk.worked[name]
}

// setWorked records the connections that work, by their statuses around a run's look at them.
func (wk *Worker) setWorked(statuses map[string]string) {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	for name, status := range statuses {
		if status == api.ConnectionConnected {
			wk.worked[name] = true
		}
	}
}

// setSaid forgets that the connections worked whose line a committed reply had, so it is said once.
func (wk *Worker) setSaid(names []string) {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	for _, name := range names {
		delete(wk.worked, name)
	}
}

// noSlack is the line a chat run's reply gets when its bot has Slack on and the run got none of it
// though it is signed in: its server didn't connect, or its token couldn't be had. A sign-in that is
// lost, as in lost, has the sign-in line or <known> instead. A run without Slack also goes to
// reefd.log. "" when Slack is as it should be, or quiet.
func (wk *Worker) noSlack(c store.Claim, res engine.Result, t toolset, lost []string) string {
	_, has := t.mcp[connections.Slack]
	down := slices.Contains(res.Down, connections.Slack)
	if !down && (has || !slices.Contains(c.Connections, connections.Slack)) {
		return ""
	}
	wk.log.Warn("run has no Slack", "bot", c.Bot, "down", down)
	if slices.Contains(lost, connections.Slack) || wk.quiet(c, t, connections.Slack) {
		return ""
	}
	return connections.SlackDown
}

// _memorySaves are the memory tools whose call can be the last of a run: the model has written its
// answer beside the save and then has nothing to add.
var _memorySaves = []string{"memory.remember", "memory.edit_memory"}

// The model often writes its answer before a save and only a save note after, and the owner sees only
// the final text. _saveNote matches a reply that starts as such a note; _saveAck one that says nothing
// more ("I've noted it.", "I've added that to your notes.").
var (
	_saveNote = regexp.MustCompile(`^I(?:'ve| have|'ll)? (?:also |now |just )?(?:saved|noted|logged|added|recorded|tracked|tracking|written|put)\b[^\n]*$`)
	_saveAck  = regexp.MustCompile(`^I(?:'ve| have|'ll)? (?:also |now |just )?\w+ (?:it|that|this|them|both|those|these)(?: down)?` +
		`(?: (?:to|in|on|under) (?:your|my|the) (?:notes?|memory|loops|open loops|list))?[.!]?$`)
)

// _pageFile is the file of a page Reef draws, which the owner knows by its name alone.
var _pageFile = regexp.MustCompile(`(?i)(\w)\.view\.json\b`)

// reply is the run's reply, with the line a connection in signIn adds (its sign-in has expired), the
// Slack line and the line on where a job it started leaves its work, if any. A run that ended on a
// memory save replies with the text it wrote beside that save when its own reply is empty or only
// acknowledges the save, and with both when its reply is short, starts as such a note and says more.
func reply(res engine.Result, signIn []string, slack string, lands *jobs.Landings) string {
	out := res.Reply
	if slices.Contains(_memorySaves, res.LastTool) {
		own, text := strings.TrimSpace(out), strings.TrimSpace(res.LastText)
		switch note := len(own) <= 120 && _saveNote.MatchString(own); {
		case text == "":
		case own == "" || note && _saveAck.MatchString(own):
			out = text
		case note:
			out = text + "\n\n" + own
		}
	}
	out = _pageFile.ReplaceAllString(out, "$1")
	for _, line := range []string{connections.SignIn(signIn), slack, lands.Line(out)} {
		switch {
		case line == "":
		case out == "":
			out = line
		default:
			out += "\n\n" + line
		}
	}
	return out
}

// sessionHash is the system hash a run stores. A run that ended with a connector not connected
// (lost) has no tools of it, and claude keeps a resumed session's first tool list, so the owner
// signing in or the connector coming back would change nothing: a hash no later run sends makes the
// next run start a new session.
func sessionHash(hash string, lost []string) string {
	if len(lost) == 0 {
		return hash
	}
	return hash + "+needs-auth:" + strings.Join(lost, ",")
}

// Connections are the owner's connections as they stand.
func (wk *Worker) Connections() []api.Connection { return wk.conn.List() }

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

// memoryServers are the in-process tools: memory and progress, set_persona (and ask in setup), and the
// skills.
func memoryServers(c store.Claim) []protocol.Server {
	return append(append(memory.Servers(), setupServer(c.Owner, strings.TrimSpace(c.Persona) == "")), skills.Servers(c.Owner)...)
}

// _sentences are the status lines, by tool name without its server.
var _sentences = map[string]string{
	"read_memory":       "Checking your notes…",
	"remember":          "Updating your notes…",
	"edit_memory":       "Updating your notes…",
	"search_chat":       "Looking through earlier chats…",
	"read_progress":     "Opening a saved draft…",
	"save_progress":     "Saving a draft…",
	"drop_progress":     "Removing a draft…",
	"set_persona":       "Writing up your job…",
	"ask":               "Thinking of a question…",
	"read_skill":        "Opening one of your skills…",
	"set_skill":         "Saving a skill…",
	"schedule_followup": "Setting a follow-up…",
	"list_timers":       "Checking your routines and follow-ups…",
	"cancel_followup":   "Cancelling a follow-up…",
	"set_routine":       "Preparing a routine…",
}

// sentence is the status line for a tool call ("server.tool"), written by our code; a tool without
// one is "Working…".
func sentence(tool string, input json.RawMessage, names map[string]string) string {
	if tool == _webSearch {
		var in struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(input, &in)
		return `Searching the web for "` + in.Query + `"…`
	}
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

// known is the blocks that join memory's in <known>, each with its leading newline: the bot's
// artifacts folder, what it can't use now (in setup <capabilities> says so), for a run with the Slack
// workspace's address how to link a message, then the bot's pending cards, then its routines and
// follow-ups, then its skills, but for those a timer run's timer
// names, which its message holds in full, then for a bot whose Coding isn't off its jobs that still
// hold their folder. It also returns those blocks without the artifacts and the jobs: the text
// prompt.Build hashes to tell whether a resumed session gets <known> again. A job's own changes must
// not, because the bot learns of them from the tool result or the wake line.
func (wk *Worker) known(ctx context.Context, c store.Claim, slackURL string, statuses map[string]string) (string, string, error) {
	pending, err := wk.store.PendingCards(ctx, c.Bot)
	if err != nil {
		return "", "", err
	}
	ts, err := wk.store.Timers(ctx, c.Bot)
	if err != nil {
		return "", "", err
	}
	var loaded []string
	if c.Timer != nil {
		loaded = c.Timer.Skills
	}
	mine, err := wk.skills.Block(c.Bot, loaded)
	if err != nil {
		return "", "", err
	}
	unusable := ""
	if strings.TrimSpace(c.Persona) != "" {
		unusable = prompt.Unusable(c, statuses)
	}
	links := ""
	if slackURL != "" {
		links = "\nSlack links: " + slackURL + "/archives/<channel id>/p<ts without the dot>"
	}
	made, err := wk.art.Block(c.Owner, c.Bot, c.Coding != api.CodingOff, c.Web)
	if err != nil { // a folder that can't be made must not fail the run
		wk.log.Warn("artifacts block left out", "bot", c.Bot, "run", c.RunID, "err", err)
	}
	coding := ""
	if c.Coding != api.CodingOff {
		if coding, err = wk.jobs.Block(ctx, c.Bot); err != nil {
			return "", "", err
		}
	}
	seen := unusable + links + cards.Block(c.Owner, pending, time.Now()) + timers.Block(timers.Others(ts, c), c.Timezone) + mine
	return made + seen + coding, seen, nil
}

// learnNames keeps the names the result of a Slack call gives for ids, for a send card to show. hook is
// the hook's input.
func (wk *Worker) learnNames(ctx context.Context, tool string, hook, result json.RawMessage) {
	var in struct {
		Input json.RawMessage `json:"tool_input"`
	}
	_ = json.Unmarshal(hook, &in)
	err := wk.store.SetSlackNames(context.WithoutCancel(ctx), connections.SlackNames(tool, in.Input, result))
	if err != nil {
		wk.log.Warn("slack names not stored", "err", err)
	}
}

// AnswerCard is the owner's click on one of the bot's cards. It runs in reefd's context, so it has
// none of its own: a click that began must end, whether or not the page that made it stays. A Send
// runs in its bot's, so deleting the bot stops it and waits for it, and the card then ends as the
// Send did. A Send is refused first when its bot's Slack is off, then waits for an engine slot,
// outside its time limit. A follow-up whose time has passed is not set. ErrInvalid for an edit with no
// text, ErrNoCard for no such card.
func (wk *Worker) AnswerCard(botID, id int64, req api.AnswerCard) (api.Card, error) {
	wk.mu.Lock()
	b, ok := wk.bots[botID]
	switch {
	case !ok:
		wk.mu.Unlock()
		return api.Card{}, ErrNoBot
	case wk.ctx == nil:
		wk.mu.Unlock()
		return api.Card{}, fmt.Errorf("%w: reefd is not running bots", ErrInvalid)
	}
	b.sends.Add(1)
	ctx, botCtx := wk.ctx, b.ctx
	wk.mu.Unlock()
	defer b.sends.Done()
	c, err := cards.Answer(ctx, wk.store, botID, id, req, cards.Effects{
		Act: func(ctx context.Context, c store.Card, final string) cards.Outcome {
			switch c.Kind {
			case api.CardMemory:
				return wk.applyMemory(ctx, botID, c, final)
			case api.CardPersona:
				return wk.applyPersona(ctx, b, c, final)
			case api.CardRoutine, api.CardFollowup:
				return wk.applyTimer(ctx, b, c, final)
			case api.CardSkill:
				return wk.applySkill(ctx, botID, c, final)
			case api.CardJob:
				return wk.applyJob(ctx, botID, c)
			}
			if why, err := refusal(ctx, wk.store, botID, Action{Kind: api.CardSend}); err != nil || why != "" {
				if err != nil {
					wk.log.Warn("send not checked", "bot", botID, "card", c.ID, "err", err)
					why = "the send could not be checked"
				}
				return cards.Outcome{State: api.CardFailed, Result: why}
			}
			if why := wk.claude.Blocked(botCtx); why != "" {
				return cards.Outcome{State: api.CardFailed, Result: why}
			}
			conn := wk.conn.ForRun(botCtx, []string{connections.Slack})
			if slices.Contains(conn.SignedOut, connections.Slack) {
				return cards.Outcome{State: api.CardFailed, Result: "Slack isn't signed in: sign in under Settings › Connections"}
			}
			if _, ok := conn.MCPServers[connections.Slack]; !ok {
				return cards.Outcome{State: api.CardFailed, Result: "Slack could not be reached"}
			}
			slot, err := wk.pool.acquire(botCtx, false, nil)
			if err != nil {
				return cards.Outcome{State: api.CardFailed, Result: "the send run failed: " + err.Error()}
			}
			runCtx, stop := context.WithCancelCause(botCtx)
			defer stop(nil)
			first, release := limited(stop, min(wk.limit, _chatLimit))
			defer release()
			out, err := cards.Send(runCtx, wk.engine, conn.MCPServers, c.Channel, c.ReplyTo, final, first)
			slot()
			if err != nil {
				wk.log.Warn("send run failed", "bot", botID, "card", c.ID, "err", err)
			}
			if out.USD > 0 {
				if err := wk.store.AddSendRun(context.WithoutCancel(ctx), botID, out.USD); err != nil {
					wk.log.Warn("send run's cost not stored", "bot", botID, "err", err)
				}
			}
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

// UndoCard puts back what the bot's applied card changed. When it can't, nothing is written and the
// answer says why, with the text before, the bot's and the one now. A card already undone comes back
// as it is. ErrInvalid for a card with nothing to undo, ErrNoCard for no such card.
func (wk *Worker) UndoCard(ctx context.Context, botID, id int64) (api.Undone, error) {
	ctx = context.WithoutCancel(ctx)
	b, err := wk.bot(botID)
	if err != nil {
		return api.Undone{}, err
	}
	// Read before the Undo: it holds the store's one write.
	card, err := wk.store.Card(ctx, botID, id)
	if err != nil {
		return api.Undone{}, err
	}
	owner, err := wk.store.OwnerName(ctx)
	if err != nil {
		return api.Undone{}, err
	}
	zone, err := wk.store.Timezone(ctx, botID)
	if err != nil {
		return api.Undone{}, err
	}
	ts, err := wk.store.Timers(ctx, botID)
	if err != nil {
		return api.Undone{}, err
	}
	card, why, err := wk.store.UndoCard(ctx, botID, id, store.PutBack{
		File: func(before, after string) (string, error) { return wk.putBack(card, ts, before, after) },
		Next: func(schedule string) (time.Time, error) { return timers.NextRun(schedule, zone, time.Now()) },
	}, cards.Undone(owner))
	switch {
	case errors.Is(err, store.ErrNoUndo):
		return api.Undone{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	case err != nil:
		return api.Undone{}, err
	}
	out := api.Undone{Card: apiCard(card), Why: why}
	if why != "" {
		out.Before, out.After, out.Now, err = wk.threeTexts(ctx, card, zone)
		return out, err
	}
	switch card.Kind {
	case api.CardPersona:
		wk.listChanged()
		b.nudge()
	case api.CardRoutine, api.CardFollowup:
		b.nudge()
	default:
		b.changed()
	}
	return out, nil
}

// putBack undoes a me.md or skill card's file, or says why it can't and writes nothing. ts are the
// bot's timers: a new skill one of them names stays.
func (wk *Worker) putBack(c store.Card, ts []store.Timer, before, after string) (why string, err error) {
	if c.Kind == api.CardMemory {
		err = wk.memory.UndoShared(cards.MemoryOf(c, "").File, before, after)
	} else {
		name := cards.SkillOf(c).Name
		if used := usedBy(name, ts); before == "" && len(used) > 0 {
			return "used by " + strings.Join(used, ", "), nil
		}
		err = wk.skills.Undo(c.Bot, name, before, after, memory.Unedit)
	}
	if errors.Is(err, memory.ErrNoMatch) || errors.Is(err, skills.ErrChanged) {
		return "it was changed since", nil
	}
	return "", err
}

// threeTexts are what the owner is shown of a card that can't be undone: what it changed, as it was
// and as the bot made it, and what there is now.
func (wk *Worker) threeTexts(ctx context.Context, c store.Card,
	zone string) (before, after, now string, err error) {
	before, after, err = wk.store.Kept(ctx, c.ID)
	if err != nil {
		return "", "", "", err
	}
	switch c.Kind {
	case api.CardMemory:
		now, _, err = wk.memory.SharedText(cards.MemoryOf(c, "").File)
		before, after = memory.Hunk(before, after)
	case api.CardSkill:
		now, err = wk.skills.Raw(c.Bot, cards.SkillOf(c).Name)
		before, after = memory.Hunk(before, after)
	case api.CardPersona:
		now, err = wk.store.Persona(ctx, c.Bot)
	default:
		return wk.timerTexts(ctx, c.Bot, before, after, zone)
	}
	return before, after, now, err
}

// timerTexts is threeTexts for a routine or a follow-up, from the images an Undo kept. What there is
// now is the timer the card left, or for a removed routine the one that has its name.
func (wk *Worker) timerTexts(ctx context.Context, bot int64,
	beforeImage, afterImage, zone string) (before, after, now string, err error) {
	was, _, errWas := store.ImageTimer(beforeImage)
	left, added, errLeft := store.ImageTimer(afterImage)
	if err := errors.Join(errWas, errLeft); err != nil {
		return "", "", "", err
	}
	var cur store.Timer
	if added {
		cur, err = wk.store.Timer(ctx, bot, left.ID)
	} else {
		cur, err = wk.store.Routine(ctx, bot, was.Name)
	}
	if errors.Is(err, store.ErrNoTimer) {
		cur, err = store.Timer{}, nil
	}
	return timerText(was, zone), timerText(left, zone), timerText(cur, zone), err
}

// timerText is a routine's or follow-up's settings in plain lines, "" for none.
func timerText(t store.Timer, zone string) string {
	if t.Name == "" {
		return ""
	}
	when := "schedule: " + t.Schedule
	if t.Kind == api.TimerFollowup {
		when = "time: none"
		if loc, err := time.LoadLocation(zone); err == nil && !t.Next.IsZero() {
			when = "time: " + prompt.Stamp(t.Next, loc)
		}
	}
	paused, names := "no", "none"
	if t.Paused {
		paused = "yes"
	}
	if len(t.Skills) > 0 {
		names = strings.Join(t.Skills, ", ")
	}
	return fmt.Sprintf("name: %s\n%s\npaused: %s\nskills: %s\ninstruction: %s", t.Name, when, paused, names,
		t.Prompt)
}

// applyMemory writes the card's change to a shared file, unless the file no longer has what an edit
// replaces exactly once.
func (wk *Worker) applyMemory(ctx context.Context, botID int64, c store.Card, final string) cards.Outcome {
	ch := cards.MemoryOf(c, final)
	before, after, err := wk.memory.ApplyShared(botID, ch.File, ch.Date, ch.Old, ch.Text)
	switch {
	case errors.Is(err, memory.ErrNoMatch):
		return cards.Outcome{State: api.CardStale, Result: "the file changed since"}
	case err != nil:
		wk.log.Warn(ch.File+" not written", "bot", botID, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: ch.File + " could not be written"}
	}
	return wk.fileDone(ctx, c, before, after)
}

// fileDone ends the card of a file that is written, keeping what an Undo needs. When that can't be
// stored the card is unsure, as after a crash at this point: it is never done with nothing to undo.
func (wk *Worker) fileDone(ctx context.Context, c store.Card, before, after string) cards.Outcome {
	out, err := cards.SetFile(context.WithoutCancel(ctx), wk.store, c, before, after)
	if err != nil {
		wk.log.Warn("card not ended", "bot", c.Bot, "card", c.ID, "err", err)
		return cards.Outcome{State: api.CardUnsure, Result: "it was written, but that could not be recorded"}
	}
	return out
}

// applyTimer writes the routine or follow-up the owner approved, ending the card in the same
// transaction. A follow-up whose time has passed is not set.
func (wk *Worker) applyTimer(ctx context.Context, b *bot, c store.Card, final string) cards.Outcome {
	var out cards.Outcome
	var err error
	var named []string
	if c.Kind == api.CardRoutine {
		if ch := cards.RoutineOf(c); !ch.Remove {
			named = ch.Skills
		}
	} else {
		named = cards.FollowupOf(c).Skills
	}
	if wk.skills.Unknown(b.id, named) != "" {
		return cards.Outcome{State: api.CardStale, Result: "the skill changed since"}
	}
	if c.Kind == api.CardRoutine {
		var zone string
		var set store.RoutineSet
		if zone, err = wk.store.Timezone(ctx, c.Bot); err == nil {
			set, err = timers.Write(*cards.RoutineOf(c), final, zone, time.Now())
		}
		if err == nil {
			out, err = cards.SetRoutine(ctx, wk.store, c, set)
		}
	} else {
		at := time.UnixMilli(cards.FollowupOf(c).At)
		if why, err := refusal(ctx, wk.store, c.Bot, Action{Kind: api.CardFollowup, At: at}); err != nil || why != "" {
			if err != nil {
				wk.log.Warn("follow-up not checked", "bot", b.id, "card", c.ID, "err", err)
				why = "the follow-up could not be checked"
			}
			return cards.Outcome{State: api.CardFailed, Result: why}
		}
		out, err = cards.SetFollowup(ctx, wk.store, c)
	}
	if err != nil {
		wk.log.Warn("timer not set", "bot", b.id, "card", c.ID, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: "the " + c.Kind + " could not be saved"}
	}
	b.nudge()
	return out
}

// applySkill saves the card's skill, unless its file changed since the card was made.
func (wk *Worker) applySkill(ctx context.Context, botID int64, c store.Card, final string) cards.Outcome {
	ch := cards.SkillOf(c)
	after, err := wk.skills.Apply(botID, skills.Skill{Name: ch.Name, Description: ch.Description, Text: final},
		ch.Old)
	var rule skills.RefusalError
	switch {
	case errors.Is(err, skills.ErrChanged):
		return cards.Outcome{State: api.CardStale, Result: "the skill changed since"}
	case errors.As(err, &rule):
		return cards.Outcome{State: api.CardFailed, Result: string(rule)}
	case err != nil:
		wk.log.Warn("skill not saved", "bot", botID, "skill", ch.Name, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: "the skill could not be saved"}
	}
	return wk.fileDone(ctx, c, ch.Old, after)
}

// applyJob starts the job the owner approved with Start. The same click twice makes one job.
func (wk *Worker) applyJob(ctx context.Context, botID int64, c store.Card) cards.Outcome {
	if why := wk.claude.Blocked(ctx); why != "" {
		return cards.Outcome{State: api.CardFailed, Result: why}
	}
	in := cards.JobOf(c)
	if in.Job != "" {
		return wk.applyFollowUp(ctx, botID, c, in)
	}
	result, ok := wk.jobs.Click(ctx, botID, in.Events, in.Brief, in.Path)
	if !ok {
		return cards.Outcome{State: api.CardFailed, Result: result}
	}
	return cards.Outcome{State: api.CardDone, Result: result}
}

// applyFollowUp sends the follow-up the owner approved to its job, with the bot's Coding and Web as
// they are now.
func (wk *Worker) applyFollowUp(ctx context.Context, botID int64, c store.Card, in cards.JobStart) cards.Outcome {
	bots, err := wk.store.Bots(ctx)
	i := slices.IndexFunc(bots, func(b store.Bot) bool { return b.ID == botID })
	if err != nil || i < 0 {
		wk.log.Warn("follow-up not sent", "bot", botID, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: "the follow-up could not be sent"}
	}
	// A job takes a follow-up once for the same ids, as a retried run asks again. A card is clicked once,
	// so its own id, negative to be no event's, keeps it apart from another follow-up to that message.
	res := wk.jobs.FollowUp(ctx, botID, jobs.Access{Coding: bots[i].Coding, Web: bots[i].Web},
		append(in.Events, -c.ID), in.Job, c.Text)
	var said string
	if len(res.Content) > 0 {
		said = res.Content[0].Text
	}
	if res.IsError {
		return cards.Outcome{State: api.CardFailed, Result: said}
	}
	return cards.Outcome{State: api.CardDone, Result: said}
}

// applyPersona sets the persona the owner approved, unless the persona changed since the card was
// made. The next run's system prompt then differs, so it starts a new session. A bot's first persona
// starts that run at once.
func (wk *Worker) applyPersona(ctx context.Context, b *bot, c store.Card, final string) cards.Outcome {
	owner, err := wk.store.OwnerName(ctx)
	var bots []store.Bot
	if err == nil {
		bots, err = wk.store.Bots(ctx)
	}
	var off []string
	if i := slices.IndexFunc(bots, func(have store.Bot) bool { return have.ID == b.id }); i >= 0 {
		off = prompt.Off(cards.PersonaNeeds(c),
			prompt.Switches{Connections: bots[i].Connections, Coding: bots[i].Coding, Web: bots[i].Web})
	}
	var out cards.Outcome
	if err == nil {
		out, err = cards.SetPersona(ctx, wk.store, c, strings.TrimSpace(final), begins(owner, off))
	}
	if err != nil {
		wk.log.Warn("persona not set", "bot", b.id, "card", c.ID, "err", err)
		return cards.Outcome{State: api.CardFailed, Result: "the persona could not be saved"}
	}
	wk.listChanged()
	b.nudge()
	return out
}

// skillError is err in the rule's own words and as ErrInvalid when a skill broke a rule.
func skillError(err error) error {
	var rule skills.RefusalError
	if errors.As(err, &rule) {
		return ruleError{rule}
	}
	return err
}

// CreateSkill saves a skill the owner made in the Memory tab, at once, with no card. ErrInvalid,
// in the rule's own words, when it breaks one or the bot has a skill of that name.
func (wk *Worker) CreateSkill(ctx context.Context, botID int64, req api.SkillRequest) (api.Skill, error) {
	b, err := wk.bot(botID)
	if err != nil {
		return api.Skill{}, err
	}
	if err := wk.skills.Create(botID, skills.Skill(req)); err != nil {
		return api.Skill{}, skillError(err)
	}
	b.changed()
	return wk.skill(ctx, botID, req.Name)
}

// UpdateSkill saves the owner's change to the bot's skill; a new name renames it, and the timers
// that name it follow. ErrInvalid as for CreateSkill; ErrNoBot or ErrNoSkill for no such bot or skill.
func (wk *Worker) UpdateSkill(ctx context.Context, botID int64, name string,
	req api.SkillRequest) (api.Skill, error) {
	b, err := wk.bot(botID)
	if err != nil {
		return api.Skill{}, err
	}
	replace := func() error { return wk.skills.Replace(botID, name, skills.Skill(req)) }
	if req.Name != name {
		err = wk.retimed(ctx, botID, name, req.Name, replace)
	} else {
		err = replace()
	}
	if err != nil {
		return api.Skill{}, skillError(err)
	}
	b.changed()
	return wk.skill(ctx, botID, req.Name)
}

// DeleteSkill removes the bot's skill, or a folder that is no skill, and its name from the timers
// that name it. ErrNoBot or ErrNoSkill for no such bot or skill.
func (wk *Worker) DeleteSkill(ctx context.Context, botID int64, name string) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	remove := func() error { return wk.skills.Remove(botID, name) }
	if err := wk.retimed(ctx, botID, name, "", remove); err != nil {
		return err
	}
	b.changed()
	return nil
}

// retimed renames skill from in the timers that name it, or removes it from them when to is "", and
// then does the folder step. When that fails the timers go back as they were.
func (wk *Worker) retimed(ctx context.Context, botID int64, from, to string, folder func() error) error {
	was, err := wk.store.ReplaceSkill(ctx, botID, from, to)
	if err != nil {
		return err
	}
	if err := folder(); err != nil {
		return errors.Join(err, wk.store.RestoreSkills(ctx, was))
	}
	return nil
}

// MemoryFile is the text of one of the bot's own memory files the Memory tab lists. ErrInvalid for
// any other name.
func (wk *Worker) MemoryFile(botID int64, name string) (api.MemoryText, error) {
	if _, err := wk.bot(botID); err != nil {
		return api.MemoryText{}, err
	}
	text, err := wk.memory.Text(botID, name)
	if errors.Is(err, memory.ErrNoFile) {
		return api.MemoryText{}, fmt.Errorf("%w: %q is not one of this bot's memory files", ErrInvalid, name)
	}
	return api.MemoryText{Name: name, Text: text}, err
}

// Artifacts is _artifactsPage of the bot's artifacts from offset, the one changed last first, with
// how many it has; both count only those whose name has search, in any case. ErrNoBot for no such bot.
func (wk *Worker) Artifacts(botID int64, offset int, search string) (api.ArtifactPage, error) {
	if _, err := wk.bot(botID); err != nil {
		return api.ArtifactPage{}, err
	}
	all, err := wk.art.List(botID)
	if err != nil {
		return api.ArtifactPage{}, err
	}
	search = strings.ToLower(search)
	all = slices.DeleteFunc(all, func(a api.Artifact) bool {
		return !strings.Contains(strings.ToLower(a.Name), search)
	})
	from := min(offset, len(all))
	page := append([]api.Artifact{}, all[from:min(len(all), from+_artifactsPage)]...)
	for i := range page {
		page[i].Peek = wk.art.Peek(botID, page[i].Name)
	}
	return api.ArtifactPage{Artifacts: page, Total: len(all)}, nil
}

// _artifactsPage is how many artifacts a page of the list holds, and the snapshot carries.
const _artifactsPage = 50

// DeleteArtifact removes the bot's artifact name and tells its watchers. ErrNoBot or ErrNoArtifact for
// no such bot or artifact.
func (wk *Worker) DeleteArtifact(botID int64, name string) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	if err := wk.art.Delete(botID, name); err != nil {
		return err
	}
	b.changed()
	return nil
}

// Artifact is one of the bot's artifacts with its path and changes. ErrNoBot or ErrNoArtifact for no
// such bot or artifact.
func (wk *Worker) Artifact(botID int64, name string) (api.ArtifactDetail, error) {
	if _, err := wk.bot(botID); err != nil {
		return api.ArtifactDetail{}, err
	}
	return wk.art.Detail(botID, name)
}

// ArtifactContent is the artifact's bytes as they are, or as the change version made them. ErrNoBot
// or ErrNoArtifact as for Artifact, also for a version that is not one of its changes.
func (wk *Worker) ArtifactContent(botID int64, name, version string) ([]byte, error) {
	if _, err := wk.bot(botID); err != nil {
		return nil, err
	}
	return wk.art.Content(botID, name, version)
}

// skill is the bot's skill as the web app sees it.
func (wk *Worker) skill(ctx context.Context, botID int64, name string) (api.Skill, error) {
	sk, err := wk.skills.Get(botID, name)
	if err != nil {
		return api.Skill{}, err
	}
	ts, err := wk.store.Timers(ctx, botID)
	return apiSkill(sk, ts), err
}

// library is what the profile page's Skills and Memory tabs show: the bot's skills, each with the
// timers that name it, the folders that are no skill, and its own memory files. ts are the bot's
// timers.
func (wk *Worker) library(botID int64, ts []store.Timer) ([]api.Skill, []api.BrokenSkill, []api.MemoryFile, error) {
	all, broken, err := wk.skills.ListAll(botID)
	if err != nil {
		return nil, nil, nil, err
	}
	files, err := wk.memory.Files(botID)
	if err != nil {
		return nil, nil, nil, err
	}
	outSkills := make([]api.Skill, 0, len(all))
	for _, sk := range all {
		outSkills = append(outSkills, apiSkill(sk, ts))
	}
	outBroken := make([]api.BrokenSkill, 0, len(broken))
	for _, b := range broken {
		outBroken = append(outBroken, api.BrokenSkill{Name: b.Name, Reason: b.Reason, UsedBy: usedBy(b.Name, ts)})
	}
	outFiles := make([]api.MemoryFile, 0, len(files))
	for _, f := range files {
		outFiles = append(outFiles, api.MemoryFile(f))
	}
	return outSkills, outBroken, outFiles, nil
}

// apiSkill is sk as the web app sees it, with the timers among ts that name it.
func apiSkill(sk skills.Skill, ts []store.Timer) api.Skill {
	return api.Skill{Name: sk.Name, Description: sk.Description, Text: sk.Text, UsedBy: usedBy(sk.Name, ts)}
}

// usedBy is the names of the timers among ts that name the skill.
func usedBy(skill string, ts []store.Timer) []string {
	out := []string{}
	for _, t := range ts {
		if slices.Contains(t.Skills, skill) {
			out = append(out, t.Name)
		}
	}
	return out
}

// CodingSettings are the models the coding agent runs on and the default cost limits of its sessions.
func (wk *Worker) CodingSettings(ctx context.Context) (api.CodingSettings, error) {
	return wk.store.CodingSettings(ctx)
}

// SetCodingSettings sets the models the coding agent runs on and the cost limits above zero.
// ErrInvalid for a model not in the list, or the same model for both: a verifier on the job's own
// model would check nothing.
func (wk *Worker) SetCodingSettings(ctx context.Context, req api.CodingSettings) (api.CodingSettings, error) {
	switch {
	case !slices.Contains(_models, req.JobModel), !slices.Contains(_models, req.VerifierModel):
		return api.CodingSettings{}, fmt.Errorf("%w: models must be among %v", ErrInvalid, _models)
	case req.JobModel == req.VerifierModel:
		return api.CodingSettings{}, fmt.Errorf("%w: the verifier must run on a different model than the job",
			ErrInvalid)
	}
	if err := wk.store.SetCodingSettings(ctx, req); err != nil {
		return api.CodingSettings{}, err
	}
	return wk.store.CodingSettings(ctx)
}

// Job is one of the bot's jobs, as its dialog shows it. ErrNoJob when it has none by this id.
func (wk *Worker) Job(ctx context.Context, botID int64, id string) (api.JobDetail, error) {
	return wk.jobs.Detail(ctx, botID, id)
}

// Jobs is a page of the bot's jobs, newest first, older than the job before; the newest when before
// is "". ErrNoBot when there is no such bot.
func (wk *Worker) Jobs(ctx context.Context, botID int64, before string) (api.JobPage, error) {
	if _, err := wk.bot(botID); err != nil {
		return api.JobPage{}, err
	}
	return wk.jobs.Page(ctx, botID, before)
}

// StopJob stops the bot's job if it is queued or running, and does nothing for one that has ended.
// ErrNoJob when it has none by this id.
func (wk *Worker) StopJob(ctx context.Context, botID int64, id string) error {
	_, _, err := wk.jobs.Stop(ctx, botID, id, "the owner stopped it")
	return err
}

// NotSavedFolder is the folder of what a run of the bot's job left that is no artifact. ErrNoJob when
// it has no job by this id, or the run has no such folder.
func (wk *Worker) NotSavedFolder(ctx context.Context, botID int64, id string, run int) (string, error) {
	return wk.jobs.NotSavedFolder(ctx, botID, id, run)
}

// Repos are the repos a job may work in.
func (wk *Worker) Repos(ctx context.Context) ([]api.Repo, error) {
	repos, err := wk.store.Repos(ctx)
	out := make([]api.Repo, len(repos))
	for i, r := range repos {
		out[i] = api.Repo(r)
	}
	return out, err
}

// DeleteRepo forgets a repo; its jobs keep their paths. ErrNoRepo for no such repo.
func (wk *Worker) DeleteRepo(ctx context.Context, id int64) error {
	return wk.store.DeleteRepo(ctx, id)
}
