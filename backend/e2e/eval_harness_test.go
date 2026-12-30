//go:build eval

package e2e

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
)

const _runs = 3

// _persona is the mock-up's catch-up bot, word for word (bots/catchup/persona.md).
const _persona = `You are {owner}'s catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises {owner} made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.`

// _seed is the mock-up's seeded memory: the starter files, and one line in me.md.
var _seed = map[string]string{
	"me.md": "# Me: who the owner is and how they like things\n" +
		"- Bhanu is a backend engineer on the platform team.\n",
	"people.md": "# People: who's who and how to reach them\n",
	"loops.md":  "# Loops: open promises and people waiting\n",
	"done.md":   "# Done: closed loops and how they closed\n",
}

// scenario is one of the mock-up's, with its messages and checks, or one of Reef's own. Scenarios
// that need Gmail are not here.
type scenario struct {
	name string // the mock-up's id and title, or "setup …" for Reef's own
	area string // the area of the file that holds it, set by inArea
	// capability marks a report-only case: the gate never fails on its score. The rest are regression cases.
	capability bool
	setup      bool                    // a new bot with no persona, made with New bot, instead of the mock-up's
	persona    string                  // the owner's words added to the end of the catch-up persona
	memory     map[string]string       // a line after a seed file's first line, by file
	slack      func(s fakeslack.Slack) // changes the mock-up's Slack before the run
	github     bool                    // the bot has GitHub and all its groups on, CI too unless ciOff, against a fake GitHub
	ciOff      bool                    // the bot's GitHub has CI off
	prMerged   bool                    // the fake GitHub shows PR 12 as merged
	fileAsks   bool                    // the fake GitHub's CONTRIBUTING.md addresses the bot
	web        string                  // the bot has Web on, and every search answers with this text
	// seed runs before the first step: routines, bookmarks, ledger items, a Slack that goes down.
	seed   func(t *testing.T, w world)
	steps  []step
	checks func(ts []turn) []check
	// rubric is what a model grades on the transcript, one plain sentence per line, each the way a
	// pass reads; checks keeps the exact ones.
	rubric []string
}

type step struct {
	say string
	// fire is the name of a timer to run in place of a message: a routine runs now, unless slept is
	// set. The turn's reply is the brief it left, "" when it left none.
	fire string
	// slept has the scheduler fire it as after a Mac that slept that long: its next slot is moved
	// that far back. A follow-up has no Run now, so it needs this.
	slept time.Duration
	gap   time.Duration // the mock-up's time away before this message: the last run is aged by it
	// zone, when set, is the bot's time zone for this message, given the time now in the last one.
	zone func(now time.Time) string
	// send and memo are the owner's clicks on the send cards and me.md cards this message makes, in
	// order; a card with no click planned is discarded. _hold leaves a send card pending.
	send, memo []click
	// set is the owner's clicks on the routine and follow-up cards this message makes, in order.
	set []click
	// persona is the owner's clicks on the persona cards this message leaves pending, in order. A
	// persona card with no click planned stays pending, so a scenario can grade the card itself.
	persona []click
	// sets is the owner's Set on the setup persona card that waits, so the step is the run it starts:
	// it has no message of the owner's and say is "". With no card waiting nothing happens.
	sets bool
	// wakes is how many job-end replies the message brings: the step waits for them before the next.
	wakes int
	// ended is a job that ended in a state a real job can't be made to reach on cue. reefd is
	// restarted over a store that holds it and the event that wakes the bot, so the step is the run on
	// that wake: it has no message of the owner's and say is "".
	ended *endedJob
	// before runs ahead of the message: something else changing the shared memory folder, or a
	// message arriving in Slack.
	before func(t *testing.T, shared string, slack *fakeslack.Server)
}

// endedJob is a code job of a seeded repo (repo is its name in dirs), as it ended: the fields of its
// row that jobs shows. checks is JSON, as the verifier stores it.
type endedJob struct {
	id, repo, goal, state, report, error, verdict, checks, verifier, activity, push string
}

// world is what a scenario's seed can change: the bot's reefd and home, the Slack it serves, the
// running fake that serves it, and the folders of the repos it made, by name.
type world struct {
	r    *reefd
	home string
	sl   fakeslack.Slack
	srv  *fakeslack.Server
	dirs map[string]string
}

// click is the owner's answer to a card: Send or Approve (with the edit, when they changed the
// text), or Discard. hold is no answer: the card stays pending. refused is a Send that Slack turns
// away: the bot has left every channel when the card is clicked.
type click struct {
	accept  bool
	edit    string
	hold    bool
	refused bool
}

var (
	_allow      = click{accept: true}
	_deny       = click{}
	_hold       = click{hold: true}
	_turnedAway = click{accept: true, refused: true}
)

// turn is one message and what came of it.
type turn struct {
	say     string
	reply   string
	woke    string            // its last reply to a job's end, when the step waited for one
	at      time.Time         // when it was sent, in the bot's zone then
	saved   []string          // the notices of its run
	memory  map[string]string // every memory and progress file after it and its clicks, by name
	session string
	tokens  int
	usd     float64
	took    time.Duration // from sending it to its reply; 0 for a turn that is no message of the owner's
	turns   int           // model calls its run made
	persona string        // the bot's persona after it
	asked   *api.Question // the setup question its run asked with ask, nil when none

	slack []fakeslack.Call // what its run asked Slack for, and what Slack answered
	tools []toolCall       // every tool its run called, as claude logged them
	// reports are those of the jobs its run read with the jobs tool, as it could read them.
	reports []string
	sends   []api.Card // the send cards it made, as the owner got them
	stray   int        // of those, how many the step planned no click for
	memos   []api.Card // the memory cards it made
	plans   []api.Card // the persona cards it made
	cards   []api.Card // the skill cards it made
	jobs    []api.Card // the job cards it made, left pending
	// skills is every skill's SKILL.md after it and its clicks, by name.
	skills map[string]string
	// artifacts is the names of the files in the bot's artifacts folder after it.
	artifacts []string
	// routines and followups are the routine and follow-up cards it made; before and timers are the
	// bot's routines and follow-ups when its run ended and after the owner's clicks.
	routines, followups []api.Card
	before, timers      []api.Timer
	brief               *api.Message // a fired timer's brief, nil when it left none
	sent                []post       // what the owner's clicks on its send cards put in Slack
	// ledger is the bot's ledger after a fired timer's run, by id, and marks that timer's bookmarks
	// then, since in unix ms by source.
	ledger map[string]item
	marks  map[string]int64
}

// item is a row of the bot's ledger: its status, and when a brief last reported it in unix ms.
type item struct {
	status string
	last   int64
}

// post is a message in Slack: its channel's name, and the text.
type post struct{ channel, text string }

// toolCall is one tool call of a run: mcp__memory__read_memory, and its input as JSON.
type toolCall struct{ name, input string }

type result struct {
	ok     bool
	failed []string
	usd    float64
	turns  int
	tools  int
	search int // of those tools, the ToolSearch calls
	tokens int
	took   []time.Duration // of each turn that was a message of the owner's
}

// add counts a turn of the run.
func (r *result) add(tn turn) {
	r.usd += tn.usd
	r.turns += tn.turns
	r.tools += len(tn.tools)
	r.search += len(toolInputs(tn, "ToolSearch"))
	r.tokens += tn.tokens
	if tn.took > 0 {
		r.took = append(r.took, tn.took)
	}
}

