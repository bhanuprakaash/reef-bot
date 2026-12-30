//go:build ui

package e2e

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// jobsFlow is what a UI flow about jobs needs besides the bot's own replies.
type jobsFlow struct {
	// jobs are the jobs the flow starts, one owner message each, in order.
	jobs func(release chan struct{}) []uiJob
	// hook runs when the flow fetches REEF_HOOK?state=…, with the state it names.
	hook func(t *testing.T, r *reefd, state string)
	// after runs once the flow has passed.
	after func(t *testing.T, r *reefd, fake *fakeapi.Server)
}

// uiJob is a job a flow starts. The bot starts it, whatever the owner's message says, in a
// repo with the folder name repo, and says "On it: <goal>." The job reports at once, or once hold is
// closed. wake is what the bot says when the job ends: "" when it never ends. A job with step makes
// one Bash call before it reports, so it has a step to show while it is held. A queued job is one the
// flow expects never to start: the bot starts it and says "On it", and nothing more is queued for it.
// A job with read is started after the bot reads Slack, so it waits as a card for Start. A job is a code
// job unless kind says explore or research; those have no commit and no verifier. leaves is a command a
// job that ends runs before it reports.
type uiJob struct {
	repo, goal, wake   string
	kind, leaves       string
	hold               <-chan struct{}
	step, queued, read bool
}

