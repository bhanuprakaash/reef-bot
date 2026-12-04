package fakeslack_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

func TestLoad_movesByWholeWeeks(t *testing.T) {
	t.Parallel()
	data := `{"anchor":"2026-11-27","channels":{"C":{"name":"c","messages":[
		{"ts":"2026-11-24T09:12","user":"U","text":"a"},
		{"ts":"2026-11-24T09:30","user":"U","text":"b","thread":"2026-11-24T09:12"}]}}}`
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) // 15 days: two whole weeks

	s, err := fakeslack.Load([]byte(data), now)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Channels["C"].Messages
	if got[0].TS != "2026-12-08T09:12" || got[1].TS != "2026-12-08T09:30" || got[1].Thread != "2026-12-08T09:12" {
		t.Fatalf("messages %+v", got)
	}
}

func TestServer(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	existing := `{"theme":"dark","mcpServers":{"other":{"type":"http","url":"http://x"}}}`
	if err := os.WriteFile(filepath.Join(api.ConfigDir(), ".claude.json"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	var big []fakeslack.Message
	for i := range 500 { // 500 messages of ~250 characters: over one page
		big = append(big, fakeslack.Message{TS: "2026-12-01T09:12", User: "U", Text: strings.Repeat("x", 100) + string(rune('a'+i%26))})
	}
	s := fakeslack.New(t, api, fakeslack.Config{Slack: fakeslack.Slack{
		Users:    map[string]string{"U": "Una"},
		Channels: map[string]fakeslack.Channel{"C_BIG": {Name: "big", Messages: big}},
	}})

	t.Run("it registers as the real connector's name and keeps what was there", func(t *testing.T) {
		var file struct {
			Theme      string                       `json:"theme"`
			MCPServers map[string]map[string]string `json:"mcpServers"`
		}
		data, err := os.ReadFile(filepath.Join(api.ConfigDir(), ".claude.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		if file.Theme != "dark" || file.MCPServers["other"]["url"] != "http://x" ||
			file.MCPServers["plugin:slack:slack"]["url"] != s.URL() {
			t.Fatalf("%s", data)
		}
	})

	t.Run("a read over 16k characters pages on line ends and records the call", func(t *testing.T) {
		first := call(t, s, "slack_read_channel", `{"channel":"big"}`)
		lines := strings.Split(first, "\n")
		for _, l := range lines[:len(lines)-2] { // the paging text follows the last message
			if !strings.HasPrefix(l, `{"ts":`) || !strings.HasSuffix(l, "}") {
				t.Fatalf("a message was cut: %q", l)
			}
		}
		if !strings.Contains(first, `"has_more":true`) {
			t.Fatalf("no more pages: %q", first[len(first)-200:])
		}
		if got := s.Calls(); len(got) == 0 || got[0].Tool != "slack_read_channel" {
			t.Fatalf("calls %+v", got)
		}
	})
}

func TestNewIn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := fakeslack.NewIn(t, dir, fakeslack.Config{Slack: fakeslack.Slack{
		Users:    map[string]string{"U": "Una"},
		Channels: map[string]fakeslack.Channel{"C_ONE": {Name: "one"}},
	}})

	data, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if err != nil || !strings.Contains(string(data), `"plugin:slack:slack"`) || !strings.Contains(string(data), s.URL()) {
		t.Fatalf("%s, %v", data, err)
	}
	if err := s.Arrive("C_NONE", fakeslack.Message{}); err == nil {
		t.Error("a message arrived in a channel the fake doesn't have")
	}
	if err := s.Arrive("C_ONE", fakeslack.Message{TS: "2026-12-01T09:12", User: "U", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	got := call(t, s, "slack_read_channel", `{"channel":"one"}`)
	if !strings.Contains(got, `"from":"Una"`) || !strings.Contains(got, `"text":"hello"`) {
		t.Errorf("read %q", got)
	}
	if calls := s.Calls(); len(calls) != 1 || calls[0].Output != got {
		t.Errorf("calls %+v, want one that returned %q", calls, got)
	}
}

// call makes one tools/call over HTTP and returns the first text block.
func call(t *testing.T, s *fakeslack.Server, tool, args string) string {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
	res, err := http.Post(s.URL(), "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.Result.Content[0].Text
}
