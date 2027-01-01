package briefs

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"reefbot/protocol"
	"reefbot/store"
)

// Sources are what a routine of a bot with these connections reads: those Reef reads that the bot
// has on.
func Sources(connections []string) []string {
	var on []string
	for _, s := range []string{"slack"} {
		if slices.Contains(connections, s) {
			on = append(on, s)
		}
	}
	return on
}

var (
	// _answer is a tool error that is an answer, not a failure: the thing asked for isn't there.
	// It is matched at the start, so a channel named timeout-alerts can't pass for one.
	_answer = regexp.MustCompile(`^(execution_failed: )?(channel_not_found|not_in_channel|thread_not_found)`)
	// _reading are the tools that read messages; slack_search_channels reads none.
	_reading = regexp.MustCompile(`^slack_(read_channel|read_thread|search_public(_and_private)?)$`)
	// _channel is the channel a read_channel result names in its header line, "Channel: #eng (C0ENG)",
	// as connections.Names reads it: a feature can't import that package. A channel mentioned in a
	// message's text can't add one: it is not at the start of a line.
	_channel = regexp.MustCompile(`(?m)^Channel: #[\p{L}\p{N}_-]+ \((?:ID: )?([A-Z][A-Z0-9_]*)\)`)
)

// Reads is what one timer run did with its sources, from its tool calls: which it read, which
// failed, and which results it left a next page of. It is used on one goroutine, the one that runs
// the engine.
type Reads struct {
	sources      []string
	marks        map[string]time.Time
	started      time.Time
	read, failed map[string]bool
	// more is whether the latest result of each call, ignoring its cursor, offered a next page.
	more map[string]moreOf
	// pages is the latest page of each channel read, by channel and oldest, ignoring cursor and limit.
	pages map[string]page
}

type moreOf struct {
	source string
	more   bool
}

// page is the latest page of one run of reads of a channel, which pages newest first: back is
// whether the run's oldest reaches back to the time the channel reads from, and more whether the
// page offered a next one.
type page struct {
	source, channel string
	back, more      bool
}

// NewReads is a run that started at started, over these sources, with the routine's bookmarks, and
// has read nothing.
func NewReads(sources []string, marks map[string]time.Time, started time.Time) *Reads {
	return &Reads{sources: sources, marks: marks, started: started, read: map[string]bool{},
		failed: map[string]bool{}, more: map[string]moreOf{}, pages: map[string]page{}}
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
	if _reading.MatchString(tool) {
		r.read[source] = true
	}
	more := offersNextPage(in.Response)
	if tool == "slack_read_channel" {
		r.readChannel(source, in.Input, in.Response, more)
	}
	delete(in.Input, "cursor")
	key, _ := json.Marshal(in.Input)
	r.more[in.Tool+" "+string(key)] = moreOf{source, more}
}

// readChannel notes a page of a channel read. The channel is the one the result names: the input
// may give its name.
func (r *Reads) readChannel(source string, input map[string]json.RawMessage, response json.RawMessage,
	more bool) {
	var channel, oldest string
	_ = json.Unmarshal(input["channel_id"], &channel)
	var result struct {
		Messages string `json:"messages"`
	}
	_ = json.Unmarshal([]byte(resultText(response)), &result)
	var named []string
	for _, m := range _channel.FindAllStringSubmatch(result.Messages, -1) {
		if !slices.Contains(named, m[1]) {
			named = append(named, m[1])
		}
	}
	if len(named) == 1 {
		channel = named[0]
	}
	back := input["oldest"] == nil
	if !back && json.Unmarshal(input["oldest"], &oldest) == nil {
		sec, _, _ := strings.Cut(oldest, ".")
		n, err := strconv.ParseInt(sec, 10, 64)
		back = err == nil && n <= Since(r.marks, r.started, source, channel).Unix()
	}
	r.pages[channel+" "+oldest] = page{source, channel, back, more}
}

// Outcome is what the run did with each of its sources, in order: those failed (a server that
// didn't connect, down, or a call that failed), those half read, and the bookmarks to move, by
// source. A source read fully moves its own. A channel read back to its oldest and paged to the end
// moves its own, "slack:C_ENG", even when its source is half read. A source that failed, or is half
// read, never moves its own, and a failed source moves no channel.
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
		if !slices.Contains(failed, s) {
			read = append(read, r.readBack(s)...)
		}
	}
	return failed, half, read
}

// readBack are the bookmarks of the source's channels the run read back to their oldest, sorted.
func (r *Reads) readBack(source string) []string {
	var done []string
	for _, p := range r.pages {
		if key := source + ":" + p.channel; p.source == source && p.back && !p.more && !slices.Contains(done, key) {
			done = append(done, key)
		}
	}
	slices.Sort(done)
	return done
}

// Skipped are the sources the run read whose bookmark is older than a run reads back, so that the
// older part goes unread. Not one it didn't read: no read ever moves the bookmark of a routine about
// something else, and each of its runs would say so.
func (r *Reads) Skipped() []string {
	var skipped []string
	for _, s := range r.sources {
		if mark, ok := r.marks[s]; ok && r.read[s] && mark.Before(r.started.Add(-store.LookBack)) {
			skipped = append(skipped, s)
		}
	}
	return skipped
}

func (r *Reads) halfRead(source string) bool {
	for _, m := range r.more {
		if m.source == source && m.more {
			return true
		}
	}
	return false
}

// offersNextPage is whether a connector result says there is a next page: its pagination_info
// names a cursor.
func offersNextPage(response json.RawMessage) bool {
	var out struct {
		Info string `json:"pagination_info"`
	}
	return json.Unmarshal([]byte(resultText(response)), &out) == nil && strings.Contains(out.Info, "cursor")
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
