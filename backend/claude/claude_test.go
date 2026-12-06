package claude

import (
	"encoding/json"
	"os"
	"testing"
)

func TestMinimum(t *testing.T) {
	t.Run("claude.6 the minimum is the engine's Agent SDK claudeCodeVersion", func(t *testing.T) {
		body, err := os.ReadFile("../../engine/node_modules/@anthropic-ai/claude-agent-sdk/package.json")
		if err != nil {
			t.Fatalf("the engine's SDK is not installed (bun install): %v", err)
		}
		var sdk struct {
			ClaudeCodeVersion string `json:"claudeCodeVersion"`
		}
		if err := json.Unmarshal(body, &sdk); err != nil {
			t.Fatal(err)
		}
		if sdk.ClaudeCodeVersion != Minimum {
			t.Errorf("Minimum is %s, the SDK's claudeCodeVersion %s", Minimum, sdk.ClaudeCodeVersion)
		}
	})
}

func TestAtLeast(t *testing.T) {
	tests := []struct {
		give string
		want bool
	}{
		{"2.1.332", true},
		{"2.1.340", true},
		{"2.2.0", true},
		{"3.0.0", true},
		{"2.1.331", false},
		{"2.0.999", false},
		{"1.9.400", false},
		{"", false},
		{"2.1", false},
		{"2.1.x", false},
	}
	for _, tt := range tests {
		t.Run(tt.give, func(t *testing.T) {
			if got := atLeast(tt.give, Minimum); got != tt.want {
				t.Errorf("atLeast(%q) = %v, want %v", tt.give, got, tt.want)
			}
		})
	}
}
