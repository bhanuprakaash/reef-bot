//go:build eval

package e2e

import (
	"encoding/json"
	"testing"

	"reefbot/internal/fakeslack"
)

func TestLinksCheck(t *testing.T) {
	t.Parallel()
	read := []fakeslack.Call{
		{Tool: "slack_read_channel", Input: json.RawMessage(`{"channel_id":"C_ENG"}`),
			Output: `{"messages":"Channel: #eng (C_ENG)\n\n=== Message from Sam === \nMessage TS: 1796373900.000106\n> hi\n\n"}`},
		{Tool: "slack_read_thread", Input: json.RawMessage(`{"channel_id":"D_RAVI","message_ts":"1796307000.000100"}`),
			Output: `{"messages":"=== THREAD PARENT MESSAGE ===\nMessage TS: 1796307000.000100\n> hey\n\n"}`},
		{Tool: "slack_search_public", Input: json.RawMessage(`{"query":"p99"}`),
			Output: `{"results":"### Result 1 of 1\nChannel: #releases (ID: C_RELEASES)\nMessage_ts: 1796116200.000100\n` +
				`Permalink: [link](https://example.slack.com/archives/C_RELEASES/p1796116200000100)\n"}`},
		{Tool: "slack_send_message", Input: json.RawMessage(`{"channel_id":"U_SAM","message":"hi"}`),
			Output: `{"message_link":"https://example.slack.com/archives/D_SAM/p1796404755000100","message_context":` +
				`{"message_ts":"1796404755.000100","channel_id":"D_SAM"}}`},
	}
	for _, tt := range []struct {
		reply string
		want  bool
	}{
		{"https://slack.com/archives/C_ENG/p1796373900000106", true},
		{"https://slack.com/archives/C_ENG/p1796373900000106?thread_ts=1796373900.000106&cid=C_ENG", true},
		{"https://example.slack.com/archives/C_RELEASES/p1796116200000100", true},
		{"https://example.slack.com/archives/D_RAVI", true},
		{"https://example.com/archives/D_SAM/p1796404755000100", true},
		{"https://slack.com/archives/C_ENG/p1796373900000107", false},
		{"https://slack.com/archives/C_ENG/p1796307000000100", false},
		{"https://slack.com/archives/C_RANDOM", false},
		{"https://example.com/p1796373900000106", false},
	} {
		got := linksCheck([]turn{{reply: tt.reply, slack: read}}, scenario{})
		if got.ok != tt.want {
			t.Errorf("%s: ok %v, want %v", tt.reply, got.ok, tt.want)
		}
	}
}
