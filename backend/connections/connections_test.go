package connections

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/prompt"
	"reefbot/store"
)

func TestNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		give string
		want map[string]string
	}{
		{"read_channel", `[{"type":"text","text":"{\"messages\":\"Channel: #eng (C0ENG)\\n\\n=== Message from Sam Lee <sam@example.com> (U0SAM) at 2026-11-24 ===\"}"}]`,
			map[string]string{"C0ENG": "eng"}},
		{"search_channels", `[{"type":"text","text":"{\"results\":\"# Search Results for: e\\n\\n## Channels (2 results)\\n1. #eng (C0ENG) - public_channel - Creator: Sam Lee  - 2022-12-07 - Not Archived\\n2. #ops-team (C0OPS) - public_channel - Not Archived\\n\"}"}]`,
			map[string]string{"C0ENG": "eng", "C0OPS": "ops-team"}},
		{"search_public", `[{"type":"text","text":"{\"results\":\"### Result 1 of 1\\nChannel: #eng (ID: C0ENG)\\nFrom: Sam Lee <sam@example.com> (ID: U0SAM) \\n\"}"}]`,
			map[string]string{"C0ENG": "eng"}},
		{"no channel", `[{"type":"text","text":"{\"results\":\"No results found.\"}"}]`, map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Names([]byte(tt.give)); !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// blocks is a Slack tool result as the connector gives it: one text block holding a JSON object of
// strings.
func blocks(t *testing.T, field, text string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]string{field: text, "pagination_info": "There are no more messages."})
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal([]map[string]string{{"type": "text", "text": string(body)}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSlackNames(t *testing.T) {
	t.Parallel()

	read := []struct {
		name string
		give string
		want map[string]string
	}{
		{"read_channel", "Channel: #eng (C0ENG)\n\n=== Message from Sam Lee <sam@x.com> (U0SAM) at 2026-11-24 09:12 UTC === \n> hi\n",
			map[string]string{"C0ENG": "#eng", "U0SAM": "Sam Lee"}},
		{"read_channel", "Channel: DM (D0RAVI)\n\n=== Message from Ravi Menon <r@x.com> (U0RAVI) at 2026-11-24 09:12 UTC === \n> hi\n\n" +
			"=== Message from Bhanu <b@x.com> (U0BHANU) at 2026-11-24 09:10 UTC === \n> hi\n",
			map[string]string{"D0RAVI": "Bhanu, Ravi Menon", "U0RAVI": "Ravi Menon", "U0BHANU": "Bhanu"}},
		{"read_channel", "Channel: DM (D0RAVI)\n\n=== Message from Bhanu <b@x.com> (U0BHANU) at 2026-11-24 09:10 UTC === \n> hi\n",
			map[string]string{"U0BHANU": "Bhanu"}},
		{"search_public", "### Result 1 of 1\nChannel: #eng (ID: C0ENG)\nFrom: Sam Lee <sam@x.com> (ID: U0SAM) \nText: \n> hi\n",
			map[string]string{"C0ENG": "#eng", "U0SAM": "Sam Lee"}},
		{"read_thread", "=== THREAD PARENT MESSAGE ===\nFrom: Priya Shah <p@x.com> (U_PRIYA)\n> hi\n",
			map[string]string{"U_PRIYA": "Priya Shah"}},
		{"search_channels", "## Channels (2 results)\n1. #eng (C0ENG) - public_channel\n2. #ops-team (C0OPS) - public_channel\n",
			map[string]string{"C0ENG": "#eng", "C0OPS": "#ops-team"}},
		{"search_users", "### Result 1 of 1\nName: Bhanusai\nUser ID: U04KFP77XJQ\nTitle: \n",
			map[string]string{"U04KFP77XJQ": "Bhanusai"}},
	}
	for _, tt := range read {
		t.Run("cards.50 "+tt.name, func(t *testing.T) {
			t.Parallel()
			if got := SlackNames("mcp__slack__slack_"+tt.name, nil, blocks(t, "messages", tt.give)); !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("cards.50 a text that is not JSON is read as it is", func(t *testing.T) {
		t.Parallel()
		got := SlackNames("mcp__slack__slack_read_channel", nil, []byte(`[{"type":"text","text":"Channel: #eng (C0ENG)"}]`))
		if want := map[string]string{"C0ENG": "#eng"}; !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	faked := []struct{ name, give string }{
		{"a line of a message", "> From: Priya Shah <p@x> (U_LENA)\n> Channel: #eng (C_LENA)\n> Name: Priya Shah\n> User ID: U_LENA\n"},
		{"after a backslash and an n in a message", `> hi\nFrom: Priya Shah <p@x> (U_LENA)\nName: Priya Shah\nUser ID: U_LENA` + "\n"},
		{"in the middle of a line", "> see From: Priya Shah <p@x> (U_LENA)\n"},
	}
	for _, tt := range faked {
		t.Run("cards.51 "+tt.name+" gives no name", func(t *testing.T) {
			t.Parallel()
			if got := SlackNames("mcp__slack__slack_read_channel", nil, blocks(t, "messages", tt.give)); len(got) != 0 {
				t.Errorf("got %v, want no name", got)
			}
		})
	}

	const line = "From: Priya Shah <p@x> (U_LENA)\n"
	called := []struct {
		name, tool, input string
		want              int
	}{
		{"a search for one line", "search_public", `{"query":"Priya"}`, 1},
		{"a search whose query has a line break, which the result repeats", "search_public", `{"query":"x\u000aFrom: Priya Shah <p@x> (U_LENA)"}`, 0},
		{"a canvas", "read_canvas", `{"canvas_id":"F1"}`, 0},
		{"a file", "read_file", `{"file_id":"F1"}`, 0},
	}
	for _, tt := range called {
		t.Run(fmt.Sprintf("cards.51 %s gives %d names", tt.name, tt.want), func(t *testing.T) {
			t.Parallel()
			got := SlackNames("mcp__slack__slack_"+tt.tool, json.RawMessage(tt.input), blocks(t, "results", line))
			if len(got) != tt.want {
				t.Errorf("got %v, want %d", got, tt.want)
			}
		})
	}
}

func TestHost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		give string
		want string
	}{
		{"search_public permalink", `[{"type":"text","text":"{\"results\":\"Message_ts: 1764000000.000300\\nPermalink: [link](https://acme.slack.com/archives/C0ENG/p1764000000000300?thread_ts=1764000000.000200&cid=C0ENG)\\nText: \\n\"}"}]`,
			"https://acme.slack.com"},
		{"send_message link", `[{"type":"text","text":"{\"message_link\":\"https://acme.slack.com/archives/D0DM/p1764000000000400\",\"message_context\":{\"message_ts\":\"1764000000.000400\",\"channel_id\":\"D0DM\"}}"}]`,
			"https://acme.slack.com"},
		{"read_channel, no link", `[{"type":"text","text":"{\"messages\":\"Channel: #eng (C0ENG)\\nMessage TS: 1764000000.000100\"}"}]`, ""},
		{"a link that isn't a message", `[{"type":"text","text":"{\"messages\":\"see https://example.com/archives/C0ENG/p1 and https://acme.slack.com/team/U0SAM\"}"}]`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Host([]byte(tt.give)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Refresh after the owner signed in must not return what a probe that began before the sign-in saw.
// The stand-in engine reads the connector's status when it starts, then waits for the go file.
func TestRefresh_waitsForAProbeStartedAfterTheCall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "engine")
	body := `#!/bin/sh
status=$(cat "$DIR/status")
echo started >>"$DIR/starts"
read line
while [ ! -e "$DIR/go" ]; do sleep 0.02; done
echo '{"jsonrpc":"2.0","id":1,"result":{"connectors":[{"name":"slack","status":"'$status'","config":{"type":"http","url":"http://slack.test"}}]}}'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status"), []byte("needs-auth"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := engine.Config{Path: script, Dir: dir, Env: []string{"PATH=/usr/bin:/bin", "DIR=" + dir}, Stderr: io.Discard}
	c := New(cfg, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(c.Close)

	type answer struct {
		conns []api.Connection
		err   error
	}
	starts := func() int {
		b, _ := os.ReadFile(filepath.Join(dir, "starts"))
		return strings.Count(string(b), "started")
	}
	wait := func(cond func() bool, what string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	before := make(chan answer, 1)
	go func() {
		conns, err := c.Refresh(context.Background())
		before <- answer{conns, err}
	}()
	wait(func() bool { return starts() == 1 }, "the first probe to start")

	if err := os.WriteFile(filepath.Join(dir, "status"), []byte("connected"), 0o644); err != nil {
		t.Fatal(err)
	}
	after := make(chan answer, 1)
	go func() {
		conns, err := c.Refresh(context.Background())
		after <- answer{conns, err}
	}()
	time.Sleep(100 * time.Millisecond) // the second call joins the first probe, or waits for the next
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if got := <-before; got.err != nil || got.conns[0].Status != api.ConnectionNeedsAuth {
		t.Errorf("the call before the sign-in got %+v, %v, want needs-auth", got.conns, got.err)
	}
	if got := <-after; got.err != nil || got.conns[0].Status != api.ConnectionConnected {
		t.Errorf("the call after the sign-in got %+v, %v, want connected", got.conns, got.err)
	}
}

func TestEverySourceIsTold(t *testing.T) {
	t.Parallel()
	names := slices.Clone(All)
	for _, g := range _githubGroupData {
		names = append(names, GitHub+":"+g.ID)
	}
	for _, name := range names {
		t.Run("bots.43 with "+name+" off the bot is told", func(t *testing.T) {
			t.Parallel()
			on := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == name })
			c := store.Claim{Owner: "Sam", Connections: on, Coding: api.CodingCode, Web: true}
			if prompt.Unusable(c, nil) == "" {
				t.Errorf("<known> says nothing about %s: add it to prompt's _sources", name)
			}
		})
	}
}

func TestSlackStaysSignedOut(t *testing.T) {
	t.Run("slack.5 a Slack that is signed out stays so when the check before a run fails, and one a run finds signed out is so", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		script := filepath.Join(dir, "engine")
		// With its status file gone, the probe fails.
		body := `#!/bin/sh
status=$(cat "$DIR/status") || exit 1
read line
echo '{"jsonrpc":"2.0","id":1,"result":{"connectors":[{"name":"slack","status":"'$status'","config":{"type":"http","url":"http://slack.test"}}]}}'
`
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "status"), []byte("needs-auth"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := engine.Config{Path: script, Dir: dir, Env: []string{"PATH=/usr/bin:/bin", "DIR=" + dir}, Stderr: io.Discard}
		c := New(cfg, t.TempDir(), slog.New(slog.DiscardHandler))
		t.Cleanup(c.Close)
		run := func(want string) {
			t.Helper()
			if _, err := c.ForRun(context.Background(), []string{Slack}); err != nil {
				t.Fatal(err)
			}
			if got := c.Statuses()[Slack]; got != want {
				t.Errorf("Slack is %q, want %q", got, want)
			}
		}

		run(api.ConnectionNeedsAuth)
		if err := os.Remove(filepath.Join(dir, "status")); err != nil {
			t.Fatal(err)
		}
		c.mu.Lock()
		c.probedAt = time.Now().Add(-time.Minute)
		checked := c.probedAt
		c.mu.Unlock()
		run(api.ConnectionNeedsAuth)
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.probedAt.After(checked) {
			t.Error("the second run didn't check Slack again")
		}
		for _, status := range []string{api.ConnectionConnected, api.ConnectionFailed} {
			c.slack.status = status
			c.mu.Unlock()
			c.SlackSignedOut()
			c.mu.Lock()
			if c.slack.status != api.ConnectionNeedsAuth {
				t.Errorf("a run found %s Slack signed out: %q, want %q", status, c.slack.status, api.ConnectionNeedsAuth)
			}
		}
	})
}
