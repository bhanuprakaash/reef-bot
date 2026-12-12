package briefs

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

func TestLines(t *testing.T) {
	t.Parallel()
	due := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC) // 9:00 in Tokyo, 19:00 the day before in New York
	for _, c := range []struct {
		name  string
		brief store.Brief
		zone  string
		want  []string
	}{
		{"on time", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(5 * time.Minute)}, "Asia/Tokyo", []string{}},
		{"late, in Tokyo", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(9*time.Hour + 30*time.Minute)}, "Asia/Tokyo",
			[]string{"Late: ran at 18:30, the Mac was asleep at 9:00"}},
		{"late, in New York", store.Brief{Kind: api.TimerRoutine, Due: due.Add(30 * time.Minute), Fired: due.Add(2 * time.Hour)}, "America/New_York",
			[]string{"Late: ran at 21:00, the Mac was asleep at 19:30"}},
		{"briefs.28 a run that started over 5 minutes after the fire says the queue or a rate limit",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Minute), Started: due.Add(11*time.Minute + time.Second)},
			"Asia/Tokyo", []string{"Late: ran at 9:11, due at 9:00, behind other runs or a rate limit"}},
		{"briefs.28 a run that started 5 minutes after the fire is not late",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Started: due.Add(5 * time.Minute)},
			"Asia/Tokyo", []string{}},
		{"briefs.28 a fire over 5 minutes late blames the sleep alone, whenever the run started",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Hour), Started: due.Add(2 * time.Hour)},
			"Asia/Tokyo", []string{"Late: ran at 10:00, the Mac was asleep at 9:00"}},
		{"briefs.28 a brief with no start has no queue line",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Minute)}, "Asia/Tokyo", []string{}},
		{"briefs.28 a follow-up that started late is not late",
			store.Brief{Kind: api.TimerFollowup, Due: due, Fired: due, Started: due.Add(time.Hour)}, "Asia/Tokyo", []string{}},
		{"failed", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Failed: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it; the next brief will."}},
		{"half read", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Half: []string{"slack", "gmail"}}, "Asia/Tokyo",
			[]string{"Slack and Gmail had more than I read this time; the next brief picks up the rest."}},
		{"briefs.16 failed and half read of one source says only failed", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due,
			Failed: []string{"slack"}, Half: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it; the next brief will."}},
		{"late, then failed, then half read", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Hour),
			Failed: []string{"slack"}, Half: []string{"gmail"}}, "Asia/Tokyo",
			[]string{
				"Late: ran at 10:00, the Mac was asleep at 9:00",
				"Couldn't read Slack this time, so this doesn't cover it; the next brief will.",
				"Gmail had more than I read this time; the next brief picks up the rest.",
			}},
		{"briefs.27 a follow-up is never late", store.Brief{Kind: api.TimerFollowup, Due: due, Fired: due.Add(time.Hour)},
			"Asia/Tokyo", []string{}},
		{"briefs.27 a follow-up failed", store.Brief{Kind: api.TimerFollowup, Due: due, Fired: due, Failed: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it."}},
		{"briefs.27 a follow-up half read", store.Brief{Kind: api.TimerFollowup, Due: due, Fired: due, Half: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Slack had more than I read, so this may not cover everything."}},
		{"briefs.16 a follow-up failed and half read of one source says only failed", store.Brief{Kind: api.TimerFollowup, Due: due,
			Fired: due, Failed: []string{"slack"}, Half: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := Lines(c.brief, c.zone); !slices.Equal(got, c.want) {
				t.Errorf("lines %q, want %q", got, c.want)
			}
		})
	}
}

func TestStaged_itemIDs(t *testing.T) {
	t.Parallel()
	t.Run("briefs.18 notify_owner refuses an item id off the pattern, and queues a good one", func(t *testing.T) {
		call := func(s *Staged, id string) protocol.CallToolResult {
			return s.Call("Sam", protocol.CallToolParams{Server: Server, Tool: "notify_owner", Input: json.RawMessage(
				`{"text":"Lena is waiting.","items":[{"id":"` + id + `","summary":"Lena asked","status":"open"}]}`)})
		}
		s := NewStaged(nil)
		res := call(s, "C_ENG:1733140000.1234")
		want := `item id "C_ENG:1733140000.1234" must match ^(slack|gmail):\S+$: nothing was queued`
		if !res.IsError || res.Content[0].Text != want || s.Text() != "" || len(s.Items) != 0 {
			t.Errorf("an id off the schema: %+v, staged %q %v; want refused with %q and nothing staged",
				res, s.Text(), s.Items, want)
		}
		if res := call(s, "slack:C_ENG:1733140000.1234"); res.IsError || s.Text() != "Lena is waiting." || len(s.Items) != 1 {
			t.Errorf("a good id: %+v, staged %q %v; want it queued", res, s.Text(), s.Items)
		}
	})
}

func TestReads_knownAnswers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, err string
		failed    bool
	}{
		{"a known answer with its prefix is read", "execution_failed: channel_not_found", false},
		{"a known answer without its prefix is read", "channel_not_found", false},
		{"a known answer mid-text fails the source", "execution_failed: slack said channel_not_found", true},
	} {
		t.Run("briefs.14 "+c.name, func(t *testing.T) {
			t.Parallel()
			input, err := json.Marshal(map[string]any{
				"tool_name": "mcp__slack__slack_read_channel", "tool_input": map[string]any{}, "error": c.err})
			if err != nil {
				t.Fatal(err)
			}
			r := NewReads([]string{"slack"})
			r.Hook(protocol.HookParams{Event: "PostToolUseFailure", Input: input})
			failed, _, read := r.Outcome(nil)
			if slices.Contains(failed, "slack") != c.failed || slices.Contains(read, "slack") == c.failed {
				t.Errorf("error %q: failed %q read %q, want failed %v", c.err, failed, read, c.failed)
			}
		})
	}
}
