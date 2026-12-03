//go:build ui

package e2e

import (
	"os"
	"os/exec"
	"regexp"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// TestUI runs each Playwright flow in e2e/ against its own reefd and fake API, scripted here, since
// only Go can script the model (make e2e-ui). Playwright gets the token URL in REEF_URL and runs
// the tests whose title starts with the flow's id.
func TestUI(t *testing.T) {
	flows := []struct {
		id    string
		reply func(t *testing.T, r *reefd) fakeapi.Reply
	}{
		{"chat.8", func(t *testing.T, r *reefd) fakeapi.Reply {
			// Held long enough for the browser to see part of the reply, then let go.
			release := make(chan struct{})
			feed := r.watch(t)
			go func() {
				for v := range feed.views {
					if streaming(v) {
						break
					}
				}
				time.Sleep(2 * time.Second)
				close(release)
			}()
			return fakeapi.Reply{Text: "Morning. Nothing urgent today.", Pause: release}
		}},
		{"chat.12", func(*testing.T, *reefd) fakeapi.Reply { return fakeapi.Reply{Text: "Kept."} }},
		{"chat.15", func(*testing.T, *reefd) fakeapi.Reply {
			return fakeapi.Reply{Text: "This goes on and on", Pause: make(chan struct{})}
		}},
	}
	for _, f := range flows {
		t.Run(f.id, func(t *testing.T) {
			fake := fakeapi.New(t)
			r := start(t, t.TempDir(), fake)
			fake.Queue(f.reply(t, r))

			cmd := exec.Command("bun", "x", "playwright", "test", "--grep", " "+regexp.QuoteMeta(f.id)+" ")
			cmd.Dir = "../../e2e"
			cmd.Env = append(os.Environ(), "REEF_URL="+r.url+"/?token="+r.token)
			cmd.Stdout, cmd.Stderr = testWriter{t}, testWriter{t}
			if err := cmd.Run(); err != nil {
				t.Fatalf("playwright: %v", err)
			}
		})
	}
}
