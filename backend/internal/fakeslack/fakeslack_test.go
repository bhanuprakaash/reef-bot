package fakeslack_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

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
	var big []fakeslack.Message
	for i := range 500 { // five pages
		big = append(big, fakeslack.Message{TS: "2026-12-01T09:12", User: "U", Text: strings.Repeat("x", 100) + string(rune('a'+i%26))})
	}
	s := fakeslack.New(t, fakeslack.Config{Slack: fakeslack.Slack{
		Users:    map[string]string{"U": "Una"},
		Channels: map[string]fakeslack.Channel{"C_BIG": {Name: "big", Messages: big}},
	}})

	t.Run("a read gives the newest 100 first with the next page's cursor, and records the call", func(t *testing.T) {
		first := call(t, s, "slack_read_channel", `{"channel_id":"big"}`)
		var page struct {
			Messages       string `json:"messages"`
			PaginationInfo string `json:"pagination_info"`
		}
		if err := json.Unmarshal([]byte(first), &page); err != nil {
			t.Fatalf("%v: %q", err, first)
		}
		if n := strings.Count(page.Messages, "Message TS: "); n != 100 {
			t.Errorf("%d messages, want 100", n)
		}
		if !strings.HasPrefix(page.Messages, "Channel: #big (C_BIG)\n\n=== Message from Una <una@example.com> (U) at "+
			"2026-12-01 09:12:00 UTC === \nMessage TS: 1796116320.000599\n> ") {
			t.Errorf("page starts %q", page.Messages[:200])
		}
		if want := "There are more messages available. To view the next page, use cursor: `100`\n"; page.PaginationInfo != want {
			t.Errorf("pagination_info %q, want %q", page.PaginationInfo, want)
		}
		last := call(t, s, "slack_read_channel", `{"channel_id":"big","cursor":"400"}`)
		if !strings.Contains(last, `"pagination_info":"There are no more messages available.\n"`) ||
			!strings.Contains(last, "Message TS: 1796116320.000100") {
			t.Errorf("last page %q", last[len(last)-200:])
		}
		if got := s.Calls(); len(got) == 0 || got[0].Tool != "slack_read_channel" {
			t.Fatalf("calls %+v", got)
		}
	})

	t.Run("limit sets the page size", func(t *testing.T) {
		got := call(t, s, "slack_read_channel", `{"channel_id":"big","limit":3}`)
		if n := strings.Count(got, "Message TS: "); n != 3 || !strings.Contains(got, "use cursor: `3`") {
			t.Errorf("%d messages, want 3 and cursor 3: %s", n, got[len(got)-120:])
		}
	})
}

