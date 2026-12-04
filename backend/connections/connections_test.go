package connections

import (
	"maps"
	"testing"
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
