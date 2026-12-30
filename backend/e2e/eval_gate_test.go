package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// _evalRepo is a small repo that scripts/eval-gate can judge: two areas and the tidy, with two cases each.
var _evalRepo = map[string]string{
	"evals/areas": `backend/prompt/core.md *
backend/prompt/setup.md setup
backend/e2e/eval_harness_test.go *
backend/e2e/cards_eval_test.go cards
backend/e2e/setup_eval_test.go setup
backend/e2e/tidy_eval_test.go tidy
`,
	"backend/prompt/core.md":  "Be brief.\n",
	"backend/prompt/setup.md": "Ask one thing.\n",
	"backend/e2e/eval_harness_test.go": `//go:build eval

package e2e

import (
	"testing"

	"reefbot/internal/fakeslack"
)

func TestInArea(t *testing.T) { inArea("x", nil) }

func inArea(area string, scs []scenario) []scenario { return scs }

func TestEval(t *testing.T) { play(t) }

func play(t *testing.T) {}

// onlySetup is a check in the shared file that one case uses.
func onlySetup() bool { return true }
`,
	"backend/e2e/cards_eval_test.go": `package e2e

import "reefbot/internal/fakeslack"

// _day is ahead of any run.
var _day, _dayAfter = "Tuesday", "Wednesday"

var _cardsScenarios = inArea("cards", []scenario{
	{
		name:  "1 Draft, then \"send it\"",
		steps: []step{{say: "Is ravi free?"}},
	},
	{
		name:  "2 Ravi's day",
		slack: ravi,
	},
})

func ravi() string { return day() + fakeslack.ID }

func day() string { return _day }
`,
	"backend/e2e/setup_eval_test.go": `package e2e

var _setupScenarios = inArea("setup", []scenario{
	{
		name: "setup one",
		steps: []step{{say: ` + "`first\nfunc day() {\n`" + `}},
	},
	{
		name:   "setup two",
		checks: onlySetup,
	},
})
`,
	"backend/e2e/tidy_eval_test.go": `package e2e

func TestEvalTidy(t *testing.T) { tidyRun(t) }

func tidyRun(t *testing.T) {}

var _tidyCases = []tidyCase{
	{
		id:    201,
		title: "People merge",
	},
	{
		id:    202,
		title: "Two Sams",
	},
}
`,
}

const (
	_draft    = `TestEval/1 Draft, then "send it"`
	_ravi     = "TestEval/2 Ravi's day"
	_setupOne = "TestEval/setup one"
	_setupTwo = "TestEval/setup two"
	_merge    = "TestEvalTidy/201 People merge"
	_sams     = "TestEvalTidy/202 Two Sams"
)

// evalRepo is _evalRepo as origin/main, every case recorded 3/3.
func evalRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	for name, text := range _evalRepo {
		writeIn(t, repo, name, text)
	}
	src, err := os.ReadFile("../../scripts/eval-gate")
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, repo, "scripts/eval-gate", string(src))
	cases := map[string]any{}
	for line := range strings.Lines(gate(t, repo, true, "hash")) {
		key, hash, _ := strings.Cut(strings.TrimSpace(line), "\t")
		area := map[string]string{_draft: "cards", _ravi: "cards", _setupOne: "setup", _setupTwo: "setup"}[key]
		if area == "" {
			area = "tidy"
		}
		cases[key] = map[string]any{"inputs": hash, "area": area, "tier": "regression", "passed": 3, "runs": 3, "usd_per_run": 0.1}
	}
	baseline, err := json.Marshal(map[string]any{"cases": cases, "exceptions": map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, repo, "evals/baseline.json", string(baseline))
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "main")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	return repo
}

