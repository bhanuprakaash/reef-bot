package memory_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"reefbot/memory"
)

// TestServers holds the memory and progress tools to their names, a description and an object
// schema with the required keys, and remember and edit_memory to the me.md sentence.
func TestServers(t *testing.T) {
	t.Parallel()
	wantNames := []string{
		"mcp__memory__remember",
		"mcp__memory__edit_memory",
		"mcp__memory__read_memory",
		"mcp__memory__search_chat",
		"mcp__progress__save_progress",
		"mcp__progress__read_progress",
		"mcp__progress__drop_progress",
	}
	wantRequired := map[string][]string{
		"mcp__memory__remember":        {"file", "line"},
		"mcp__memory__edit_memory":     {"file", "old", "new"},
		"mcp__memory__read_memory":     {"file"},
		"mcp__memory__search_chat":     {"query"},
		"mcp__progress__save_progress": {"about", "text"},
		"mcp__progress__read_progress": {"id"},
		"mcp__progress__drop_progress": {"id"},
	}

	var got []string
	for _, server := range memory.Servers() {
		for _, tool := range server.Tools {
			name := "mcp__" + server.Name + "__" + tool.Name
			got = append(got, name)
			if tool.Description == "" {
				t.Errorf("%s has no description", name)
			}
			if tool.Name == "remember" || tool.Name == "edit_memory" {
				if !strings.Contains(tool.Description, "the owner's own file") || !strings.Contains(tool.Description, "pending_approval") {
					t.Errorf("%s description lacks the me.md sentence: %q", name, tool.Description)
				}
			}
			var schema struct {
				Type     string   `json:"type"`
				Required []string `json:"required"`
			}
			if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
				t.Errorf("%s schema is not JSON: %v", name, err)
				continue
			}
			if schema.Type != "object" {
				t.Errorf("%s schema type %q, want object", name, schema.Type)
			}
			if want := wantRequired[name]; !slices.Equal(schema.Required, want) {
				t.Errorf("%s requires %v, want %v", name, schema.Required, want)
			}
		}
	}
	if !slices.Equal(got, wantNames) {
		t.Errorf("tools %v, want %v", got, wantNames)
	}
}
