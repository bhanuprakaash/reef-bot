package briefs

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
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
		{"timers.41 late, in Tokyo", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(9*time.Hour + 30*time.Minute)}, "Asia/Tokyo",
			[]string{"Late: ran at 18:30, due at 9:00; Reef wasn't running or the Mac was asleep"}},
		{"timers.41 late, in New York", store.Brief{Kind: api.TimerRoutine, Due: due.Add(30 * time.Minute), Fired: due.Add(2 * time.Hour)}, "America/New_York",
			[]string{"Late: ran at 21:00, due at 19:30; Reef wasn't running or the Mac was asleep"}},
		{"timers.41 a slot on another day than the run, in the bot's zone, names the day",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(6 * time.Hour)}, "America/New_York",
			[]string{"Late: ran at 1:00, due on Nov 25 at 19:00; Reef wasn't running or the Mac was asleep"}},
		{"briefs.28 a run that started over 5 minutes after the fire says the queue or a rate limit",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Minute), Started: due.Add(11*time.Minute + time.Second)},
			"Asia/Tokyo", []string{"Late: ran at 9:11, due at 9:00, behind other runs, a Claude limit or outage, no internet or a sleeping Mac"}},
		{"briefs.28 a run that started on another day than its slot names the day",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Started: due.Add(48 * time.Hour)},
			"Asia/Tokyo", []string{"Late: ran at 9:00, due on Nov 26 at 9:00, behind other runs, a Claude limit or outage, no internet or a sleeping Mac"}},
		{"briefs.28 a late run of a fire that waited through a restart says Reef was closed, whatever else it waited for",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Started: due.Add(2 * time.Hour), Restarted: true},
			"Asia/Tokyo", []string{"Late: ran at 11:00, due at 9:00; Reef was closed for part of that time"}},
		{"briefs.28 a run of a fire that waited through a restart and started within 5 minutes is not late",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Started: due.Add(5 * time.Minute), Restarted: true},
			"Asia/Tokyo", []string{}},
		{"briefs.28 a run that started 5 minutes after the fire is not late",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Started: due.Add(5 * time.Minute)},
			"Asia/Tokyo", []string{}},
		{"briefs.28 a late fire whose run started within 5 minutes of it says when the run started",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Hour), Started: due.Add(time.Hour + 5*time.Minute)},
			"Asia/Tokyo", []string{"Late: ran at 10:05, due at 9:00; Reef wasn't running or the Mac was asleep"}},
		{"briefs.28 a late fire whose run then waited over 5 minutes says both, and names the day the run started",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Hour), Started: due.Add(15 * time.Hour)},
			"Asia/Tokyo", []string{"Late: ran at 0:00, due on Nov 26 at 9:00; Reef wasn't running or the Mac was asleep, then waited behind other runs, a Claude limit or outage, no internet or a sleeping Mac"}},
		{"briefs.28 a late fire that then waited through a restart gives the first reason alone",
			store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Hour), Started: due.Add(2 * time.Hour), Restarted: true},
			"Asia/Tokyo", []string{"Late: ran at 11:00, due at 9:00; Reef wasn't running or the Mac was asleep"}},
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
				"Late: ran at 10:00, due at 9:00; Reef wasn't running or the Mac was asleep",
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
		{"briefs.31 a source skipped after the half-read line", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due,
			Half: []string{"gmail"}, Skipped: []string{"slack"}}, "Asia/Tokyo",
			[]string{
				"Gmail had more than I read this time; the next brief picks up the rest.",
				"Slack had messages from more than 11 days ago; I skipped those.",
			}},
		{"briefs.38 closed items come after the other lines", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due,
			Skipped: []string{"slack"}, Closed: []string{"Lena waits for the invoice", "p99 on /charge"}}, "Asia/Tokyo",
			[]string{"Slack had messages from more than 11 days ago; I skipped those.",
				"Closed: Lena waits for the invoice", "Closed: p99 on /charge"}},
		{"briefs.38 a follow-up says what it closed", store.Brief{Kind: api.TimerFollowup, Due: due, Fired: due,
			Closed: []string{"Lena waits for the invoice"}}, "Asia/Tokyo", []string{"Closed: Lena waits for the invoice"}},
		{"briefs.31 a source that failed is not also skipped", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due,
			Failed: []string{"slack"}, Skipped: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it; the next brief will."}},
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
	t.Run("briefs.38 notify_owner refuses an item whose status is neither open nor resolved, and queues nothing", func(t *testing.T) {
		s := NewStaged(nil)
		res := s.Call("Sam", protocol.CallToolParams{Server: Server, Tool: "notify_owner", Input: json.RawMessage(
			`{"text":"Lena is waiting.","items":[{"id":"gmail:t_lena","summary":"Lena asked","status":"done"}]}`)})
		want := `item status "done" must be open or resolved: nothing was queued`
		if !res.IsError || res.Content[0].Text != want || s.Text() != "" || len(s.Items) != 0 {
			t.Errorf("got %+v, staged %q %v; want refused with %q and nothing staged", res, s.Text(), s.Items, want)
		}
	})
	t.Run("briefs.38 notify_owner refuses an item whose summary is blank, and queues nothing", func(t *testing.T) {
		s := NewStaged(nil)
		res := s.Call("Sam", protocol.CallToolParams{Server: Server, Tool: "notify_owner", Input: json.RawMessage(
			`{"text":"Lena has it.","items":[{"id":"gmail:t_lena","summary":" \n","status":"resolved"}]}`)})
		want := "item gmail:t_lena has no summary: nothing was queued"
		if !res.IsError || res.Content[0].Text != want || s.Text() != "" || len(s.Items) != 0 {
			t.Errorf("got %+v, staged %q %v; want refused with %q and nothing staged", res, s.Text(), s.Items, want)
		}
	})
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

func TestLedger_cap(t *testing.T) {
	t.Parallel()
	last := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	open := func(n int) []store.Reported {
		var items []store.Reported
		for i := range n {
			items = append(items, store.Reported{
				Item:  store.Item{ID: fmt.Sprintf("gmail:t_%04d", i), Summary: "Lena waits for the invoice, due Thursday", Status: "open"},
				First: last.AddDate(0, 0, -9), Last: last})
		}
		return items
	}
	t.Run("briefs.33 a thousand open items stay within 8 KB and the cut ones are counted", func(t *testing.T) {
		got := Ledger(open(1000), "UTC")
		if shown := strings.Count(got, "\n- gmail:t_"); len(got) > 8192 || shown != 73 {
			t.Fatalf("the block is %d bytes with %d of 1000 items, want at most 8192 with 73", len(got), shown)
		}
		want := "\n- 927 older items not shown\n</ledger>"
		if !strings.HasSuffix(got, want) {
			t.Errorf("the block ends %q, want it to end %q", got[len(got)-80:], want)
		}
	})
	t.Run("briefs.33 a ledger that fits says nothing was cut", func(t *testing.T) {
		got := Ledger(open(3), "UTC")
		if strings.Contains(got, "not shown") || strings.Count(got, "\n- gmail:t_") != 3 {
			t.Errorf("the block is %q, want all 3 items and no cut line", got)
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
			r := NewReads([]string{"slack"}, nil, time.Now())
			r.Hook(protocol.HookParams{Event: "PostToolUseFailure", Input: input})
			failed, _, read := r.Outcome(nil)
			if slices.Contains(failed, "slack") != c.failed || slices.Contains(read, "slack") == c.failed {
				t.Errorf("error %q: failed %q read %q, want failed %v", c.err, failed, read, c.failed)
			}
		})
	}
}