func writeIn(t *testing.T, repo, name, text string) {
	t.Helper()
	path := filepath.Join(repo, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gate runs the repo's scripts/eval-gate, and fails the test unless it passes when pass is set, or
// fails when it is not.
func gate(t *testing.T, repo string, pass bool, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", append([]string{filepath.Join(repo, "scripts", "eval-gate")}, args...)...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if (err == nil) != pass {
		t.Fatalf("eval-gate %v: %v, want pass %v\n%s", args, err, pass, out)
	}
	return string(out)
}

func TestEvalGateTodo(t *testing.T) {
	t.Parallel()
	all := []string{_draft, _ravi, _setupOne, _setupTwo, _merge, _sams}
	for _, tt := range []struct {
		name, file, old, new string
		want                 []string
	}{
		{"nothing", "backend/prompt/core.md", "", "", nil},
		{"one case", "backend/e2e/cards_eval_test.go", "ravi free", "ravi around", []string{_draft}},
		{"a tidy case", "backend/e2e/tidy_eval_test.go", "\"Two Sams\",\n", "\"Two Sams\",\n\t\tmemory: nil,\n", []string{_sams}},
		{"a raw string that looks like code", "backend/e2e/setup_eval_test.go", "func day() {\n", "func day() {}\n", []string{_setupOne}},
		{"a helper's helper", "backend/e2e/cards_eval_test.go", `"Tuesday"`, `"Monday"`, []string{_ravi}},
		{"a shared check one case uses", "backend/e2e/eval_harness_test.go", "return true", "return false", []string{_setupTwo}},
		{"what plays every case", "backend/e2e/eval_harness_test.go", "play(t *testing.T) {}", "play(t *testing.T) { t.Log() }", []string{_draft, _ravi, _setupOne, _setupTwo}},
		{"the bot's prompt", "backend/prompt/core.md", "brief", "short", all},
		{"an area's prompt", "backend/prompt/setup.md", "one", "a", []string{_setupOne, _setupTwo}},
		{"an import a helper uses", "backend/e2e/cards_eval_test.go", "internal/fakeslack", "other/fakeslack", []string{_ravi}},
		{"an import nothing names", "backend/e2e/eval_harness_test.go", "internal/fakeslack", "other/fakeslack", all},
		{"a build tag", "backend/e2e/cards_eval_test.go", "package e2e\n", "//go:build !eval\n\npackage e2e\n", []string{_draft, _ravi}},
		{"what wraps the lists, with a test of its own", "backend/e2e/eval_harness_test.go", "return scs }", "return scs[:1] }", []string{_draft, _ravi, _setupOne, _setupTwo}},
		{"code no case names", "backend/e2e/cards_eval_test.go", "func ravi", "func init2() {}\n\nfunc ravi", []string{_draft, _ravi}},
		{"a list line that is no case", "backend/e2e/cards_eval_test.go", "[]scenario{\n", "[]scenario{\n\t{name: \"3 New\"},\n", []string{_draft, _ravi}},
		{"a comment", "backend/e2e/cards_eval_test.go", "ahead of any run", "ahead", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := evalRepo(t)
			if !strings.Contains(_evalRepo[tt.file], tt.old) {
				t.Fatalf("%s has no %q", tt.file, tt.old)
			}
			writeIn(t, repo, tt.file, strings.Replace(_evalRepo[tt.file], tt.old, tt.new, 1))
			var got []string
			if out := strings.TrimSpace(gate(t, repo, true, "todo")); out != "" {
				got = strings.Split(out, "\n")
			}
			slices.Sort(got)
			want := slices.Sorted(slices.Values(tt.want))
			if !slices.Equal(got, want) {
				t.Errorf("todo %q, want %q", got, want)
			}
			gate(t, repo, len(tt.want) == 0)
		})
	}
}

// A gate that can't tell what changed must not pass.
func TestEvalGateBroken(t *testing.T) {
	t.Parallel()
	file := "backend/e2e/cards_eval_test.go"
	t.Run("two cases with one name", func(t *testing.T) {
		t.Parallel()
		repo := evalRepo(t)
		writeIn(t, repo, file, strings.Replace(_evalRepo[file], "2 Ravi's day", `1 Draft, then \"send it\"`, 1))
		if out := gate(t, repo, false); !strings.Contains(out, "two cases are named "+_draft) {
			t.Errorf("the gate said %q", out)
		}
	})
	for _, tool := range []string{"perl", "comm", "cut", "jq"} {
		t.Run(tool+" fails", func(t *testing.T) {
			t.Parallel()
			repo, bin := evalRepo(t), t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeIn(t, repo, "backend/prompt/core.md", "Be short.\n")
			for _, args := range [][]string{nil, {"todo"}} {
				cmd := exec.CommandContext(t.Context(), "bash", append([]string{"scripts/eval-gate"}, args...)...)
				cmd.Dir, cmd.Env = repo, append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
				if out, err := cmd.CombinedOutput(); err == nil {
					t.Errorf("eval-gate %v passed with a broken %s: %s", args, tool, out)
				}
			}
		})
	}
}