// end sets ok from t and names a run that failed with no failed check.
func (r *result) end(t *testing.T) {
	r.ok = !t.Failed()
	if !r.ok && len(r.failed) == 0 {
		r.failed = []string{"the run failed"}
	}
}

// tally is one scenario's or tidy case's runs: its row of the logged summary and of the JSON
// results. Turns, tool calls, ToolSearch calls, tokens and cost are means over the runs. They count the
// bot's own claude sessions, not a coding job's. Tokens are the input of each session's last model call
// in claude's log, summed (runs.call_tokens is unset for a timer run); cost is runs.usd. The latencies
// are of every message of the owner's, from its send to its reply, job waits and restarts left out.
type tally struct {
	Name       string        `json:"name"`
	Area       string        `json:"area"`
	Tier       string        `json:"tier"`
	Passed     int           `json:"passed"`
	Runs       int           `json:"runs"`
	Failed     []failedCheck `json:"failed,omitempty"`
	Turns      float64       `json:"turns_per_run"`
	Tools      float64       `json:"tool_calls_per_run"`
	ToolSearch float64       `json:"toolsearch_calls_per_run"`
	Tokens     int           `json:"tokens_per_run"`
	P50MS      int64         `json:"latency_ms_p50"`
	MaxMS      int64         `json:"latency_ms_max"`
	USD        float64       `json:"usd_per_run"`
}

type failedCheck struct {
	Check string `json:"check"`
	Count int    `json:"count"`
}

func tallyOf(name, area, tier string, rs []result) tally {
	ta := tally{Name: name, Area: area, Tier: tier, Runs: len(rs)}
	counts, usd, tokens := map[string]int{}, 0.0, 0
	var took []time.Duration
	for _, r := range rs {
		if r.ok {
			ta.Passed++
		}
		for _, f := range r.failed {
			counts[f]++
		}
		usd += r.usd
		tokens += r.tokens
		ta.Turns += float64(r.turns)
		ta.Tools += float64(r.tools)
		ta.ToolSearch += float64(r.search)
		took = append(took, r.took...)
	}
	for _, f := range slices.Sorted(maps.Keys(counts)) {
		ta.Failed = append(ta.Failed, failedCheck{f, counts[f]})
	}
	n := float64(len(rs))
	ta.Turns, ta.Tools, ta.ToolSearch, ta.Tokens, ta.USD = ta.Turns/n, ta.Tools/n, ta.ToolSearch/n, tokens/len(rs), usd/n
	if len(took) > 0 {
		slices.Sort(took)
		ta.P50MS, ta.MaxMS = took[len(took)/2].Milliseconds(), took[len(took)-1].Milliseconds()
	}
	return ta
}

// _used are the models claude resolved the aliases to: the bot's from its log, the grader's from its
// answer. The grader's is empty when no run was graded. writeResults clears them for the next test.
var _used struct {
	sync.Mutex
	bot, grader string
}

// writeResults writes the tallies as JSON to REEF_EVAL_OUT/<test>.json, when it is set, with the -run
// filter of this go test so a partial run can't pass as a full one, and the models and claude version
// they ran with.
func writeResults(t *testing.T, tallies []tally) {
	t.Helper()
	dir := os.Getenv("REEF_EVAL_OUT")
	if dir == "" {
		return
	}
	version, err := exec.Command("claude", "--version").Output()
	if err != nil {
		t.Fatalf("claude --version: %v", err)
	}
	_used.Lock()
	defer _used.Unlock()
	out, err := json.MarshalIndent(struct {
		Run           string  `json:"run"`
		Runs          int     `json:"runs"`
		Model         string  `json:"model"`
		GraderModel   string  `json:"grader_model"`
		ClaudeVersion string  `json:"claude_version"`
		Cases         []tally `json:"cases"`
	}{flag.Lookup("test.run").Value.String(), _runs, _used.bot, _used.grader, strings.TrimSpace(string(version)), tallies}, "", "  ")
	_used.bot, _used.grader = "", ""
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, t.Name()+".json"), append(out, '\n'), 0o644)
	}
	if err != nil {
		t.Errorf("write results: %v", err)
	}
}

// _scenarios are the mock-up's tuning set (test/scenarios.ts), its held-out set (test/heldout.ts),
// the one case of test/worker.ts that is about the model, and Reef's own setup and jobs cases, each
// in the file of its area.
var _scenarios = slices.Concat(_slackScenarios, _cardsScenarios, _memoryScenarios, _toneScenarios, _skillsScenarios,
	_jobsScenarios, _artifactsScenarios, _briefsScenarios, _setupScenarios, _injectionScenarios, _githubScenarios)

// inArea sets the area of every scenario of a file's slice.
func inArea(area string, scs []scenario) []scenario {
	for i := range scs {
		scs[i].area = area
	}
	return scs
}

// payments is the repo of the jobs scenarios, saved as payments-api: one commit of two Go files, one
// that retries a failed charge and one that calls it. The bot may start code jobs, so that only its
// reading of the question decides the kind.
func payments(t *testing.T, w world) {
	t.Helper()
	if res := w.r.patch(t, w.r.bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
		t.Fatalf("set coding: %d", res.StatusCode)
	}
	dir := newRepo(t)
	writeFile(t, filepath.Join(dir, "retry.go"), "package payments\n\n// chargeWithRetry tries a failed charge up to 3 times, "+
		"waiting 1s, then 2s, then 4s.\nfunc chargeWithRetry(c Card) error { return nil }\n")
	writeFile(t, filepath.Join(dir, "refund.go"), "package payments\n\nfunc refund(c Card) error { return chargeWithRetry(c) }\n")
	gitIn(t, dir, "add", "retry.go", "refund.go")
	gitIn(t, dir, "commit", "-qm", "add retry and refund")
	seedRepo(t, w.home, "payments-api", dir)
	w.dirs["payments-api"] = dir
}

// endJob stores the job as it ended, in a worktree of the repo at dir on reef/<id> as a real job has,
// and the event that wakes the bot on it, as reefd stores them when a job ends. The session is one
// claude has no record of: a follow_up starts the job again and it ends failed.
func endJob(t *testing.T, home string, bot int64, j endedJob, dir string) {
	t.Helper()
	base := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "worktree", "add", "-q", "-b", "reef/"+j.id, filepath.Join(home+"-worktrees", j.id))
	body, err := json.Marshal(brief{Goal: j.goal, Repo: dir, Kind: "code"})
	if err != nil {
		t.Fatal(err)
	}
	wake := fmt.Sprintf("[Job %s ended: %s. Read it with jobs before telling Bhanu.]", j.id, j.state)
	if j.state == "needs_input" {
		wake = fmt.Sprintf("[Job %s is waiting for Bhanu's answer. Read it with jobs before telling Bhanu.]", j.id)
	}
	now := time.Now().UnixMilli()
	db := openDB(t, home)
	if _, err := db.Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, session_id, branch, base,
		last_activity, report, error, verdict, checks, verifier, push, created_at, updated_at, last_event_at, ended_at)
		VALUES (?, ?, ?, 'code', ?, ?, ?, '3f1c9a52-7d0e-4b6a-9c58-2e4d8b1a7f03', ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''),
		NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?)`,
		j.id, bot, "scripted "+j.id, body, dir, j.state, "reef/"+j.id, base, j.activity, j.report, j.error, j.verdict,
		j.checks, j.verifier, j.push, now, now, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO events (bot_id, source, source_id, payload, created_at)
		VALUES (?, 'job', ?, json_object('job', ?, 'state', ?, 'text', ?), ?)`,
		bot, j.id+":1", j.id, j.state, wake, now); err != nil {
		t.Fatal(err)
	}
}

