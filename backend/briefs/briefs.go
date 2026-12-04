// Package briefs is what a timer run tells the owner: the notify_owner tool, whose text is the only
// thing of the run that reaches them, the status lines Reef adds to a brief, and the words of a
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

// _late is how long after its slot a routine may fire before its brief says so.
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

// Servers is the tools of a timer run: the mock-up's `notify_owner`, its description word for word
// with {owner} filled. Its schema stays literal JSON so its key order reaches the model unchanged.
func Servers(owner string) []protocol.Server {
	return []protocol.Server{{Name: Server, Tools: []protocol.Tool{{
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
			`"pattern":"^(slack|gmail):\\S+$","description":"the item's ` + "`id`" + ` from the tool ` +
			`result or <ledger>, e.g. slack:C_ENG:2026-11-25T11:05 or gmail:t_lena"},"summary":` +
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
			`result or <ledger>, e.g. slack:C_ENG:2026-11-25T11:05 or gmail:t_lena"}},` +
			`"required":["id"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}}
}

// Sentence is the status line for a call of an owner tool ("owner.notify_owner"), the mock-up's
// words; ok is false for any other tool.
func Sentence(tool string) (line string, ok bool) {
	switch tool {
	case Server + ".notify_owner":
		return "Writing to you…", true
	case Server + ".resolve_item":
		return "Closing an item…", true
	}
	return "", false
}

// Call answers the model's call of an owner tool: notify_owner stages the text and the items,
// resolve_item stages the close of an open item.
func (s *Staged) Call(owner string, p protocol.CallToolParams) protocol.CallToolResult {
	if p.Tool == "resolve_item" {
		var in struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(p.Input, &in)
		if !slices.Contains(s.open, in.ID) {
			return answer("no open item "+in.ID+": use an id from <ledger>", true)
		}
		s.Resolved = append(s.Resolved, in.ID)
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
	}
	s.texts = append(s.texts, strings.TrimSpace(in.Text))
	s.Items = append(s.Items, in.Items...)
	return answer("queued for "+owner+": it reaches them when this run ends.", false)
}

// _itemID is the pattern of an item's id in notify_owner's schema. The engine serves our tools
// without checking their input against it, so it is checked here.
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

// Lines are the status lines Reef puts at the top of a brief, in zone: the late line, then the
// failed line, then the half-read line. Only a routine's brief has any.
func Lines(b store.Brief, zone string) []string {
	lines := []string{}
	if b.Kind != api.TimerRoutine {
		return lines
	}
	if b.Fired.Sub(b.Due) > _late {
		due := b.Due
		if loc, err := time.LoadLocation(zone); err == nil {
			due = due.In(loc)
		}
		lines = append(lines, fmt.Sprintf("Late: due %d:%02d, your Mac was asleep.", due.Hour(), due.Minute()))
	}
	if len(b.Failed) > 0 {
		lines = append(lines,
			"Couldn't read "+names(b.Failed)+" this time, so this doesn't cover it; the next brief will.")
	}
	half := slices.DeleteFunc(slices.Clone(b.Half), func(s string) bool { return slices.Contains(b.Failed, s) })
	if len(half) > 0 {
		lines = append(lines,
			names(half)+" had more than I read this time; the next brief picks up the rest.")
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

// CantRun is why a routine can't start, "" when it can: Slack is off for its bot, or its connector
// isn't connected. slack is the connector's status as last probed.
func CantRun(slackOn bool, slack string) string {
	switch {
	case !slackOn:
		return "Slack is off for this bot. Turn it on in Profile."
	case slack == api.ConnectionNeedsAuth:
		return "Slack is signed out. Sign in again in Claude Code (/mcp)."
	case slack == api.ConnectionMissing:
		return "Slack isn't set up in Claude Code."
	case slack == api.ConnectionFailed:
		return "Slack couldn't be reached."
	}
	return ""
}

// names is the sources as the lines say them: "Slack", "Slack and Gmail".
func names(sources []string) string {
	titled := make([]string, len(sources))
	for i, s := range sources {
		titled[i] = strings.ToUpper(s[:1]) + s[1:]
	}
	return strings.Join(titled, " and ")
}