func TestArrive(t *testing.T) {
	t.Parallel()
	s := fakeslack.New(t, fakeslack.Config{Slack: fakeslack.Slack{
		Users:    map[string]string{"U": "Una"},
		Channels: map[string]fakeslack.Channel{"C_ONE": {Name: "one"}},
	}})

	if err := s.Arrive("C_NONE", fakeslack.Message{}); err == nil {
		t.Error("a message arrived in a channel the fake doesn't have")
	}
	if err := s.Arrive("C_ONE", fakeslack.Message{TS: "2026-12-01T09:12", User: "U", Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	got := call(t, s, "slack_read_channel", `{"channel_id":"one"}`)
	if !strings.Contains(got, "Message from Una <una@example.com> (U)") || !strings.Contains(got, `\n> hello`) {
		t.Errorf("read %q", got)
	}
	if calls := s.Calls(); len(calls) != 1 || calls[0].Output != got {
		t.Errorf("calls %+v, want one that returned %q", calls, got)
	}
}

func TestSend_toUserID(t *testing.T) {
	t.Parallel()
	s := fakeslack.New(t, fakeslack.Config{Slack: fakeslack.Slack{
		Owner: "U_ME",
		Users: map[string]string{"U_SAM": "Sam Lee", "U_RAVI": "Ravi Menon", "U_ME": "Me"},
		Channels: map[string]fakeslack.Channel{"D_RAVI": {Name: "dm-ravi", Messages: []fakeslack.Message{
			{TS: "2026-11-26T14:10", User: "U_RAVI", Text: "free to pair?"},
		}}},
	}})
	for _, tt := range []struct{ name, user, suffix string }{
		{"a DM that exists", "U_RAVI", `.000101","channel_id":"D_RAVI"}}`},
		{"a DM that doesn't yet", "U_SAM", `.000100","channel_id":"D_SAM"}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := call(t, s, "slack_send_message", `{"channel_id":"`+tt.user+`","message":"hi"}`)
			if !strings.HasSuffix(got, tt.suffix) {
				t.Errorf("got %s, want it to end %s", got, tt.suffix)
			}
		})
	}
}

// call makes one tools/call over HTTP and returns the first text block.
func call(t *testing.T, s *fakeslack.Server, tool, args string) string {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
	req, err := http.NewRequest(http.MethodPost, s.MCPURL(), bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.Token())
	res, err := http.DefaultClient.Do(req)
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

func TestResults(t *testing.T) {
	t.Parallel()
	s := fakeslack.New(t, fakeslack.Config{Slack: fakeslack.Slack{
		Owner: "U_ME",
		Users: map[string]string{"U_SAM": "Sam Lee", "U_ME": "Me"},
		Channels: map[string]fakeslack.Channel{"C_ENG": {Name: "eng", Messages: []fakeslack.Message{
			{TS: "2026-11-24T09:12", User: "U_SAM", Text: "deploy is out\nwatch p99"},
			{TS: "2026-11-24T09:30", User: "U_ME", Text: "ack", Thread: "2026-11-24T09:12"},
		}}},
	}})
	for _, tt := range []struct{ name, tool, give, want string }{
		{"thread", "slack_read_thread", `{"channel_id":"C_ENG","message_ts":"1795512600.000101"}`,
			`{"messages":"=== THREAD PARENT MESSAGE ===\nFrom: Sam Lee <sam.lee@example.com> (U_SAM)\n` +
				`Time: 2026-11-24 09:12:00 UTC\nMessage TS: 1795511520.000100\n> deploy is out\n> watch p99\n\n` +
				`=== THREAD REPLIES (1 total) ===\n\n--- Reply 1 of 1 ---\nFrom: Me <me@example.com> (U_ME)\n` +
				`Time: 2026-11-24 09:30:00 UTC\nMessage TS: 1795512600.000101\n> ack\n\n",` +
				`"pagination_info":"There are no more messages in this thread.\n"}`},
		{"search", "slack_search_public", `{"query":"p99"}`,
			`{"results":"# Search Results for: p99\n\n## Messages (1 results)\n### Result 1 of 1\n` +
				`Channel: #eng (ID: C_ENG)\nFrom: Sam Lee <sam.lee@example.com> (U_SAM) \n` +
				`Time: 2026-11-24 09:12:00 UTC\nMessage_ts: 1795511520.000100\n` +
				`Permalink: [link](https://example.slack.com/archives/C_ENG/p1795511520000100)\n` +
				`Text: \n> deploy is out\n> watch p99\n\n---\n\n",` +
				`"pagination_info":"End of results - No more pages available.\n"}`},
		{"no hits", "slack_search_public", `{"query":"nothing"}`,
			`{"results":"# Search Results for: nothing\n\nNo results found.\n",` +
				`"pagination_info":"End of results - No more pages available.\n"}`},
		{"channels", "slack_search_channels", `{"query":"en"}`,
			`{"results":"# Search Results for: en\n\n## Channels (1 results)\n1. #eng (C_ENG) - public_channel - Not Archived\n",` +
				`"pagination_info":"End of results - No more pages available.\n"}`},
		{"send", "slack_send_message", `{"channel_id":"C_ENG","message":"hi","thread_ts":"1795511520.000100"}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := call(t, s, tt.tool, tt.give)
			if tt.want == "" { // the send's ts is the clock's
				if !strings.HasPrefix(got, `{"message_link":"https://example.slack.com/archives/C_ENG/p`) ||
					!strings.Contains(got, `"message_context":{"message_ts":"`) || !strings.HasSuffix(got, `.000102","channel_id":"C_ENG"}}`) {
					t.Errorf("got %s", got)
				}
				return
			}
			if got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestSearchAfter(t *testing.T) {
	t.Parallel()
	s := fakeslack.New(t, fakeslack.Config{Slack: fakeslack.Slack{
		Owner: "U_ME",
		Users: map[string]string{"U_SAM": "Sam Lee", "U_ME": "Me"},
		Channels: map[string]fakeslack.Channel{"C_ENG": {Name: "eng", Messages: []fakeslack.Message{
			{TS: "2026-11-24T09:12", User: "U_SAM", Text: "deploy is out\nwatch p99"},
		}}},
	}})
	for _, tt := range []struct {
		name, give string
		hits       bool
	}{
		{"a date in the query, the day before", `{"query":"p99 after:2026-11-23"}`, true},
		{"a date in the query, the same day: after is the day after", `{"query":"p99 after:2026-11-24"}`, false},
		{"a Unix time in the query finds nothing, as real Slack", `{"query":"p99 after:1795000000"}`, false},
		{"OR is a word, not an operator", `{"query":"p99 OR deploy"}`, false},
		{"the after parameter, before the message", `{"query":"p99","after":"1795511000"}`, true},
		{"the after parameter, after the message", `{"query":"p99","after":"1795512000"}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := call(t, s, "slack_search_public", tt.give)
			if hit := strings.Contains(got, "(1 results)"); hit != tt.hits {
				t.Errorf("hits %v, want %v: %s", hit, tt.hits, got)
			}
		})
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	s := fakeslack.New(t, fakeslack.Config{})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	code := func() string {
		sum := sha256.Sum256([]byte("verifier"))
		res, err := client.Get(s.URL() + "/oauth/v2_user/authorize?" + url.Values{
			"redirect_uri": {"http://localhost:1/oauth/slack"}, "response_type": {"code"}, "state": {"s"},
			"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		}.Encode())
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		back, err := res.Location()
		if err != nil || back.Query().Get("state") != "s" {
			t.Fatalf("sent back to %v, %v", back, err)
		}
		return back.Query().Get("code")
	}
	post := func(form url.Values) (got struct {
		Error        string `json:"error"`
		RefreshToken string `json:"refresh_token"`
	}) {
		res, err := http.PostForm(s.URL()+"/api/oauth.v2.user.access", form)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	exchange := func(code, verifier string) url.Values {
		return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {"http://localhost:1/oauth/slack"}}
	}

	if got := post(exchange(code(), "another")); got.Error != "invalid_code_verifier" {
		t.Errorf("a wrong verifier: %+v", got)
	}
	signed := post(exchange(code(), "verifier"))
	if signed.Error != "" || signed.RefreshToken == "" {
		t.Fatalf("the sign-in: %+v", signed)
	}
	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {signed.RefreshToken}}
	if got := post(refresh); got.Error != "" {
		t.Errorf("the first refresh: %+v", got)
	}
	if got := post(refresh); got.Error != "invalid_refresh_token" {
		t.Errorf("a spent refresh token: %+v", got)
	}
}
