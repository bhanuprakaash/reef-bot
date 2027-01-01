//go:build window && eval

package e2e

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
)

const (
	// In USD at API prices.
	_botBudget    = 1.5
	_testerBudget = "3"
	_testerTime   = 28 * time.Minute
)

// TestTester has an AI use the built app's own window and note what is wrong with it. The bots run
// on the real model, and Slack, GitHub and the repo are stand-ins. It fails only when it can't be set up:
// what the AI notes, in notes.md, is for a person to read. Only .github/workflows/ai-tester.yml runs it.
func TestTester(t *testing.T) {
	out := os.Getenv("REEF_TEST_RESULTS")
	scr := newScreen(t)
	w := newWindow(t, scr, func(*testing.T, *reefd) {})
	sl := fakeslack.Default(t)
	slack := fakeslack.New(t, fakeslack.Config{Slack: sl})
	_, github := startGitHub(t, w.home, fakegithub.Config{})
	faked := w.fake.Env()
	w.env = slices.DeleteFunc(w.env, func(e string) bool { return slices.Contains(faked, e) || strings.HasPrefix(e, "TZ=") })
	w.env = append(append(append(w.env, evalEnv(t.TempDir())...), slack.Env()...), github...)
	w.env = append(w.env, "GIT_ALLOW_PROTOCOL=file")

	w.open(t)
	w.signInSlack(t)
	w.signInGitHub(t)
	// The stand-in Slack's owner is Bhanu, and the window shows the Mac's own time zone.
	if res := request(t, w.client, http.MethodPut, w.url+"/api/owner", `{"name":"Bhanu"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	if res := w.patch(t, w.bot, `{"timezone":"UTC","model":"sonnet","effort":"medium","connections":["github","github:ci","github:code","github:issues","github:pulls","slack"]}`); res.StatusCode != http.StatusOK {
		t.Fatalf("set bot: %d", res.StatusCode)
	}
	// A job's cost is known only once it ends, so a low limit for each keeps the bots near _botBudget.
	if res := request(t, w.client, http.MethodPut, w.url+"/api/coding", `{"jobModel":"sonnet","verifierModel":"opus","codeUSD":1,"exploreUSD":0.5,"researchUSD":0.5,"verifierUSD":0.5}`); res.StatusCode != http.StatusOK {
		t.Fatalf("set job limits: %d", res.StatusCode)
	}
	for file, body := range _seed {
		folder := filepath.Join(w.home, "bots", strconv.FormatInt(w.bot, 10), "memory")
		if file == "me.md" || file == "people.md" {
			folder = filepath.Join(w.home, "memory")
		}
		writeFile(t, filepath.Join(folder, file), body)
	}
	payments(t, world{w.reefd, w.home, sl, slack, map[string]string{}})

	desk, tool := t.TempDir(), t.TempDir()
	script, err := os.ReadFile("testdata/tester/app.mjs")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tool, "app.mjs"), string(script))
	launch := []string{"exec /usr/bin/open -a", quoted(_app)}
	for _, e := range w.env {
		launch = append(launch, "--env", quoted(e))
	}
	writeFile(t, filepath.Join(tool, "launch.sh"), strings.Join(launch, " ")+"\n")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(desk, "app"), fmt.Sprintf("#!/bin/sh\nexport DRIVER=%s LAUNCH=%s APP_BIN=%s OUT=%s DEADLINE=%d STARTED=%d\nexec %s %s \"$@\"\n",
		quoted(scr.driver), quoted(filepath.Join(tool, "launch.sh")), quoted(_app+"/Contents/MacOS/reef-bot"), quoted(out),
		time.Now().Add(_testerTime).UnixMilli(), scr.recording.UnixMilli(), quoted(node), quoted(filepath.Join(tool, "app.mjs"))))
	if err := os.Chmod(filepath.Join(desk, "app"), 0o755); err != nil {
		t.Fatal(err)
	}

	prompt, err := os.ReadFile("testdata/tester/prompt.md")
	if err != nil {
		t.Fatal(err)
	}
	tester := exec.CommandContext(t.Context(), "claude", "-p", string(prompt), "--model", "claude-sonnet-5-6",
		"--max-budget-usd", _testerBudget, "--tools", "Bash,Read", "--allowedTools", "Bash(./app *)",
		"--permission-mode", "dontAsk", "--setting-sources", "", "--strict-mcp-config", "--output-format", "stream-json", "--verbose")
	tester.Env = append(os.Environ(), "CLAUDE_CONFIG_DIR="+t.TempDir())
	tester.Dir = desk
	log, err := os.Create(filepath.Join(out, "tester.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	tester.Stdout, tester.Stderr = log, log
	if err := tester.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- tester.Wait() }()

	db := openDB(t, w.home)
	over := func(why string) {
		writeFile(t, filepath.Join(out, "over"), why+"\n")
		if w.pid = pidOf(t, _app+"/Contents/MacOS/reef-bot"); w.pid != 0 {
			_ = syscall.Kill(w.pid, syscall.SIGTERM)
		}
	}
	var usd, last float64
	failed, killed := 0, false
	for stop, done := time.Now().Add(_testerTime+3*time.Minute), false; !done; {
		select {
		case err := <-ended:
			said, _ := os.ReadFile(log.Name())
			if err != nil && !killed && !strings.Contains(string(said), "error_max_budget_usd") {
				t.Errorf("the tester ended early: %v", err)
			}
			done = true
		case <-time.After(3 * time.Second):
			var now float64
			if err := db.QueryRow(`SELECT (SELECT COALESCE(sum(usd), 0) FROM runs) + (SELECT COALESCE(sum(usd + verifier_usd), 0) FROM jobs)`).Scan(&now); err != nil {
				if failed++; failed == 5 {
					t.Errorf("can't read what the bots spent: %v", err)
					over("what the bots spent can't be read")
				}
			} else {
				// A deleted bot takes its rows along, so only what is added counts.
				usd, last, failed = usd+max(0, now-last), now, 0
			}
			if _, err := os.Stat(filepath.Join(out, "over")); usd > _botBudget && err != nil {
				over(fmt.Sprintf("the bots spent $%.2f", usd))
			}
			if time.Now().After(stop) {
				over("out of time")
				killed = true
				_ = tester.Process.Kill()
			}
		}
	}
	t.Logf("the bots spent $%.2f", usd)
	w.pid = pidOf(t, _app+"/Contents/MacOS/reef-bot")
	if err := os.CopyFS(filepath.Join(out, "shots"), os.DirFS(filepath.Join(desk, "shots"))); err != nil {
		t.Error(err)
	}
	var calls strings.Builder
	for _, c := range slack.Calls() {
		fmt.Fprintf(&calls, "%s %s\n\t%s\n", c.Tool, c.Input, c.Output)
	}
	writeFile(t, filepath.Join(out, "slack.txt"), calls.String())
	if _, err := db.Exec("VACUUM INTO ?", filepath.Join(out, "reef.db")); err != nil {
		t.Error(err)
	}
}

// quoted is s as one word of a shell command.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
