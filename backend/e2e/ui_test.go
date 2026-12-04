//go:build ui

package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// TestUI runs each Playwright flow in e2e/ against its own reefd and fake API, scripted here, since
// only Go can script the model (make e2e-ui). Playwright gets the token URL in REEF_URL and runs
// the tests whose title starts with the flow's id. A flow lets a held reply go by fetching
// REEF_RELEASE, once it has seen what it needs, and waits for model call n to begin its reply by
// fetching REEF_ANSWERING?call=n. Every flow but bots.1 first sets the owner's name,
// so the app opens on the bots.
func TestUI(t *testing.T) {
	flows := []struct {
		id      string
		replies func(release chan struct{}) []fakeapi.Reply
	}{
		{"chat.28", func(release chan struct{}) []fakeapi.Reply {
			look := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
			return []fakeapi.Reply{
				{Text: "Let me look in memory first.", Tool: &look},
				{Text: "Morning. Nothing urgent today.", Pause: release},
			}
		}},
		{"chat.12", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Kept."}} }},
		{"chat.26", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Status: http.StatusInternalServerError}, {Text: "Back."}}
		}},
		{"chat.15", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "This goes on and on", Pause: make(chan struct{})}}
		}},
		{"chat.22", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got both lines.", Pause: release}}
		}},
		{"memory.9", func(release chan struct{}) []fakeapi.Reply {
			save := fakeapi.ToolUse{
				ID: "toolu_1", Name: "mcp__memory__remember",
				Input: `{"file":"people.md","line":"Tomas Ruiz leads infra"}`,
			}
			return []fakeapi.Reply{{Tool: &save}, {Text: "Noted.", Pause: release}}
		}},
		{"bots.1", nil},
		{"bots.3", nil},
		{"bots.4", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Scout here."}} }},
		{"bots.6", nil},
		{"bots.8", nil},
		{"bots.9", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Ada here."}, {Text: "Reef here."}}
		}},
		{"bots.10", nil},
		{"bots.11", nil},
		{"bots.13", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Pong from Quill.", Pause: release}}
		}},
		{"bots.15", nil},
		{"bots.16", nil},
		{"bots.18", nil},
		{"bots.19", nil},
		{"bots.20", nil},
		{"setup.1", nil},
		{"setup.2", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "What do you write most?"}}
		}},
	}
	for _, f := range flows {
		t.Run(f.id, func(t *testing.T) {
			release := make(chan struct{})
			var once sync.Once
			rel := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				once.Do(func() { close(release) })
			}))
			t.Cleanup(rel.Close)
			fake := fakeapi.New(t)
			ans := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				n, err := strconv.Atoi(req.URL.Query().Get("call"))
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				select {
				case <-fake.Answering(n):
				case <-req.Context().Done():
				}
			}))
			t.Cleanup(ans.Close)
			// chat.26 needs a wait long enough to see.
			env := map[string][]string{"chat.26": {"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=5s"}}
			r := start(t, t.TempDir(), fake, env[f.id]...)
			if f.replies != nil {
				fake.Queue(f.replies(release)...)
			}
			if f.id != "bots.1" {
				if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
					t.Fatalf("PUT /api/owner: %d", res.StatusCode)
				}
			}

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bun", "x", "playwright", "test", "--grep", " "+regexp.QuoteMeta(f.id)+" ")
			// A hung run is killed; its browsers exit when it does.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			cmd.Dir = "../../e2e"
			cmd.Env = append(os.Environ(), "REEF_URL="+r.url+"/?token="+r.token, "REEF_RELEASE="+rel.URL, "REEF_ANSWERING="+ans.URL)
			cmd.Stdout, cmd.Stderr = testWriter{t}, testWriter{t}
			if err := cmd.Run(); err != nil {
				t.Fatalf("playwright: %v", err)
			}
		})
	}
}
