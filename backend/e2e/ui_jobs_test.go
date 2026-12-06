//go:build ui

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// jobsFlow is what a UI flow about coding jobs needs besides the bot's own replies.
type jobsFlow struct {
	// jobs are the jobs the flow starts, one owner message each, in order.
	jobs func(release chan struct{}) []uiJob
	// hook runs when the flow fetches REEF_HOOK.
	hook func(t *testing.T, r *reefd)
	// after runs once the flow has passed.
	after func(t *testing.T, r *reefd, fake *fakeapi.Server)
}

// uiJob is a coding job a flow starts. The bot starts it, whatever the owner's message says, in a
// repo with the folder name repo, and says "On it: <goal>." The job reports at once, or once hold is
// closed. wake is what the bot says when the job ends: "" when it never ends.
type uiJob struct {
	repo, goal, wake string
	hold             <-chan struct{}
}

// jobsFlows are the flows that start jobs, by id.
func jobsFlows() map[string]jobsFlow {
	one := func(wake string) func(chan struct{}) []uiJob {
		return func(chan struct{}) []uiJob {
			return []uiJob{{repo: "payments-api", goal: "Fix the payments retry backoff", wake: wake}}
		}
	}
	return map[string]jobsFlow{
		"jobs.22": {jobs: one("Your retry fix is done.")},
		// Four jobs end one after another; the fifth works until the flow lets it end.
		"jobs.42": {
			jobs: func(release chan struct{}) []uiJob {
				return []uiJob{
					{repo: "payments-api", goal: "Job one", wake: "Job one is done."},
					{repo: "payments-api", goal: "Job two", wake: "Job two is done."},
					{repo: "payments-api", goal: "Job three", wake: "Job three is done."},
					{repo: "payments-api", goal: "Job four", wake: "Job four is done."},
					{repo: "payments-api", goal: "Job five", wake: "Job five is done.", hold: release},
				}
			},
			// The flow's jobs have no checks and nothing pushes them, so the flow has the newest job's
			// row say what a verifier with checks and a push leave.
			hook: func(t *testing.T, r *reefd) {
				_, err := openDB(t, r.home).Exec(`UPDATE jobs SET verdict = 'pass', checks = ?1, push = ?2, pr = ?2
					WHERE id = (SELECT id FROM jobs ORDER BY created_at DESC, rowid DESC LIMIT 1)`,
					`[{"command":"npm test","exit":0},{"command":"npm run lint","exit":0}]`, "https://github.com/acme/payments-api/pull/41")
				if err != nil {
					t.Error(err)
				}
			},
		},
		// The job works until the owner stops it.
		"jobs.43": {
			jobs: func(chan struct{}) []uiJob {
				return []uiJob{{repo: "payments-api", goal: "Cap the retry ceiling", hold: make(chan struct{})}}
			},
			hook: func(t *testing.T, r *reefd) {
				if len(processes(t, r.bin)) == 0 {
					t.Error("the check finds no engine while the job works")
				}
			},
			after: func(t *testing.T, r *reefd, _ *fakeapi.Server) {
				for end := time.Now().Add(10 * time.Second); len(processes(t, r.bin)) > 0; time.Sleep(20 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("the stopped job's engine is still there: %q", processes(t, r.bin))
					}
				}
				if events := jobEvents(t, r.home); len(events) != 0 {
					t.Errorf("job events %q after stop, want none", events)
				}
			},
		},
		"jobs.44": {jobs: func(chan struct{}) []uiJob {
			return []uiJob{
				{repo: "payments-api", goal: "Fix the payments retry backoff", wake: "The retry fix is done."},
				{repo: "billing", goal: "Add a dry-run flag", wake: "The dry-run flag is done."},
			}
		}},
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
		"jobs.46": {jobs: one("Your retry fix is done.")},
	}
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
			Input: toolInput(map[string]any{"goal": j.goal, "repo": dir, "kind": "code"})}
		fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &start},
			fakeapi.Reply{Match: _bot, Text: "On it: " + j.goal + "."},
		)
		if j.wake != "" { // a job that ends has committed, or it fails
			commit := commits()
			commit.Match = "Goal: " + j.goal
			fake.Queue(commit)
		}
		fake.Queue(fakeapi.Reply{Match: "Goal: " + j.goal, Text: _success, Pause: j.hold})
		if j.wake != "" {
			verdict := passes()
			verdict.Match = "You verify another agent's work on this goal: " + j.goal
			fake.Queue(verdict, fakeapi.Reply{Match: _bot, Text: j.wake})
		}
	}
}
