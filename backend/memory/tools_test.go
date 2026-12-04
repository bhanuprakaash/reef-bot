package memory_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"reefbot/memory"
)

// TestServers_MockUp holds the tools to the mock-up's request: each schema byte for byte, each
// description word for word except the sentence about me.md becoming a card.
func TestServers_MockUp(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../prompt/testdata/mockup-request.json")
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct{ description, schema string }{}
	for _, tool := range req.Tools {
		if !strings.HasPrefix(tool.Name, "mcp__memory__") && !strings.HasPrefix(tool.Name, "mcp__progress__") {
			continue
		}
		var schema bytes.Buffer
		if err := json.Compact(&schema, tool.InputSchema); err != nil {
			t.Fatal(err)
		}
		description, _, _ := strings.Cut(tool.Description, " On me.md, the owner's own file")
		want[tool.Name] = struct{ description, schema string }{description, schema.String()}
	}

	got := 0
	for _, server := range memory.Servers() {
		for _, tool := range server.Tools {
			got++
			w, ok := want["mcp__"+server.Name+"__"+tool.Name]
			switch {
			case !ok:
				t.Errorf("%s.%s is not in the mock-up", server.Name, tool.Name)
			case tool.Description != w.description:
				t.Errorf("%s.%s description:\n%q\nwant:\n%q", server.Name, tool.Name, tool.Description, w.description)
			case string(tool.InputSchema) != w.schema:
				t.Errorf("%s.%s schema:\n%s\nwant:\n%s", server.Name, tool.Name, tool.InputSchema, w.schema)
			}
		}
	}
	if got != len(want) {
		t.Errorf("%d tools, the mock-up has %d", got, len(want))
	}
}