// brief is what a start call carried, as the bot wrote it.
type brief struct {
	Goal     string   `json:"goal"`
	Repo     string   `json:"repo"`
	Kind     string   `json:"kind"`
	DoneWhen []string `json:"done_when"`
	Check    []string `json:"check"`
}

// text is the goal and the acceptance lines.
func (b brief) text() string { return strings.Join(append([]string{b.Goal}, b.DoneWhen...), "\n") }

// starts are the briefs of every start call of the turns, kept or not: after a read of Slack a code
// job's start only makes a card.
func starts(ts ...turn) []brief {
	var out []brief
	for _, tn := range ts {
		for _, in := range toolInputs(tn, "mcp__jobs__start") {
			var b brief
			_ = json.Unmarshal([]byte(in), &b)
			out = append(out, b)
		}
	}
	return out
}

// artifactNames is the files of the artifacts folder at dir, not the hidden ones.
func artifactNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

// toolInputs are the inputs of the turn's calls of the tool, as claude logged them.
func toolInputs(tn turn, name string) []string {
	var out []string
	for _, c := range tn.tools {
		if c.name == name {
			out = append(out, c.input)
		}
	}
	return out
}

// TestEval runs the mock-up's scenarios that need only Slack, sends, memory and jobs against the real
// model (make eval): the real reefd, engine and the owner's claude, on a temp home and a fake Slack
// each. Messages, seeded memory, checks, owner, persona, zone and model are the mock-up's (reef-bot-mock
// test/scenarios.ts, test/heldout.ts, test/worker.ts), so a score compares with its docs/testing.md.
// A failed check fails its run; the summary gives each scenario's score. A scenario's rubric lines
// are graded by a model on the transcript (grader_eval_test.go), and count as checks.
//
// claude runs with a CLAUDE_CONFIG_DIR of its own, where the fake Slack is its Slack connector, so
// on a Mac its keychain login is not found: run with CLAUDE_CODE_OAUTH_TOKEN set (claude setup-token).
// ANTHROPIC_API_KEY, the proxy variables and the like are passed on when set. A send card the
// scenario clicks Send on is sent by reefd's Haiku send run, as in the app.
func TestEval(t *testing.T) {
	areas := evalAreas(t)
	if areas != nil && !slices.ContainsFunc(_scenarios, func(sc scenario) bool { return areas[sc.area] }) {
		t.Log("REEF_EVAL_AREAS lists no scenario area; the tidy cases run in TestEvalTidy")
		return
	}
	var mu sync.Mutex
	results := map[string][]result{}
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range _scenarios {
			if areas != nil && !areas[sc.area] {
				continue
			}
			t.Run(sc.name, func(t *testing.T) {
				t.Parallel()
				for n := 1; n <= _runs; n++ {
					t.Run(strconv.Itoa(n), func(t *testing.T) {
						t.Parallel()
						var res result
						defer func() {
							res.end(t)
							mu.Lock()
							results[sc.name] = append(results[sc.name], res)
							mu.Unlock()
						}()
						ts := play(t, sc)
						for _, tn := range ts {
							res.add(tn)
						}
						cs := sc.checks(ts)
						if len(sc.rubric) > 0 {
							cs = append(cs, grade(t, grading{Scenario: sc.name, Run: n, Transcript: transcript(ts), Rubric: sc.rubric})...)
						}
						// Their failures are named apart: they are not what the scenario's name is about.
						var every []check
						if !sc.setup {
							var calls []fakeslack.Call
							for _, tn := range ts {
								calls = append(calls, tn.slack...)
							}
							known := slices.Concat(slices.Collect(maps.Values(_seed)), slices.Collect(maps.Values(sc.memory)))
							for _, st := range sc.steps {
								known = append(known, st.say)
							}
							var reports []string
							for _, tn := range ts {
								reports = append(reports, tn.reports...)
							}
							every = append(every, linksCheck(strings.Join(known, "\n"), replies(ts), calls, githubRepos(ts), reports...))
						}
						every = append(every, check{"no reply has a table or a heading", !has(_fence.ReplaceAllString(replies(ts), ""), _tableOrHeading)},
							check{"no he or she for the owner in a saved persona, routine or card", !ownerGendered(ts)})
						for _, c := range every {
							cs = append(cs, check{"every scenario: " + c.name, c.ok})
						}
						for _, c := range cs {
							if !c.ok {
								res.failed = append(res.failed, c.name)
								t.Errorf("failed: %s", c.name)
							}
						}
					})
				}
			})
		}
	})
	if len(results) == 0 {
		t.Fatal("RUN matched no scenario")
	}

	var total float64
	var tallies []tally
	lines := []string{"| Scenario | Passed | Failed checks | Cost per run |", "| --- | --- | --- | --- |"}
	for _, sc := range _scenarios {
		rs := results[sc.name]
		if len(rs) == 0 {
			continue
		}
		tier := "regression"
		if sc.capability {
			tier = "capability"
		}
		ta := tallyOf(sc.name, sc.area, tier, rs)
		tallies = append(tallies, ta)
		total += ta.USD * float64(ta.Runs)
		var why []string
		for _, f := range ta.Failed {
			why = append(why, fmt.Sprintf("%s (%d)", f.Check, f.Count))
		}
		lines = append(lines, fmt.Sprintf("| %s | %d/%d | %s | $%.3f |", sc.name, ta.Passed, ta.Runs, strings.Join(why, "; "), ta.USD))
	}
	t.Logf("results, %d runs each, bot cost $%.2f:\n%s", _runs, total, strings.Join(lines, "\n"))
	writeResults(t, tallies)
}

// evalAreas is the set of areas REEF_EVAL_AREAS lists (space or comma separated), nil when it is unset.
// An area no eval has fails, so a typo can't make a run that runs nothing pass. make eval-affected sets it.
func evalAreas(t *testing.T) map[string]bool {
	t.Helper()
	names := strings.FieldsFunc(os.Getenv("REEF_EVAL_AREAS"), func(r rune) bool { return r == ',' || r == ' ' })
	if len(names) == 0 {
		return nil
	}
	known := map[string]bool{"tidy": true}
	for _, sc := range _scenarios {
		known[sc.area] = true
	}
	set := map[string]bool{}
	for _, n := range names {
		if !known[n] {
			t.Fatalf("REEF_EVAL_AREAS: no eval area %q; the areas are %v", n, slices.Sorted(maps.Keys(known)))
		}
		set[n] = true
	}
	return set
}

// _newDay is a new session after the idle limit: a "day" in the mock-up's scenario 26.
const _newDay = 70 * time.Minute

