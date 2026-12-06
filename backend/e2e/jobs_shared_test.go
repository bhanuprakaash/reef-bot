//go:build jobs || eval || ui

package e2e

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// Helpers the jobs tests (tag jobs) share with the evals and the UI flows.

// seedRepo saves a repo the way a start with its path would.
func seedRepo(t *testing.T, home, name, path string) {
	t.Helper()
	if _, err := openDB(t, home).Exec("INSERT INTO repos (name, path, created_at) VALUES (?, ?, ?)", name, path, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
}

// jobTools is the job tools among a request's tools, sorted.
func jobTools(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	got := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return !strings.HasPrefix(n, "mcp__jobs__") })
	slices.Sort(got)
	return got
}

var _allJobTools = []string{"mcp__jobs__follow_up", "mcp__jobs__jobs", "mcp__jobs__start", "mcp__jobs__stop"}