// eval-spend counts a case at what its runs really cost, and only the cases left to run.
func TestEvalSpendAffected(t *testing.T) {
	t.Parallel()
	repo := evalRepo(t)
	src, err := os.ReadFile("../../scripts/eval-spend")
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, repo, "scripts/eval-spend", string(src))
	if err := os.Chmod(filepath.Join(repo, "scripts", "eval-gate"), 0o755); err != nil {
		t.Fatal(err)
	}
	left := func() (string, error) {
		cmd := exec.CommandContext(t.Context(), "bash", "scripts/eval-spend", "left", "affected")
		cmd.Dir, cmd.Env = repo, append(os.Environ(), "EVAL_BRANCH=fix/x", "EVAL_CAP=", "REEF_EVAL_AREAS=")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := left(); err == nil || !strings.Contains(out, "no eval case is left to run") {
		t.Errorf("with nothing to run: %v %q", err, out)
	}
	baseline, err := os.ReadFile(filepath.Join(repo, "evals", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Every case costs $0.10 a run, $0.50 with its coding jobs.
	writeIn(t, repo, "evals/baseline.json", strings.ReplaceAll(string(baseline), `"usd_per_run":0.1`, `"usd_per_run":0.1,"spent_usd_per_run":0.5`))
	gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-a", "-m", "spent")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	file := "backend/e2e/cards_eval_test.go"
	writeIn(t, repo, file, strings.Replace(_evalRepo[file], "ravi free", "ravi around", 1))
	if out, err := left(); err != nil || !strings.Contains(out, "this run is about $1.50") {
		t.Errorf("with one case to run: %v %q, want 3 runs at $0.50", err, out)
	}
}

// A changed case fails the gate until its runs are recorded, and recording it leaves the others alone.
func TestEvalGateRecord(t *testing.T) {
	t.Parallel()
	repo := evalRepo(t)
	file := "backend/e2e/cards_eval_test.go"
	writeIn(t, repo, file, strings.Replace(_evalRepo[file], "ravi free", "ravi around", 1))
	if out := gate(t, repo, false); !strings.Contains(out, _draft+" changed and is not recorded") {
		t.Errorf("the gate said %q", out)
	}
	want := `^(TestEval)$/^(scenarios|tidy_held-out)$/^(1.Draft..then..send.it.)$`
	if got := strings.TrimSpace(gate(t, repo, true, "pattern")); got != want {
		t.Errorf("pattern %s, want %s", got, want)
	}

	run := func(passed string) {
		writeIn(t, repo, ".test-results/eval/inputs", gate(t, repo, true, "hash"))
		writeIn(t, repo, ".test-results/eval/spent.tsv", "TestEval/scenarios/1_Draft,_then_\"send_it\"/1\t0.500000\n"+
			"TestEval/scenarios/1_Draft,_then_\"send_it\"/2\t0.400000\nTestEval/scenarios/1_Draft,_then_\"send_it\"/2\t0.300000\n")
		writeIn(t, repo, ".test-results/eval/TestEval.json", `{"model": "m", "cases": [{"name": "1 Draft, then \"send it\"",
			"area": "cards", "tier": "regression", "passed": `+passed+`, "runs": 3, "usd_per_run": 0.2}]}`)
		gate(t, repo, true, "record")
	}
	run("2")
	if out := gate(t, repo, false); !strings.Contains(out, "below the Regression bar") {
		t.Errorf("the gate said %q", out)
	}
	run("3")
	gate(t, repo, true)
	if got := gate(t, repo, true, "todo"); got != "" {
		t.Errorf("todo after the runs were recorded: %q", got)
	}

	var got struct {
		Cases map[string]struct {
			Passed int     `json:"passed"`
			Runs   int     `json:"runs"`
			Spent  float64 `json:"spent_usd_per_run"`
		} `json:"cases"`
	}
	text, err := os.ReadFile(filepath.Join(repo, "evals", "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	if c := got.Cases[_draft]; c.Passed != 5 || c.Runs != 6 || c.Spent < 0.399 || c.Spent > 0.401 {
		t.Errorf("recorded %+v, want 5 of 6 at $0.40 a run", c)
	}
	if c := got.Cases[_ravi]; c.Passed != 3 || c.Runs != 3 {
		t.Errorf("the other case is %+v, want it untouched", c)
	}
}
