package briefs

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/protocol"
)

var (
	_started = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	_day     = 24 * time.Hour
)

// read is one slack_read_channel call: the channel id the result names, then its input and the
// result's pagination_info.
type read struct {
	id, channel, oldest, cursor, body string
	limit                             int
	more                              bool
}

func (r read) hook(t *testing.T) protocol.HookParams {
	t.Helper()
	info := "There are no more messages available.\n"
	if r.more {
		info = "There are more messages available. To view the next page, use cursor: `100`\n"
	}
	result, _ := json.Marshal(map[string]string{
		"messages": "Channel: #name (" + r.id + ")\n\n" + r.body, "pagination_info": info})
	input := map[string]any{"channel_id": r.channel}
	if r.oldest != "" {
		input["oldest"] = r.oldest
	}
	if r.limit != 0 {
		input["limit"] = r.limit
	}
	if r.cursor != "" {
		input["cursor"] = r.cursor
	}
	hook, err := json.Marshal(map[string]any{
		"tool_name": "mcp__slack__slack_read_channel", "tool_input": input, "tool_response": string(result)})
	if err != nil {
		t.Fatal(err)
	}
	return protocol.HookParams{Event: "PostToolUse", Input: hook}
}

func TestReads_channels(t *testing.T) {
	t.Parallel()
	mark := _started.Add(-3 * _day)
	ts := func(sec int64) string { return strconv.FormatInt(sec, 10) + ".000000" }
	for _, c := range []struct {
		name  string
		reads []read
		moved []string
	}{
		{"a channel read back to its oldest and paged to the end moves", []read{
			{id: "C_ENG", channel: "C_ENG", oldest: ts(mark.Unix())}}, []string{"slack:C_ENG"}},
		{"the channel is the one the result names, not the name the call gave", []read{
			{id: "C_ENG", channel: "eng", oldest: ts(mark.Unix())}}, []string{"slack:C_ENG"}},
		{"no oldest reads back to the start", []read{{id: "C_ENG", channel: "C_ENG"}}, []string{"slack:C_ENG"}},
		{"an oldest before the time to read from is read back", []read{
			{id: "C_ENG", channel: "C_ENG", oldest: ts(1)}}, []string{"slack:C_ENG"}},
		{"an oldest after the time to read from is not", []read{
			{id: "C_ENG", channel: "C_ENG", oldest: ts(mark.Unix() + 1)}}, nil},
		{"a page with a next page is half read", []read{
			{id: "C_ENG", channel: "C_ENG", oldest: ts(mark.Unix()), more: true}}, nil},
		{"the last page of a chain decides, whatever its cursor and limit", []read{
			{id: "C_ENG", channel: "C_ENG", oldest: ts(mark.Unix()), limit: 100, more: true},
			{id: "C_ENG", channel: "C_ENG", oldest: ts(mark.Unix()), limit: 50, cursor: "100"}}, []string{"slack:C_ENG"}},
		{"a message naming another channel doesn't change the channel read", []read{
			{id: "C_ENG", channel: "eng", body: "=== Message from Sam at 2026-11-24 ===\nmoved to #x (C_OTHER)\n"}},
			[]string{"slack:C_ENG"}},
		{"each channel keeps its own", []read{
			{id: "C_OPS", channel: "C_OPS"}, {id: "C_ENG", channel: "C_ENG", more: true}}, []string{"slack:C_OPS"}},
	} {
		t.Run("briefs.30 "+c.name, func(t *testing.T) {
			t.Parallel()
			r := NewReads([]string{"slack"}, map[string]time.Time{"slack": mark}, _started)
			for _, rd := range c.reads {
				r.Hook(rd.hook(t))
			}
			_, _, moved := r.Outcome(nil)
			if moved = slices.DeleteFunc(moved, func(s string) bool { return s == "slack" }); !slices.Equal(moved, c.moved) {
				t.Errorf("moved %q, want %q", moved, c.moved)
			}
		})
	}

	t.Run("briefs.30 a failed source moves no channel", func(t *testing.T) {
		t.Parallel()
		r := NewReads([]string{"slack"}, map[string]time.Time{"slack": mark}, _started)
		r.Hook(read{id: "C_ENG", channel: "C_ENG"}.hook(t))
		bad, _ := json.Marshal(map[string]any{"tool_name": "mcp__slack__slack_read_channel",
			"tool_input": map[string]any{"channel_id": "eng", "oldest": "x"}, "error": "invalid oldest"})
		r.Hook(protocol.HookParams{Event: "PostToolUseFailure", Input: bad})
		if failed, _, moved := r.Outcome(nil); !slices.Equal(failed, []string{"slack"}) || len(moved) != 0 {
			t.Errorf("failed %q moved %q, want Slack failed and nothing moved", failed, moved)
		}
	})
}