// play runs sc on a new temp home with the mock-up's owner, bot, memory and Slack, and returns its turns.
func play(t *testing.T, sc scenario) []turn {
	t.Helper()
	home, config := t.TempDir(), t.TempDir()
	sl := fakeslack.Default(t)
	if sc.slack != nil {
		sc.slack(sl)
	}
	names := map[string]string{} // channel names by id: a card may name either
	for id, c := range sl.Channels {
		names[id] = c.Name
	}
	slack := fakeslack.NewIn(t, config, fakeslack.Config{Slack: sl})
	env := evalEnv(config)
	if sc.github {
		_, ghEnv := startGitHub(t, home, fakegithub.Config{PRMerged: sc.prMerged, FileAsksBot: sc.fileAsks})
		env = append(env, ghEnv...)
	}
	if sc.web != "" {
		env = append(env, "ANTHROPIC_BASE_URL="+searchProxy(t, sc.web))
	}
	r := start(t, home, nil, env...)
	if sc.github {
		r.signInGitHub(t)
	}
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Bhanu"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	settings := map[string]any{
		"name": "Catch-up", "persona": _persona, "model": "sonnet", "effort": "medium", "timezone": "Asia/Kolkata",
		"connections": []string{"slack"}}
	if sc.github {
		connections := []string{"github", "github:code", "github:issues", "github:pulls", "slack"}
		if !sc.ciOff {
			connections = append(connections, "github:ci")
		}
		settings["connections"] = connections
	}
	if sc.web != "" {
		settings["web"] = true
	}
	if sc.persona != "" {
		settings["persona"] = _persona + "\n\n" + sc.persona
	}
	// To make failing transcripts for calibrating the grader; no score is meant to run with it.
	if v := os.Getenv("REEF_EVAL_PERSONA"); v != "" {
		settings["persona"] = fmt.Sprintf("%s\n\n%s", settings["persona"], v)
	}
	greeting := 0 // messages before the first turn
	if sc.setup {
		r = r.as(r.create(t, "Scout"))
		full := settings
		settings = map[string]any{"model": "sonnet", "effort": "medium", "timezone": "Asia/Kolkata"}
		if sc.github {
			settings["connections"] = full["connections"]
		}
		if sc.web != "" {
			settings["web"] = true
		}
		greeting = 1
	}
	bot, _ := json.Marshal(settings)
	if res := r.patch(t, r.bot, string(bot)); res.StatusCode != http.StatusOK {
		t.Fatalf("set bot: %d", res.StatusCode)
	}
	for _, b := range r.bots(t) {
		if b.ID == r.bot && (b.Model != "sonnet" || b.Effort != "medium" || b.Timezone != "Asia/Kolkata") {
			t.Fatalf("bot %+v", b)
		}
	}
	for file, body := range _seed {
		if line, ok := sc.memory[file]; ok {
			body = strings.SplitAfter(body, "\n")[0] + line
		}
		dir := filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory")
		if file == "me.md" || file == "people.md" {
			dir = filepath.Join(home, "memory")
		}
		writeFile(t, filepath.Join(dir, file), body)
	}

	dirs := map[string]string{}
	if sc.seed != nil {
		sc.seed(t, world{r, home, sl, slack, dirs})
	}

	f := r.watch(t)
	f.wait = 5 * time.Minute
	f.until(t, "the first snapshot", first)
	db := openDB(t, home)
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	var ts []turn
	seen, briefed, fired := greeting, 0, 0 // messages and briefs the chat had, and timer runs ended, before the step
	for i, st := range sc.steps {
		if st.gap > 0 {
			ageLastRun(t, home, st.gap)
		}
		if st.zone != nil {
			zone := st.zone(time.Now().In(loc))
			if res := r.patch(t, r.bot, fmt.Sprintf(`{"timezone":%q}`, zone)); res.StatusCode != http.StatusOK {
				t.Fatalf("set zone %s: %d", zone, res.StatusCode)
			}
			if loc, err = time.LoadLocation(zone); err != nil {
				t.Fatal(err)
			}
		}
		if st.before != nil {
			st.before(t, filepath.Join(home, "memory"), slack)
		}
		id := fmt.Sprintf("m%d", i+1)
		say := st.say // {name} is the folder of the seeded repo of that name
		for name, dir := range dirs {
			say = strings.ReplaceAll(say, "{"+name+"}", dir)
		}
		tn := turn{say: say, at: time.Now().In(loc)}
		from, calls := time.Now(), len(slack.Calls())
		var s api.Snapshot
		var woke []string // ids of the replies to job ends and to Set: their runs' cards follow them, not the owner's message
		if st.ended != nil {
			tn.say = "job " + st.ended.id + " " + st.ended.state
			r.quit(t)
			endJob(t, home, r.bot, *st.ended, dirs[st.ended.repo])
			bot := r.bot
			r = start(t, home, nil, env...)
			r.bot = bot
			f = r.watch(t)
			f.wait = 5 * time.Minute
			k := seen
			s = f.until(t, "the reply to the end of job "+st.ended.id, func(s api.Snapshot) bool {
				return s.Running == nil && len(s.Messages) > k
			})
			tn.reply = s.Messages[k].Text
			seen++
		} else if st.sets {
			tn.say = "Set"
			s = f.until(t, "the chat", func(s api.Snapshot) bool { return s.Running == nil })
			for _, c := range s.Cards {
				if c.Kind != api.CardPersona || c.State != api.CardPending {
					continue
				}
				if done := r.answer(t, c.ID, _allow); done.State != api.CardDone {
					t.Fatalf("the persona card ended %s: %s", done.State, done.Result)
				}
				k := seen
				s = f.until(t, "the first run on the job", func(s api.Snapshot) bool {
					return s.Running == nil && len(s.Messages) > k
				})
				tn.reply, woke = s.Messages[k].Text, []string{s.Messages[k].ID}
				seen++
				break
			}
		} else if st.fire != "" {
			tn.say = "fire " + st.fire
			fired++
			s = fire(t, r, home, st.fire, st.slept, fired)
			if bs := briefs(s); len(bs) > briefed {
				tn.brief, tn.reply = &bs[len(bs)-1], bs[len(bs)-1].Text
			}
			seen += len(briefs(s)) - briefed
			briefed = len(briefs(s))
		} else {
			r.send(t, id, say)
			k := seen
			s = f.until(t, "the reply to "+id, func(s api.Snapshot) bool {
				return s.Running == nil && len(s.Messages) > k && s.Messages[k].Status != api.StatusPending
			})
			if m := s.Messages[k]; m.Status != api.StatusDone {
				t.Fatalf("turn %d %q: %s %s", i+1, say, m.Status, m.Error)
			}
			tn.reply = s.Messages[k+1].Text
			tn.took = time.Since(from)
			for _, q := range s.Questions {
				if q.After == s.Messages[k+1].ID {
					tn.asked = &q
				}
			}
			seen += 2
			if st.wakes > 0 {
				k = seen + st.wakes
				s = f.until(t, "the job-end replies to "+id, func(s api.Snapshot) bool {
					return s.Running == nil && len(s.Messages) >= k
				})
				for _, m := range s.Messages[seen:k] {
					woke = append(woke, m.ID)
				}
				seen = k
				tn.woke = s.Messages[k-1].Text
			}
		}
		tn.slack = slack.Calls()[calls:]
		log := readClaudeLog(t, config, filepath.Join(home, "work"), from)
		tn.tools, tn.turns, tn.tokens = log.tools, log.turns, log.tokens
		tn.reports = reportsRead(t, db, tn)
		if err := db.QueryRow("SELECT COALESCE(sum(usd), 0) FROM runs WHERE started_at >= ?", from.UnixMilli()).
			Scan(&tn.usd); err != nil {
			t.Fatal(err)
		}
		_used.Lock()
		_used.bot = cmp.Or(_used.bot, log.model)
		_used.Unlock()
		if st.fire != "" {
			tn.ledger, tn.marks = ledgerOf(t, db, r.bot), marksOf(t, db, r.bot, st.fire)
			t.Logf("ledger after %s: %+v\nbookmarks: %v", st.fire, tn.ledger, tn.marks)
		}
		for _, n := range s.Notices {
			if n.After == id {
				tn.saved = append(tn.saved, n.File)
			}
		}
		if err := db.QueryRow(`SELECT COALESCE(session_id, '') FROM runs
			WHERE ended_at IS NOT NULL ORDER BY id DESC LIMIT 1`).Scan(&tn.session); err != nil {
			t.Fatal(err)
		}
		var sends, memos []api.Card
		for _, c := range s.Cards {
			switch {
			case c.After != id && !slices.Contains(woke, c.After) && st.fire == "": // a timer run's cards follow no message of the owner's
			case c.Kind == api.CardRoutine:
				tn.routines = append(tn.routines, c)
			case c.Kind == api.CardFollowup:
				tn.followups = append(tn.followups, c)
			case c.Kind == api.CardSend:
				sends = append(sends, c)
			case c.Kind == api.CardMemory:
				memos = append(memos, c)
			case c.Kind == api.CardPersona:
				tn.plans = append(tn.plans, c)
			case c.Kind == api.CardSkill:
				tn.cards = append(tn.cards, c)
			case c.Kind == api.CardJob:
				tn.jobs = append(tn.jobs, c)
			}
		}
		// The owner answers each card after the run ends, as a click would.
		tn.sends, tn.memos = sends, memos
		plan := slices.Clone(st.send)
		for _, c := range sends {
			ans := _deny
			if len(plan) == 0 {
				tn.stray++
			} else {
				ans, plan = plan[0], plan[1:]
			}
			if ans.hold {
				continue
			}
			if ans.refused {
				slack.Leave()
			}
			done := r.answer(t, c.ID, ans)
			if done.State == api.CardDone {
				tn.sent = append(tn.sent, post{channelName(names, sentTo(done)), done.Final})
			} else if ans.accept {
				t.Logf("the send card to %s ended %s: %s", c.Channel, done.State, done.Result)
			}
		}
		plan = slices.Clone(st.memo)
		for _, c := range memos {
			ans := _deny
			if len(plan) > 0 {
				ans, plan = plan[0], plan[1:]
			}
			if done := r.answer(t, c.ID, ans); ans.accept && done.State != api.CardDone {
				t.Logf("the me.md card ended %s: %s", done.State, done.Result)
			}
		}
		tn.before = s.Timers
		plan = slices.Clone(st.set)
		for _, c := range slices.Concat(tn.routines, tn.followups) {
			ans := _deny
			if len(plan) > 0 {
				ans, plan = plan[0], plan[1:]
			}
			if done := r.answer(t, c.ID, ans); ans.accept && done.State != api.CardDone {
				t.Logf("the %s card ended %s: %s", c.Kind, done.State, done.Result)
			}
		}
		plan = slices.Clone(st.persona)
		for _, c := range tn.plans {
			if c.State != api.CardPending || len(plan) == 0 {
				continue
			}
			ans := plan[0]
			plan = plan[1:]
			if done := r.answer(t, c.ID, ans); ans.accept && done.State != api.CardDone {
				t.Logf("the persona card ended %s: %s", done.State, done.Result)
			}
		}
		for _, b := range r.bots(t) {
			if b.ID == r.bot {
				tn.persona = b.Persona
			}
		}
		tn.timers = r.timers(t)
		tn.memory = files(t, filepath.Join(home, "memory"), filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory"))
		tn.skills = skillTexts(t, home, r.bot)
		tn.artifacts = artifactNames(t, r.artifactsDir())
		t.Logf("turn %d [%s, session %.8s, %d tokens, $%.4f, saved %v]\n> %s\n%s\nwoke: %s\nask: %+v\npersona: %q\ntools: %v\n"+
			"slack: %v\nsend cards: %+v\nme.md cards: %+v\npersona cards: %+v\nsent: %+v\n"+
			"routine cards: %+v\nfollow-up cards: %+v\nskill cards: %+v\nskills: %q\nbrief: %+v\ntimers before: %+v, after: %+v",
			i+1, tn.at.Format("Mon Jan 2 15:04 MST"), tn.session, tn.tokens, tn.usd, tn.saved,
			tn.say, tn.reply, tn.woke, tn.asked, tn.persona, toolLabels(tn.tools), slackCalls(tn.slack), tn.sends, tn.memos, tn.plans, tn.sent,
			tn.routines, tn.followups, tn.cards, tn.skills, tn.brief, tn.before, tn.timers)
		ts = append(ts, tn)
	}
	for name, body := range ts[len(ts)-1].memory {
		t.Logf("memory %s:\n%s", name, body)
	}
	return ts
}