// jobsFlows are the flows that start jobs, by id.
func jobsFlows() map[string]jobsFlow {
	one := func(wake string) func(chan struct{}) []uiJob {
		return func(chan struct{}) []uiJob {
			return []uiJob{{repo: "payments-api", goal: "Fix the payments retry backoff", wake: wake}}
		}
	}
	return map[string]jobsFlow{
		// REEF_HOOK has the badges read as stored before they had a goal, and the first with no kind.
		"jobs.57": {
			jobs: func(chan struct{}) []uiJob {
				return []uiJob{
					{repo: "payments-api", goal: "Fix the payments retry backoff", wake: "Your retry fix is **done**."},
					{repo: "payments-api", goal: "Explore the payments retry code", kind: "explore", wake: "Your exploring is **done**."},
					{repo: "payments-api", goal: "Research retry backoff advice", kind: "research", wake: "Your research is **done**."},
				}
			},
			hook: func(t *testing.T, r *reefd, _ string) {
				if _, err := openDB(t, r.home).Exec(`UPDATE outbox SET jobs = CASE jobs->>'$[0].kind'
					WHEN 'code' THEN json_remove(jobs, '$[0].goal', '$[0].kind') ELSE json_remove(jobs, '$[0].goal') END
					WHERE jobs IS NOT NULL`); err != nil {
					t.Error(err)
				}
			},
		},
		"jobs.63": {jobs: one("Your retry fix is **done**.")},
		// The job leaves a subfolder. REEF_HOOK then has it read as followed up, that second run having
		// left a file too.
		"jobs.107": {
			jobs: func(chan struct{}) []uiJob {
				return []uiJob{{repo: "payments-api", goal: "Fix the payments retry backoff", wake: "Your retry fix is **done**.",
					leaves: `mkdir "$PWD-artifacts/site" && echo page > "$PWD-artifacts/site/index.html"`}}
			},
			hook: func(t *testing.T, r *reefd, _ string) {
				writeFile(t, filepath.Join(uiNotSaved(t, r, 2), "trace.log"), "trace\n")
				if _, err := openDB(t, r.home).Exec("UPDATE jobs SET run_no = 2"); err != nil {
					t.Error(err)
				}
			},
			after: func(t *testing.T, r *reefd, _ *fakeapi.Server) {
				equal(t, "what Show in Finder opened", readFile(t, filepath.Join(r.bin, "opened")),
					uiNotSaved(t, r, 1)+"\n"+uiNotSaved(t, r, 2)+"\n")
			},
		},
		// The job's row is read as a verifier left a failed one: its report says success.
		"jobs.85": {
			jobs: one("Your retry fix is **done**."),
			hook: func(t *testing.T, r *reefd, _ string) {
				_, err := openDB(t, r.home).Exec(`UPDATE jobs SET state = 'failed', report = ?1, verdict = 'fail', checks = ?2,
					error = ?3 WHERE id = (SELECT id FROM jobs ORDER BY created_at, rowid LIMIT 1)`,
					"Backoff now doubles up to 30 s; 212 tests pass.", `[{"command":"make test","exit":1}]`,
					`check "make test" exited 1; verifier verdict fail`)
				if err != nil {
					t.Error(err)
				}
			},
		},
		"jobs.61": {jobs: func(chan struct{}) []uiJob {
			return []uiJob{
				{repo: "payments-api", goal: "Fix the payments retry backoff", wake: "The retry fix is done.", read: true},
				{repo: "payments-api", goal: "Research retry backoff advice", kind: "research", read: true, queued: true},
			}
		}},
		// Two jobs end one after another; the third works until the owner stops it.
		"panel.3": {
			jobs: func(chan struct{}) []uiJob {
				return []uiJob{
					{repo: "payments-api", goal: "Job one", wake: "Job one is done."},
					{repo: "payments-api", goal: "Job two", wake: "Job two is done."},
					{repo: "payments-api", goal: "Job three", hold: make(chan struct{}), step: true},
				}
			},
			// While no job works, the flow has the newest job's row say what a verifier with checks and
			// a push leave (the flow's jobs have no checks and nothing pushes them). While one works,
			// an engine must be there.
			hook: func(t *testing.T, r *reefd, _ string) {
				db := openDB(t, r.home)
				var running int
				if err := db.QueryRow(`SELECT count(*) FROM jobs WHERE state = 'running'`).Scan(&running); err != nil {
					t.Error(err)
				}
				if running > 0 {
					if len(processes(t, r.bin)) == 0 {
						t.Error("the check finds no engine while the job works")
					}
					return
				}
				_, err := db.Exec(`UPDATE jobs SET verdict = 'pass', checks = ?1, push = ?2, pr = ?2
					WHERE id = (SELECT id FROM jobs ORDER BY created_at DESC, rowid DESC LIMIT 1)`,
					`[{"command":"npm test","exit":0},{"command":"npm run lint","exit":0}]`, "https://github.com/acme/payments-api/pull/41")
				if err != nil {
					t.Error(err)
				}
			},
			after: func(t *testing.T, r *reefd, _ *fakeapi.Server) {
				for end := time.Now().Add(10 * time.Second); len(processes(t, r.bin)) > 0; time.Sleep(20 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("the stopped job's engine is still there: %q", processes(t, r.bin))
					}
				}
				// The two jobs that ended woke the bot; the stopped one did not.
				if events := jobEvents(t, r.home); len(events) != 2 {
					t.Errorf("job events %q after stop, want the two jobs' ends", events)
				}
			},
		},
		"jobs.111": {
			jobs: one("Your retry fix is **done**."),
			hook: func(t *testing.T, r *reefd, _ string) {
				_, err := openDB(t, r.home).Exec(`UPDATE jobs SET push = 'not pushed: Coding is off for this bot',
					pr = 'https://github.com/acme/payments-api/pull/41'`)
				if err != nil {
					t.Error(err)
				}
			},
		},
		"jobs.117": {
			jobs: one("Your retry fix is **done**."),
			hook: func(t *testing.T, r *reefd, _ string) {
				_, err := openDB(t, r.home).Exec(`UPDATE jobs SET report = ?1`,
					"## Status\n\nRetries in `retry.go` now **double**.\nThe cap is 30 s.  \nNo jitter.\n\n"+
						"- `go test` passes\n  in 3 s\n\n1. First\n\n- [x] tests\n- [ ] docs\n\n"+
						"| Attempt | Cumulative | Location | Certainty |\n| --- | --- | --- | --- |\n| 1 | 2 s | `backoff.go:14` | confirmed |\n\n"+
						"![pixel](https://example.com/p.png) [the notes](https://example.com/notes) <b>raw</b>")
				if err != nil {
					t.Error(err)
				}
			},
		},
		// Two research jobs work until the session ends and a third is queued behind them.
		"jobs.116": {jobs: func(chan struct{}) []uiJob {
			return []uiJob{
				{goal: "Research A", repo: "payments-api", kind: "research", hold: make(chan struct{})},
				{goal: "Research B", repo: "payments-api", kind: "research", hold: make(chan struct{})},
				{goal: "Research C", repo: "payments-api", kind: "research", queued: true},
			}
		}},
		// Three jobs work until the session ends and a fourth is queued behind them; the bot sets a
		// follow-up first (the flow's own replies).
		"panel.5": {
			jobs: func(chan struct{}) []uiJob {
				return []uiJob{
					{repo: "payments-api", goal: "Job A", hold: make(chan struct{}), step: true},
					{repo: "payments-api", goal: "Job B", hold: make(chan struct{}), step: true},
					{repo: "payments-api", goal: "Job C", hold: make(chan struct{}), step: true},
					{repo: "payments-api", goal: "Job D", queued: true},
				}
			},
		},
		// The first job ends; REEF_HOOK?state=… then has it read as each state a job ends in, as a
		// verifier, a push or a cut-off leave it. Three jobs work until the session ends and two are
		// queued behind them.
		"jobs.58": {
			jobs: func(chan struct{}) []uiJob {
				return []uiJob{
					{repo: "payments-api", goal: "Fix the flaky timer test", wake: "The timer test is fixed."},
					{repo: "payments-api", goal: "Job A", hold: make(chan struct{}), step: true},
					{repo: "payments-api", goal: "Job B", hold: make(chan struct{}), step: true},
					{repo: "payments-api", goal: "Job C", hold: make(chan struct{}), step: true},
					{repo: "payments-api", goal: "Job D", queued: true},
					{repo: "payments-api", goal: "Job E", queued: true},
				}
			},
			hook: func(t *testing.T, r *reefd, state string) {
				const done = `[{"command":"make test","exit":0}]`
				const failed = `[{"command":"make test","exit":1}]`
				const pr = "https://github.com/acme/payments-api/pull/41"
				minute := time.Minute.Milliseconds()
				end := map[string]struct {
					state, report, verdict, checks, pr string
					usd                                float64
					runs                               int
					took                               int64
				}{
					"done": {"done", "Waits on the fake clock instead of sleeping; 212 tests pass.", "pass", done, pr, 0.42, 1, 6 * minute},
					"failed": {"failed", "No report from the job (stopped by its checks). Last activity: Ran make test.", "fail", failed, "",
						0.84, 1, 12 * minute},
					"needs_input": {"needs_input", "Which retry limit should I use: 3 like the queue, or 5 like the docs say?", "", "", "",
						0.2, 1, minute},
					"stuck": {"stuck", "No report from the job (stuck). Last activity: Read importer/legacy.go. This run took 41 min.", "", "", "",
						1.92, 2, 41 * minute},
					"stopped": {"stopped", "No report from the job (the owner stopped it). Last activity: Ran make test.", "", "", "",
						0.11, 1, 2 * minute},
				}[state]
				if end.state == "" {
					t.Errorf("no job state %q", state)
					return
				}
				_, err := openDB(t, r.home).Exec(`UPDATE jobs SET state = ?1, report = ?2, verdict = ?3, checks = ?4,
					push = ?5, pr = ?5, usd = ?6, verifier_usd = 0, run_no = ?7, ended_at = created_at + ?8
					WHERE id = (SELECT id FROM jobs ORDER BY created_at, rowid LIMIT 1)`,
					end.state, end.report, end.verdict, end.checks, end.pr, end.usd, end.runs, end.took)
				if err != nil {
					t.Error(err)
				}
			},
			after: func(t *testing.T, r *reefd, _ *fakeapi.Server) {
				for end := time.Now().Add(10 * time.Second); len(processes(t, r.bin)) > 0; time.Sleep(20 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("a stopped job's engine is still there: %q", processes(t, r.bin))
					}
				}
				// Only the job that ended woke the bot; the stopped ones did not.
				if events := jobEvents(t, r.home); len(events) != 1 {
					t.Errorf("job events %q after stop, want the one job's end", events)
				}
			},
		},
		"jobs.45": {after: func(t *testing.T, _ *reefd, fake *fakeapi.Server) {
			reqs := fake.Requests()
			if len(reqs) != 2 {
				t.Fatalf("%d model calls, want 2", len(reqs))
			}
			if got := jobTools(t, reqs[0]); len(got) != 0 {
				t.Errorf("the run before the choice has the tools %v", got)
			}
			if got := jobTools(t, reqs[1]); !slices.Equal(got, _allJobTools) {
				t.Errorf("the run after the choice has the tools %v, want %v", got, _allJobTools)
			}
		}},
	}
}