func TestReads_skipped(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		mark time.Time
		tool string
		want []string
	}{
		{"briefs.31 a bookmark older than 11 days is skipped", _started.Add(-11*_day - time.Minute), "read_channel", []string{"slack"}},
		{"briefs.31 a bookmark older than 11 days is skipped by a search of private messages too", _started.Add(-11*_day - time.Minute),
			"search_public_and_private", []string{"slack"}},
		{"briefs.31 a bookmark of 11 days is not", _started.Add(-11 * _day), "read_channel", nil},
		{"briefs.31 a weekly routine's last run is not, when this one is 3.5 days late", _started.Add(-10*_day - 12*time.Hour - time.Minute),
			"read_channel", nil},
		{"briefs.31 a source the run read no messages of is not", _started.Add(-11*_day - time.Minute), "search_channels", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := NewReads([]string{"slack"}, map[string]time.Time{"slack": c.mark}, _started)
			input, _ := json.Marshal(map[string]any{"tool_name": "mcp__slack__slack_" + c.tool,
				"tool_input": map[string]any{}, "tool_response": "{}"})
			r.Hook(protocol.HookParams{Event: "PostToolUse", Input: input})
			if got := r.Skipped(); !slices.Equal(got, c.want) {
				t.Errorf("skipped %q, want %q", got, c.want)
			}
		})
	}
}

func TestBookmarks_since(t *testing.T) {
	t.Parallel()
	marks := map[string]time.Time{"slack": _started.Add(-3 * _day), "slack:C_ENG": _started.Add(-_day),
		"slack:C_OLD": _started.Add(-4 * _day)}
	for _, c := range []struct {
		name    string
		marks   map[string]time.Time
		channel string
		want    time.Time
	}{
		{"briefs.29 a source with no bookmark reads from 24 hours back", nil, "", _started.Add(-_day)},
		{"briefs.29 a channel reads from its own bookmark when it is newer", marks, "C_ENG", _started.Add(-_day)},
		{"briefs.29 a channel reads from its source's when that is newer", marks, "C_OLD", _started.Add(-3 * _day)},
		{"briefs.29 a channel with no bookmark reads from its source's", marks, "C_NEW", _started.Add(-3 * _day)},
		{"briefs.31 a bookmark of 12 days reads from 11 days back",
			map[string]time.Time{"slack": _started.Add(-12 * _day)}, "", _started.Add(-11 * _day)},
		{"briefs.31 a channel's bookmark of 12 days reads from 11 days back",
			map[string]time.Time{"slack": _started.Add(-13 * _day), "slack:C_ENG": _started.Add(-12 * _day)}, "C_ENG",
			_started.Add(-11 * _day)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := Since(c.marks, _started, "slack", c.channel); !got.Equal(c.want) {
				t.Errorf("since %v, want %v", got, c.want)
			}
		})
	}

	t.Run("briefs.29 Slack's line says to read a channel from its time, and a newer channel has a line", func(t *testing.T) {
		t.Parallel()
		got := Bookmarks([]string{"slack"}, marks, _started, "UTC")
		oldest := func(at time.Time) string {
			return `slack_read_channel oldest "` + strconv.FormatInt(at.Unix(), 10) + `.000000" and page to the end.`
		}
		for _, want := range []string{
			"To read a channel from then, give " + oldest(_started.Add(-3*_day)),
			"\n- slack:C_ENG: since 2026-12-11T09:00Z",
			"To read it from then, give " + oldest(_started.Add(-_day)),
		} {
			if !strings.Contains(got, want) {
				t.Errorf("the block %q lacks %q", got, want)
			}
		}
		if strings.Contains(got, "slack:C_OLD") {
			t.Errorf("the block %q has a line for a channel no newer than its source", got)
		}
	})
}
