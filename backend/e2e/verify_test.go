//go:build eval

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
)

// TestVerifyApp is the app the verify skill drives by hand (.claude/skills/verify): reefd with its web
// app, the owner's real claude, a stand-in Slack and GitHub, and one bot that has both and a repo to
// work on. It writes REEF_VERIFY_DIR/app.json once the app is up, and runs until the file "on" there
// is removed. slack.txt there is every call Slack got, with its answer. The set-up repeats some of
// play's: a change to play's file runs every eval again.
func TestVerifyApp(t *testing.T) {
	dir := os.Getenv("REEF_VERIFY_DIR")
	if dir == "" {
		t.Fatal("start it with .claude/skills/verify/scripts/app start")
	}
	on := filepath.Join(dir, "on")
	t.Cleanup(func() { _ = os.Remove(on) }) // the browser ends with it too
	home, config := t.TempDir(), t.TempDir()
	sl := fakeslack.Default(t)
	slack := fakeslack.New(t, fakeslack.Config{Slack: sl})
	_, github := startGitHub(t, home, fakegithub.Config{})
	// A job on a real repo, named by its path, can't push, so it opens no PR either.
	env := append(append(evalEnv(config), slack.Env()...), "GIT_ALLOW_PROTOCOL=file")
	r := start(t, home, nil, append(env, github...)...)
	r.signInSlack(t)
	r.signInGitHub(t)
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Bhanu"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	bot, _ := json.Marshal(map[string]any{
		"name": "Catch-up", "persona": _persona, "model": "sonnet", "effort": "medium", "timezone": "Asia/Kolkata",
		"connections": []string{"github", "github:ci", "github:code", "github:issues", "github:pulls", "slack"}})
	if res := r.patch(t, r.bot, string(bot)); res.StatusCode != http.StatusOK {
		t.Fatalf("set bot: %d", res.StatusCode)
	}
	for file, body := range _seed {
		folder := filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory")
		if file == "me.md" || file == "people.md" {
			folder = filepath.Join(home, "memory")
		}
		writeFile(t, filepath.Join(folder, file), body)
	}
	payments(t, world{r, home, sl, slack, map[string]string{}})

	up, _ := json.Marshal(map[string]string{"url": r.url + "/?token=" + r.token, "home": home})
	writeFile(t, filepath.Join(dir, "app.json"), string(up))
	for end, n := time.Now().Add(2*time.Hour), -1; time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if calls := slack.Calls(); len(calls) != n {
			n = len(calls)
			var out strings.Builder
			for _, c := range calls {
				fmt.Fprintf(&out, "%s %s\n\t%s\n", c.Tool, c.Input, c.Output)
			}
			writeFile(t, filepath.Join(dir, "slack.txt"), out.String())
		}
		if _, err := os.Stat(on); err != nil {
			return
		}
	}
}