// uiNotSaved is the folder of what a run of the flow's only job left that is no artifact.
func uiNotSaved(t *testing.T, r *reefd, run int) string {
	t.Helper()
	var id string
	if err := openDB(t, r.home).QueryRow("SELECT id FROM jobs").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(r.home, "bots", strconv.FormatInt(r.bot, 10), "not-saved", fmt.Sprintf("%s-run%d", id, run))
}

// queueJobs makes each job's repo, a git repo in a temp folder, and queues the model's replies: the
// bot's start and its words after it, the job's commit if it ends, its report, and for a job that ends
// the verifier's pass and the bot's words.
func queueJobs(t *testing.T, fake *fakeapi.Server, jobs []uiJob) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i, j := range jobs {
		dir := filepath.Join(root, j.repo)
		if _, err := os.Stat(dir); err != nil {
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			newRepoAt(t, dir)
		}
		start := fakeapi.ToolUse{ID: fmt.Sprintf("toolu_job%d", i), Name: "mcp__jobs__start",
			Input: toolInput(map[string]any{"goal": j.goal, "repo": dir, "kind": cmp.Or(j.kind, "code")})}
		if j.read {
			read := fakeapi.ToolUse{ID: fmt.Sprintf("toolu_read%d", i), Name: "mcp__slack__slack_read_channel",
				Input: `{"channel_id":"eng"}`}
			fake.Queue(fakeapi.Reply{Match: _bot, Tool: &read})
		}
		fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &start},
			fakeapi.Reply{Match: _bot, Text: "On it: " + j.goal + "."},
		)
		if j.queued {
			continue
		}
		code := j.kind == ""
		if code && (j.wake != "" || j.step) { // a job that ends has committed, or it fails
			commit := commits()
			commit.Match = "Goal: " + j.goal
			fake.Queue(commit)
		}
		if j.leaves != "" {
			leave := bash(fmt.Sprintf("toolu_leave%d", i), j.leaves)
			leave.Match = "Goal: " + j.goal
			fake.Queue(leave)
		}
		report := fakeapi.Reply{Match: "Goal: " + j.goal, Text: _success, Pause: j.hold}
		switch j.kind {
		case "explore":
			report.Text = _answers
		case "research":
			report.Match, report.Text = "Question: "+j.goal, _findings
		}
		fake.Queue(report)
		if j.wake != "" {
			if code {
				verdict := passes()
				verdict.Match = "You verify another agent's work on this goal: " + j.goal
				fake.Queue(verdict)
			}
			fake.Queue(fakeapi.Reply{Match: _bot, Text: j.wake})
		}
	}
}
