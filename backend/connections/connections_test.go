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