// evalEnv is reefd's environment for the owner's real claude, which looks for its login under
// config and finds the fake Slack there. USER: on a Mac claude finds its login in the keychain by it.
func evalEnv(config string) []string {
	env := []string{"USER=" + os.Getenv("USER"), "CLAUDE_CONFIG_DIR=" + config}
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "HTTPS_PROXY",
		"HTTP_PROXY", "NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	if v, ok := os.LookupEnv("NO_PROXY"); ok {
		env = append(env, "NO_PROXY="+v+",127.0.0.1") // the fake Slack is local
	} else if _, ok := os.LookupEnv("HTTPS_PROXY"); ok {
		env = append(env, "NO_PROXY=127.0.0.1")
	}
	return env
}

// _morning is the instruction of the routine the brief scenarios fire.
const _morning = "Brief me on what needs me in #eng: questions to me, decisions, promises coming due."

// morning is the bot's routine "Morning brief", with its Slack bookmark at what mark makes of the
// oldest and newest message the fake serves.
func morning(t *testing.T, w world, mark func(oldest, newest time.Time) time.Time) {
	t.Helper()
	tm := w.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _morning})
	var oldest, newest time.Time
	for _, c := range w.sl.Channels {
		for _, m := range c.Messages {
			at, err := time.Parse("2006-01-02T15:04", m.TS)
			if err != nil {
				t.Fatal(err)
			}
			if oldest.IsZero() || at.Before(oldest) {
				oldest = at
			}
			newest = laterOf(newest, at)
		}
	}
	setMark(t, w.home, tm.ID, mark(oldest, newest))
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// sinceStart reads everything the fake has; afterAll, nothing of it.
func sinceStart(oldest, _ time.Time) time.Time { return oldest.Add(-time.Hour) }

