package briefs

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"reefbot/protocol"
)

// Sources are what a routine of a bot with these connections reads: those Reef reads that the bot
// has on.
func Sources(connections []string) []string {
	var on []string
	for _, s := range []string{"slack", "gmail"} {
		if slices.Contains(connections, s) {
			on = append(on, s)
		}
	}
	return on
}

var (
	// _answer is a tool error that is an answer, not a failure: the thing asked for isn't there.
	// It is matched at the start, so a channel named timeout-alerts can't pass for one. Google's
	// APIs say "Requested entity was not found." (NOT_FOUND) for Gmail.
	_answer = regexp.MustCompile(`^(execution_failed: )?` +
		`(channel_not_found|not_in_channel|thread_not_found|Requested entity was not found)`)
	// _reading are the tools that read messages; slack_search_channels, list_labels and list_drafts
	// read none.
	_reading = regexp.MustCompile(`^(slack_(read_channel|read_thread|search_public)|` +
		`search_threads|get_thread|get_message)$`)
)

// Reads is what one timer run did with its sources, from its tool calls: which it read, which
// failed, and which results it left a next page of. It is used on one goroutine, the one that runs
// the engine.
type Reads struct {
	sources      []string
	read, failed map[string]bool
	// more is whether the latest result of each call, ignoring its cursor, offered a next page.
	more map[string]moreOf
}

type moreOf struct {
	source string
	more   bool
}

// NewReads is a run over these sources that has read nothing.
func NewReads(sources []string) *Reads {
	return &Reads{sources: sources, read: map[string]bool{}, failed: map[string]bool{}, more: map[string]moreOf{}}
}

// Hook takes a PostToolUse or PostToolUseFailure of a connector's tool.
func (r *Reads) Hook(p protocol.HookParams) {
	var in struct {
		Tool     string                     `json:"tool_name"`
		Input    map[string]json.RawMessage `json:"tool_input"`
		Response json.RawMessage            `json:"tool_response"`
		Error    string                     `json:"error"`
	}
	if json.Unmarshal(p.Input, &in) != nil {
		return
	}
	parts := strings.SplitN(in.Tool, "__", 3)
	if len(parts) != 3 || !slices.Contains(r.sources, parts[1]) {
		return
	}
	source, tool := parts[1], parts[2]
	if p.Event == "PostToolUseFailure" {
		switch {
		case !_answer.MatchString(in.Error):
			r.failed[source] = true
		case _reading.MatchString(tool):
			r.read[source] = true
		}
		return
	}
	if !_reading.MatchString(tool) {
		return
	}
	r.read[source] = true
	delete(in.Input, "cursor")
	delete(in.Input, "pageToken")
	key, _ := json.Marshal(in.Input)
	r.more[in.Tool+" "+string(key)] = moreOf{source, offersNextPage(in.Response)}
}

// Outcome is what the run did with each of its sources, in order: those failed (a server that
// didn't connect, down, or a call that failed), those half read, and those read fully, which a
// routine moves its bookmark for. A source that failed or is half read is never moved.
func (r *Reads) Outcome(down []string) (failed, half, read []string) {
	for _, s := range r.sources {
		switch {
		case r.failed[s] || (slices.Contains(down, s) && !r.read[s]):
			failed = append(failed, s)
		case r.read[s] && !r.halfRead(s):
			read = append(read, s)
		}
		if r.halfRead(s) {
			half = append(half, s)
		}
	}
	return failed, half, read
}

func (r *Reads) halfRead(source string) bool {
	for _, m := range r.more {
		if m.source == source && m.more {
			return true
		}
	}
	return false
}

// offersNextPage is whether a connector result says there is a next page: Slack's pagination_info
// names a cursor, Gmail's result has a nextPageToken.
func offersNextPage(response json.RawMessage) bool {
	var out struct {
		Info string `json:"pagination_info"`
		Next string `json:"nextPageToken"`
	}
	return json.Unmarshal([]byte(resultText(response)), &out) == nil &&
		(strings.Contains(out.Info, "cursor") || out.Next != "")
}

// resultText is the text of a tool result: the SDK gives it as a string, or as content blocks.
func resultText(response json.RawMessage) string {
	var s string
	if json.Unmarshal(response, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	var wrapped struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	var texts []string
	switch {
	case json.Unmarshal(response, &blocks) == nil:
		for _, b := range blocks {
			texts = append(texts, b.Text)
		}
	case json.Unmarshal(response, &wrapped) == nil:
		for _, b := range wrapped.Content {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "")
}
