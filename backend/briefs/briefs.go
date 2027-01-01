// Package briefs is what a timer run tells the owner: the notify_owner tool, whose text is the only
// prose of the run that reaches them, the brief status lines Reef adds to a brief, and the words of a
// routine that couldn't run.
package briefs

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// Server is the in-process server of the owner tools, which only a timer run has, and Notify the
// tool as the gate sees it.
const (
	Server = "owner"
	Notify = "mcp__owner__notify_owner"
)

// _late is how long a routine may fire after its slot, or start after it fired, before its brief says so.
const _late = 5 * time.Minute

// Staged is what one timer run has told notify_owner so far. It reaches the owner when the run
// ends, so a run that fails or is retried never half-delivers. It is used on one goroutine, the
// one that runs the engine.
type Staged struct {
	texts []string
	// Items are each call's items, for the ledger, and Resolved the ids resolve_item closed.
	Items    []store.Item
	Resolved []string
	// open are the ids that were open when the run started: the only ones resolve_item closes.
	open []string
}

// NewStaged is a run's staged tool calls; open are its bot's open ledger items.
func NewStaged(open []store.Reported) *Staged {
	s := &Staged{}
	for _, r := range open {
		s.open = append(s.open, r.ID)
	}
	return s
}

// Servers is the tools of a timer run: `notify_owner`, its description word for word
// with {owner} filled, and `resolve_item`, which a follow-up has no use for: it gets no ledger. Its
// schema stays literal JSON so its key order reaches the model unchanged.
func Servers(owner string, followup bool) []protocol.Server {
	servers := []protocol.Server{{Name: Server, Tools: []protocol.Tool{{
		Name: "notify_owner",
		Description: "Tell " + owner + " something from a routine or follow-up run: the brief itself, " +
			"or what changed. The whole message goes here; nothing else from this run reaches them. " +
			"Before telling an item in <ledger> again, check it's still open: its source since the " +
			"item (its id says where), and done.md, where things that closed elsewhere are archived. " +
			"One still open is told as still waiting, with how long since it was asked; one done or " +
			"answered since is left out. A source you couldn't read (a timeout, an error) is " +
			"reported for you in a line after it, so leave it out; if that's all there is to say, " +
			"don't call this.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"},` +
			`"items":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string",` +
			`"pattern":"^(slack|gmail):\\S+$","description":"the item's ` + "`id`" + `: news on an item ` +
			`in <ledger> takes its <ledger> id, even when the news is a newer message; a new item takes ` +
			`the id of where it came from, e.g. slack:C_ENG:1795604700.000100 or gmail:t_lena."},"summary":` +
			`{"type":"string","description":"one line: who, what, by when"},"status":{"type":"string",` +
			`"enum":["open","resolved"]}},"required":["id","summary","status"]},"description":"each ` +
			`thing the text reports, so later runs know what was told and what is still open: open ` +
			`while it still needs the owner or someone is still waiting, resolved once it's done or ` +
			`answered. Empty if the text reports no such thing."}},"required":["text","items"],` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name: "resolve_item",
		Description: "Mark an open item in <ledger> resolved when you found it's done or answered, " +
			"so no brief reports it again. Needs no message to the owner.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string",` +
			`"pattern":"^(slack|gmail):\\S+$","description":"the item's ` + "`id`" + ` from the tool ` +
			`result or <ledger>, e.g. slack:C_ENG:1795604700.000100 or gmail:t_lena"}},` +
			`"required":["id"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}}
	if followup {
		servers[0].Tools = servers[0].Tools[:1]
	}
	return servers
}

// Call answers the model's call of an owner tool: notify_owner stages the text and the items,
// resolve_item stages the close of an open item.
func (s *Staged) Call(owner string, p protocol.CallToolParams) protocol.CallToolResult {
	if p.Tool == "resolve_item" {
		var in struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(p.Input, &in)
		i := slices.Index(s.open, in.ID)
		if i < 0 {
			i = slices.IndexFunc(s.open, func(id string) bool { return store.SameSlackItem(id, in.ID) })
		}
		if i < 0 {
			return answer("no open item "+in.ID+": use an id from <ledger>", true)
		}
		s.Resolved = append(s.Resolved, s.open[i])
		return answer(in.ID+" is marked resolved when this run ends.", false)
	}
	var in struct {
		Text  string       `json:"text"`
		Items []store.Item `json:"items"`
	}
	_ = json.Unmarshal(p.Input, &in)
	for _, it := range in.Items {
		if !_itemID.MatchString(it.ID) {
			return answer(`item id "`+it.ID+`" must match `+_itemID.String()+`: nothing was queued`, true)
		}
		if it.Status != "open" && it.Status != "resolved" {
			return answer(`item status "`+it.Status+`" must be open or resolved: nothing was queued`, true)
		}
	}
	s.texts = append(s.texts, strings.TrimSpace(in.Text))
	s.Items = append(s.Items, in.Items...)
	return answer("queued for "+owner+": it reaches them when this run ends.", false)
}

// _itemID is the pattern of an item's id in notify_owner's schema. The engine serves our tools
// without checking their input against it, so Call checks the id and the status.
var _itemID = regexp.MustCompile(`^(slack|gmail):\S+$`)

func answer(text string, isError bool) protocol.CallToolResult {
	return protocol.CallToolResult{
		Content: []protocol.TextContent{{Type: "text", Text: text}}, IsError: isError,
	}
}

// Text is what reaches the owner: each staged text, a blank line between them, word for word.
func (s *Staged) Text() string {
	said := slices.DeleteFunc(slices.Clone(s.texts), func(t string) bool { return t == "" })
	return strings.Join(said, "\n\n")
}

// Lines are the brief status lines Reef puts at the top of a brief, in zone: the late line, then the
// failed line, then the half-read line, then the skipped line, then one for each item the run closed.
// A routine has one late line at most, when it fired late or its run started late. A fire that was
// late could be Reef shut or the Mac asleep, which nothing records apart, so the line says both. A
// late fire whose run then started late adds that wait, unless Reef restarted: being closed is
// already said. A follow-up's brief has no late line, and its others say nothing of a next brief:
// it has none.
func Lines(b store.Brief, zone string) []string {
	lines := []string{}
	routine := b.Kind == api.TimerRoutine
	local := func(t time.Time) time.Time {
		if loc, err := time.LoadLocation(zone); err == nil {
			return t.In(loc)
		}
		return t
	}
	late := func(ran time.Time) string {
		ran, due := local(ran), local(b.Due)
		day := ""
		if ran.Format(time.DateOnly) != due.Format(time.DateOnly) {
			day = "on " + due.Format("Jan 2") + " "
		}
		return fmt.Sprintf("Late: ran at %d:%02d, due %sat %d:%02d",
			ran.Hour(), ran.Minute(), day, due.Hour(), due.Minute())
	}
	if b.Started.IsZero() {
		b.Started = b.Fired
	}
	switch {
	case routine && b.Fired.Sub(b.Due) > _late:
		why := "; Reef wasn't running or the Mac was asleep"
		if b.Started.Sub(b.Fired) > _late && !b.Restarted {
			why += ", then waited behind other runs, a Claude limit or outage, or no internet"
		}
		lines = append(lines, late(b.Started)+why)
	case routine && b.Started.Sub(b.Fired) > _late:
		why := ", behind other runs, a Claude limit or outage, or no internet"
		if b.Restarted {
			why = "; Reef was closed for part of that time"
		}
		lines = append(lines, late(b.Started)+why)
	}
	if len(b.Failed) > 0 {
		line := "Couldn't read " + names(b.Failed) + " this time, so this doesn't cover it"
		if routine {
			line += "; the next brief will"
		}
		lines = append(lines, line+".")
	}
	half := slices.DeleteFunc(slices.Clone(b.Half), func(s string) bool { return slices.Contains(b.Failed, s) })
	if len(half) > 0 {
		line := names(half) + " had more than I read, so this may not cover everything."
		if routine {
			line = names(half) + " had more than I read this time; the next brief picks up the rest."
		}
		lines = append(lines, line)
	}
	skipped := slices.DeleteFunc(slices.Clone(b.Skipped), func(s string) bool { return slices.Contains(b.Failed, s) })
	if len(skipped) > 0 {
		lines = append(lines, names(skipped)+" had messages from more than 7 days ago; I skipped those.")
	}
	for _, summary := range b.Closed {
		lines = append(lines, "Closed: "+summary)
	}
	return lines
}

// Error is the error box of a timer run that couldn't run, for the run's error.
func Error(reason string) string { return "Couldn't run: " + reason }

// Outage is the error box of a timer run that Claude's servers kept failing.
func Outage(kind string) string {
	if kind == api.TimerRoutine {
		return Error("Claude's servers kept failing; it runs again at its next time.")
	}
	return Error("Claude's servers kept failing.")
}

// names is the sources as the lines say them: "Slack", "Slack and Gmail".
func names(sources []string) string {
	titled := make([]string, len(sources))
	for i, s := range sources {
		titled[i] = strings.ToUpper(s[:1]) + s[1:]
	}
	return strings.Join(titled, " and ")
}