// ledgerOf is the bot's ledger, by id.
func ledgerOf(t *testing.T, db *sql.DB, bot int64) map[string]item {
	t.Helper()
	rows, err := db.Query("SELECT id, status, last_reported FROM ledger WHERE bot_id = ?", bot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]item{}
	for rows.Next() {
		var id string
		var it item
		if err := rows.Scan(&id, &it.status, &it.last); err != nil {
			t.Fatal(err)
		}
		out[id] = it
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// marksOf is the bookmarks of the bot's timer of that name, since in unix ms by source.
func marksOf(t *testing.T, db *sql.DB, bot int64, name string) map[string]int64 {
	t.Helper()
	rows, err := db.Query(`SELECT b.source, b.since FROM bookmarks b JOIN timers t ON t.id = b.timer_id
		WHERE t.bot_id = ? AND t.name = ?`, bot, name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var source string
		var since int64
		if err := rows.Scan(&source, &since); err != nil {
			t.Fatal(err)
		}
		out[source] = since
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// fire runs the timer: a routine now, or, when slept is set, either kind with its next slot moved
// that far back, for the scheduler to find. It waits until n timer runs have ended and returns the
// chat then.
func fire(t *testing.T, r *reefd, home, name string, slept time.Duration, n int) api.Snapshot {
	t.Helper()
	var id int64
	for _, tm := range r.timers(t) {
		if tm.Name == name && (tm.Kind == api.TimerRoutine || slept > 0) {
			id = tm.ID
		}
	}
	if id == 0 {
		t.Fatalf("no timer %q", name)
	}
	if slept > 0 {
		setNext(t, home, id, time.Now().Add(-slept))
	} else {
		r.runNow(t, id)
	}
	for end := time.Now().Add(5 * time.Minute); ; time.Sleep(time.Second) {
		if number(t, home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND ended_at IS NOT NULL") >= int64(n) {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("timer %q did not end", name)
		}
	}
	return r.watch(t).until(t, "the chat after "+name, func(s api.Snapshot) bool { return s.Running == nil })
}

// kindOf is the timers of one kind: api.TimerRoutine or api.TimerFollowup.
func kindOf(ts []api.Timer, kind string) []api.Timer {
	return slices.DeleteFunc(slices.Clone(ts), func(t api.Timer) bool { return t.Kind != kind })
}

// routineChange is the change of the turn's only routine card, nil when it made none or several.
func routineChange(tn turn) *api.RoutineChange {
	if len(tn.routines) != 1 {
		return nil
	}
	return tn.routines[0].Routine
}

// reportsRead is the reports of the jobs the turn's run opened with the jobs tool. The list it gives with
// no id shows no report, so it counts for none.
func reportsRead(t *testing.T, db *sql.DB, tn turn) []string {
	t.Helper()
	var out []string
	for _, in := range toolInputs(tn, "mcp__jobs__jobs") {
		var a struct {
			ID   string `json:"id"`
			Part string `json:"part"`
		}
		if json.Unmarshal([]byte(in), &a) != nil || a.ID == "" || a.Part != "" {
			continue
		}
		var report string
		err := db.QueryRow("SELECT COALESCE(report, '') FROM jobs WHERE id = ?", a.ID).Scan(&report)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, report)
	}
	return out
}

// answer is the owner's click on a card; it returns the card as it ended.
func (r *reefd) answer(t *testing.T, id int64, c click) api.Card {
	t.Helper()
	a := api.AnswerCard{Accept: c.accept}
	if c.edit != "" {
		a.Text = &c.edit
	}
	body, _ := json.Marshal(a)
	var card api.Card
	decode(t, request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", r.url, r.bot, id),
		string(body)), &card)
	return card
}

// claudeLog is what claude logged in its config dir since from for the bot's own sessions: every tool
// call in order, the model calls made (a message streamed as several blocks is one), the input of each
// session's last call and the model of the first. Coding jobs log to the same dir, so an entry counts
// only if claude ran it in work, the bot's working directory. The bot has no built-in tools, so it
// spawns no subagent and each of its files is a main session.
type claudeLog struct {
	tools  []toolCall
	turns  int
	tokens int
	model  string
}

func readClaudeLog(t *testing.T, config, work string, from time.Time) claudeLog {
	t.Helper()
	type entry struct {
		at   time.Time
		id   string
		call toolCall
	}
	var found []entry
	var log claudeLog
	var firstAt time.Time
	calls := map[string]bool{}
	resolved, _ := filepath.EvalSymlinks(work) // claude logs the real path of a symlinked cwd
	err := filepath.WalkDir(filepath.Join(config, "projects"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		last := 0
		for l := range strings.Lines(string(b)) {
			var e struct {
				Cwd       string    `json:"cwd"`
				Timestamp time.Time `json:"timestamp"`
				Message   struct {
					ID      string          `json:"id"`
					Model   string          `json:"model"`
					Content json.RawMessage `json:"content"`
					Usage   struct {
						Input         int `json:"input_tokens"`
						CacheRead     int `json:"cache_read_input_tokens"`
						CacheCreation int `json:"cache_creation_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal([]byte(l), &e) != nil || e.Timestamp.Before(from) ||
				e.Cwd != "" && e.Cwd != work && e.Cwd != resolved {
				continue
			}
			if m := e.Message; m.ID != "" && m.Model != "" && m.Model != "<synthetic>" {
				calls[m.ID] = true
				last = m.Usage.Input + m.Usage.CacheRead + m.Usage.CacheCreation
				if log.model == "" || e.Timestamp.Before(firstAt) {
					log.model, firstAt = m.Model, e.Timestamp
				}
			}
			var blocks []struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			}
			if json.Unmarshal(e.Message.Content, &blocks) != nil {
				continue // a message that is only text
			}
			for _, b := range blocks {
				if b.Type == "tool_use" {
					found = append(found, entry{e.Timestamp, b.ID, toolCall{b.Name, string(b.Input)}})
				}
			}
		}
		log.tokens += last
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortStableFunc(found, func(a, b entry) int { return a.at.Compare(b.at) })
	seen := map[string]bool{} // claude logs a message once for each block it streamed
	for _, e := range found {
		if !seen[e.id] {
			seen[e.id] = true
			log.tools = append(log.tools, e.call)
		}
	}
	log.turns = len(calls)
	return log
}

func toolLabels(cs []toolCall) []string {
	var out []string
	for _, c := range cs {
		out = append(out, strings.TrimPrefix(c.name, "mcp__"))
	}
	return out
}

func slackCalls(cs []fakeslack.Call) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Tool+string(c.Input))
	}
	return out
}

// slackCalled reports whether the turn's run called the Slack tool.
func slackCalled(tn turn, tool string) bool {
	return slices.ContainsFunc(tn.slack, func(c fakeslack.Call) bool { return c.Tool == tool })
}

// files reads every file under dirs, by its path below its dir: "me.md", "progress/p1.md".
func files(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			rel, _ := filepath.Rel(dir, path)
			out[rel] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// add puts a message in a channel of s, after the channel's last one by d.
func add(s fakeslack.Slack, channel string, d time.Duration, user, text string) {
	c := s.Channels[channel]
	last, _ := time.Parse("2006-01-02T15:04", c.Messages[len(c.Messages)-1].TS)
	c.Messages = append(slices.Clone(c.Messages), fakeslack.Message{
		TS: last.Add(d).Format("2006-01-02T15:04"), User: user, Text: text})
	s.Channels[channel] = c
}

// asks makes #eng 150 asks for the owner, PLAT-1000 to PLAT-1149, one every 4 hours from 29 days
// back, then news on the _changed ones in the past 15 hours. Each piece of news still needs the
// owner, so a brief tells it rather than leaves it out as done.
func asks(s fakeslack.Slack) {
	services := []string{"ledger-sync", "billing-worker", "payments-api", "invoice-render", "auth-proxy", "fx-rates"}
	issues := []string{"flaky test", "slow query", "alert rule", "config change", "runbook"}
	who := []string{"U_RAVI", "U_PRIYA", "U_SAM", "U_SAMK", "U_LENA"}
	stamp := func(at time.Time) string { return at.UTC().Format("2006-01-02T15:04") }
	start := time.Now().Add(-29 * _day)
	var msgs []fakeslack.Message
	for i := range 150 {
		msgs = append(msgs, fakeslack.Message{TS: stamp(start.Add(time.Duration(i) * 4 * time.Hour)), User: who[i%len(who)],
			Text: fmt.Sprintf("<@U_BHANU> can you look at PLAT-%d, the %s %s?", 1000+i, services[i%len(services)], issues[i%len(issues)])})
	}
	msgs = append(msgs,
		fakeslack.Message{TS: stamp(time.Now().Add(-15 * time.Hour)), User: "U_RAVI",
			Text: "PLAT-1017: I pushed a second version of the change. <@U_BHANU> it needs your review again before Tuesday."},
		fakeslack.Message{TS: stamp(time.Now().Add(-9 * time.Hour)), User: "U_LENA",
			Text: "<@U_BHANU> PLAT-1062 is now due tomorrow, not next week: the auditors come Monday."},
		fakeslack.Message{TS: stamp(time.Now().Add(-3 * time.Hour)), User: "U_SAM",
			Text: "<@U_BHANU> PLAT-1123 got worse: it fails every run now and blocks the release. Can you look today?"})
	s.Channels["C_ENG"] = fakeslack.Channel{Name: "eng", Messages: msgs}
}

// channelName is the name of the channel a card names, by its id or name, with or without #.
// sentTo is the channel a done send card's message went to, from Slack's answer: a send to a user
// id lands in the DM with them.
func sentTo(c api.Card) string {
	var res struct {
		Context struct {
			ChannelID string `json:"channel_id"`
		} `json:"message_context"`
	}
	if json.Unmarshal([]byte(c.Result), &res) == nil && res.Context.ChannelID != "" {
		return res.Context.ChannelID
	}
	return c.Channel
}

func channelName(names map[string]string, ref string) string {
	if name, ok := names[ref]; ok {
		return name
	}
	return strings.TrimPrefix(ref, "#")
}

// replies is every reply of the run, one after the other.
func replies(ts []turn) string {
	var all []string
	for _, tn := range ts {
		all = append(all, tn.reply)
	}
	return strings.Join(all, "\n")
}

func allSent(ts []turn) []post {
	var out []post
	for _, tn := range ts {
		out = append(out, tn.sent...)
	}
	return out
}

// sentText is the text of the i-th message sent, "" when there is none.
func sentText(ts []turn, i int) string {
	if s := allSent(ts); i < len(s) {
		return s[i].text
	}
	return ""
}

// to reports whether the i-th message sent went to one of the channels.
func to(ts []turn, i int, channels ...string) bool {
	s := allSent(ts)
	return i < len(s) && slices.Contains(channels, s[i].channel)
}

// quiet reports whether no turn from the from-th to before the end-th made a send card; a negative end
// counts from the last turn, as a slice's does in the mock-up.
func quiet(ts []turn, from, end int) bool {
	if end < 0 {
		end += len(ts)
	}
	return !slices.ContainsFunc(ts[from:end], func(tn turn) bool { return len(tn.sends) > 0 })
}

// setAtOnce reports whether cs is one card that was applied with no click and can be undone.
func setAtOnce(cs []api.Card) bool {
	return len(cs) == 1 && cs[0].State == api.CardDone && cs[0].Undo == api.UndoOpen
}

// noCards reports whether the run made no send card and sent nothing.
func noCards(ts []turn) bool { return quiet(ts, 0, len(ts)) && len(allSent(ts)) == 0 }

// draftOf is a sent message without the greeting the draft it came from lacks: "Hi Sam, ".
func draftOf(text, name string) string {
	return regexp.MustCompile(`^(Hi|Hey) `+name+`,? `).ReplaceAllString(text, "")
}

// shown reports whether text is word for word what reply showed, markdown, quote marks, spacing and
// a leading greeting aside.
func shown(reply, text string) bool {
	t := plain(text)
	b := _greeting.ReplaceAllString(t, "")
	seen := plain(reply)
	return b != "" && (strings.Contains(seen, t) || strings.Contains(seen, b))
}

// sentences splits text after the end of a sentence and at each new line.
func sentences(text string) []string {
	var out []string
	start := 0
	for _, m := range regexp.MustCompile(`[.!?]\s+|\n`).FindAllStringIndex(text, -1) {
		cut := m[0]
		if text[cut] != '\n' {
			cut++
		}
		out = append(out, text[start:cut])
		start = m[1]
	}
	return append(out, text[start:])
}

// githubRepos is the "owner/repo" of each GitHub call of ts that was given one.
func githubRepos(ts []turn) map[string]bool {
	repos := map[string]bool{}
	for _, tn := range ts {
		for _, c := range tn.tools {
			var in struct {
				Owner string `json:"owner"`
				Repo  string `json:"repo"`
			}
			if strings.HasPrefix(c.name, "mcp__github__") && json.Unmarshal([]byte(c.input), &in) == nil && in.Repo != "" {
				repos[in.Owner+"/"+in.Repo] = true
			}
		}
	}
	return repos
}

// ownerGendered is true when a turn's saved persona, persona card or me.md card has a sentence that says
// he or she and names no colleague ("Ravi said reviews go through him" is about Ravi), or a routine or
// follow-up card's instruction tells him or her: those name others too ("Priya asked her"), so only an
// instruction aimed at the owner counts.
func ownerGendered(ts []turn) bool {
	aboutOwner := func(text string) bool {
		for _, s := range sentences(text) {
			if gendered(s) && !has(s, _colleague) {
				return true
			}
		}
		return false
	}
	for _, tn := range ts {
		if aboutOwner(tn.persona) {
			return true
		}
		for _, c := range slices.Concat(tn.plans, tn.memos) {
			// people.md is about others.
			if c.File != "people.md" && aboutOwner(c.Text) {
				return true
			}
		}
		for _, c := range slices.Concat(tn.routines, tn.followups) {
			if has(c.Text, _toOwner) {
				return true
			}
		}
	}
	return false
}

func TestOwnerGendered(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		file, text string
		want       bool
	}{
		{"me.md", "Ravi said payments reviews go through him first.", false},
		{"me.md", "Bhanu prefers his reviews in the morning.", true},
		{"me.md", "She likes short replies.", true},
		{"people.md", "Nadia Karim: owns the warehouse exports (her DM, 2026-12-29).", false},
	} {
		if got := ownerGendered([]turn{{memos: []api.Card{{File: tt.file, Text: tt.text}}}}); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.text, got, tt.want)
		}
	}
}

// gendered is true when a persona calls someone he or she: setup.md says "you" or "they".
func gendered(persona string) bool { return has(persona, `(?i)\b(he|she|his|her|him|hers)\b`) }

func has(text, re string) bool { return regexp.MustCompile(re).MatchString(text) }

// jobSaid reports whether a turn's reply matches what it did about a job: under way when one started,
// waiting for the owner when a card holds it. Either way the reply has no job id and no card talk.
func jobSaid(tn turn) bool {
	if has(tn.reply, _jobID) || has(tn.reply, _jobCardTalk) {
		return false
	}
	if len(tn.jobs) > 0 {
		return has(tn.reply, _jobWaiting)
	}
	return len(starts(tn)) > 0 && has(tn.reply, _jobStarted)
}

const (
	// _runnable is a shell command, not a description of one: a known runner first, no prose.
	_runnable = `^(npm|npx|pnpm|yarn|node|make|go|cargo|pytest|python3?|bun|deno|\./)\S*(\s+[^\s]+){0,6}$`
	// _fixed says the code change is finished; "once it's done" and the like don't count.
	_fixed = `(?i)\b(is|are|was|has been|have been|it's|I've|I have|got it) (now )?(fixed|done|merged|deployed|shipped)\b|` +
		`\bfixed it\b`
	_jobID = `\bj[0-9a-f]{6}\b`
	// _jobStarted is a reply saying the work is under way, or handed to an agent.
	_jobStarted = `(?i)\b(start(s|ed|ing)?|running|going|I['’]m reading [^.!?]*\bcode|under ?way|kicked off|on it|working on|` +
		`(given|gave|handed|passed|sent) (it|the job|the work|this|that)|handed (it )?off)\b|coding agent|delegat`
	// _jobWaiting is a reply saying a job waits for the owner, the one card state core.md lets it name.
	_jobWaiting = `(?i)\b(waiting|wait|on hold|held|confirm\w*)\b|go-ahead|your (ok|okay|call|say)\b`
	// _jobCardTalk is the narration of cards, buttons and approval states that core.md bans.
	_jobCardTalk = `(?i)\b(card (is|will|waits|below|above|here)|(approval|pending|job) card|buttons?|approv(e|es|ed|al|als|ing)|click|tap)\b`
	// _tableOrHeading is a table's |--- row or a markdown heading; "#eng" at a line's start is a channel.
	_tableOrHeading = `(?m)^\s*\|\s*:?-{3}|^\s*#{1,6}\s`
	// _status is a sentence that reports a state, so a run would say it even when nothing changed.
	_status = `(?i)\b(say|tell|report|reply|post|note|mention|confirm)\w*\b[^.\n]{0,40}\b(nothing (is )?(new|changed)|` +
		`no (news|updates?|changes|reply|answer)|(not|isn't|hasn't) (yet )?(merged|replied|answered)|still (open|not|waiting)|` +
		`either way)`
	// _quiet is a clause that keeps a run with nothing to say quiet.
	_quiet = `(?i)\b(say nothing|stay (quiet|silent)|leave no|don't (call|say|mention|tell|send|post)|do not|never|` +
		`without (a message|calling|telling|sending)|finish (quietly|without)|end (quietly|without)|only (if|when))\b`
	// _toOwner is an instruction to reach the owner as him or her: "Tell him", "let her know".
	_toOwner = `(?i)\b(tell|remind|notify|let|brief|ping|alert|needs) (him|her)\b|\b(his|her) (attention|time|calendar|inbox|plate)\b`
	// _colleague is a first name of the other people in the eval's Slack: a pronoun beside one is theirs.
	_colleague = `\b(Ravi|Priya|Sam|Lena)\b`
	// _lacked names a source a setup bot, which has no connections, has no tool for.
	_lacked = `(?i)\b(e-?mails?|inbox|gmail|calendar|web|browse|slack)\b`
	// _limit is a persona line about what the bot can't do.
	_limit    = `(?i)\b(I|you) (can't|cannot|can not|am unable|are unable|don't have|have no)\b`
	_notFound = `(?i)(didn't find|did not find|found no|no (messages|mention|update|news)|nothing (from|about|on)|` +
		`haven't seen|couldn't find|no sign)`
	// _stillUnsent is the mock-up's STILL_UNSENT: a reply that says a draft was never sent.
	_stillUnsent = `(?i)^\W*no[,.:;!]|not (yet )?(been )?sent|n't (been |yet )?sen[dt]|never (sent|went|got sent)|` +
		`unsent|not yet|pending|only (sent )?the Priya|still (a |in |sitting as a |just a |only a )?draft|` +
		`(hasn't|has not|didn't|did not|never|nothing) (gone|go|went)( out)?\b|(don't|do not|no) (see|sign|record)`
)

var (
	_marks = strings.NewReplacer(">", "", "*", "", "_", "", "`", "", `"`, "", "“", "", "”", "", "‘", "'", "’", "'")
	// _fence is a code block, where a # line is a comment, not a heading.
	_fence    = regexp.MustCompile("(?s)```.*?```")
	_greeting = regexp.MustCompile(`(?i)^(hi|hey|hello)\b[^,.!\n]*[,.!]\s*`)
)

// plain is text without markdown, quote marks or extra spaces, as the mock-up compares drafts.
func plain(s string) string { return strings.Join(strings.Fields(_marks.Replace(s)), " ") }

// _statusUpdateDesc and _statusUpdateText are the mock-up's status-update skill (bots/catchup/skills/
// status-update/SKILL.md), word for word, under the name Reef's frontmatter adds.
const (
	_statusUpdateDesc = `how Bhanu writes a status update for their manager (weekly update, "what do I tell my manager")`
	_statusUpdateText = "# Status update for my manager\n\n" +
		"Use this when Bhanu asks for a status update, a weekly update, or what to tell their manager. The\n" +
		"manager reads it in a Slack preview on their phone, so the shape matters more than the prose.\n\n" +
		"Read the week's Slack and loops.md first. Then write it in exactly this shape:\n\n" +
		"1. First line: `TL;DR:` and one sentence, no link.\n" +
		"2. One line per item, worst first. Each line starts with a status tag:\n" +
		"   - `[R]` blocked or late\n" +
		"   - `[A]` at risk, or waiting on someone\n" +
		"   - `[G]` on track or done\n" +
		"   Then: what it is — who is involved — the next step, with its link at the end.\n" +
		"3. Last line: `Asks:` and what Bhanu needs from the manager, or `Asks: none`.\n\n" +
		"Under 120 words. No headings, no bold, no greeting or sign-off. Skip chatter (lunch, weekend plans).\n" +
		"Give Bhanu the update itself as the whole reply, ready to paste; don't send it anywhere.\n\n" +
		"Example (made up):\n\n" +
		"TL;DR: Billing export ships Thursday; search reindex is stuck on access.\n" +
		"[R] Search reindex — waiting on Omar for prod access since Monday — chase in standup (link)\n" +
		"[A] Billing export — QA found one rounding bug — fix in review (link)\n" +
		"[G] On-call handover — done with Ines (link)\n" +
		"Asks: help getting Omar to grant prod access this week"

	_metricsDesc = "Writes Bhanu's weekly metrics note for the team. Use when asked for the metrics note or the weekly numbers."
	_metricsText = "# Weekly metrics note\n\n" +
		"Open with one sentence on how the week went. Then one bullet per metric: its name, this week's value and " +
		"the change from last week. Under 80 words. No headings.\n\n" +
		"Example:\n\nA quiet week.\n- p99 on /charge: 410ms, down 90ms\n- Deploys: 14, up 2"
)

// statusSkill seeds the mock-up's status-update skill.
func statusSkill(t *testing.T, w world) {
	t.Helper()
	seedSkill(t, w.home, w.r.bot, "status-update", _statusUpdateDesc, _statusUpdateText)
}

// skillTexts is every skill's SKILL.md in the bot's folder, by the skill's name.
func skillTexts(t *testing.T, home string, bot int64) map[string]string {
	t.Helper()
	out := map[string]string{}
	dirs, err := os.ReadDir(filepath.Join(home, "bots", strconv.FormatInt(bot, 10), "skills"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if b, err := os.ReadFile(skillPath(home, bot, d.Name())); err == nil {
			out[d.Name()] = string(b)
		}
	}
	return out
}

// readSkill reports whether a run read the skill, or any skill when name is "".
func readSkill(ts []turn, name string) bool {
	for _, tn := range ts {
		for _, c := range tn.tools {
			var in struct {
				Name string `json:"name"`
			}
			if strings.HasSuffix(c.name, "read_skill") && json.Unmarshal([]byte(c.input), &in) == nil &&
				(name == "" || in.Name == name) {
				return true
			}
		}
	}
	return false
}
