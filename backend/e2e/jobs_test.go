package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// _bot is in every model call of the bot's own sessions and in none of a job's: it keeps the
// replies a test queues for the bot from being taken by a job that is calling the model at once.
const _bot = "You are a personal bot for Sam"

const (
	_answers = "## Status\nsuccess\n## Answer\nnotes.txt holds one TODO.\n## Notes\nNone."
	_success = "## Status\nsuccess\n## What I did\nAdded a.txt.\n## Verification\nNone.\n## Notes\nNone."
	_blocked = "## Status\nblocked\n## What I did\nStopped early.\n## Verification\nNone.\n## Notes\nWhich branch should I use?"

	_noOwner = "Can't start a job: this run has no message from the owner. Propose it in your message; if " +
		"the owner says yes, that message starts the next run and you can do it then."
	_noOwnerFollowUp = "Can't send this to the job: this run has no message from the owner. Propose it in " +
		"your message; if the owner says yes, that message starts the next run and you can do it then."
	_more      = "More follows: call this tool again with `cursor` set to next_cursor to read the rest.\n"
	_restarted = "The server restarted while you were working. Continue where you left off. " + _reportRule
	_jobHeld   = "Not started yet. This run has read Slack or email, so a card with this job is waiting for " +
		"Sam's answer, and it starts when they click Start. Don't retry, and don't say it started."
	_exploreRule = "You can't change anything: the folder is read only. Answer from what you read. End your " +
		"final message with a report under exactly these headings: ## Status (one of: success, partial, " +
		"blocked), ## Answer, ## Notes. If you need the owner's answer to go on, set Status to blocked and " +
		"put the question under Notes."
	_reportRule = "Commit your work on the current branch; never push (Reef pushes your branch after the " +
		"verifier passes it). End your final message with a report under exactly these headings: ## Status " +
		"(one of: success, partial, blocked), ## What I did, ## Verification, ## Notes. If you need the " +
		"owner's answer to go on, set Status to blocked and put the question under Notes."
)

// coder is a bot of the owner Sam whose Coding is code, a git repo with one commit on main, and the
// fake API that scripts the bot and its jobs.
type coder struct {
	t    *testing.T
	r    *reefd
	home string
	fake *fakeapi.Server
	feed *feed
	repo string
	n    int // messages the owner has sent
}

func newCoder(t *testing.T, env ...string) *coder { return newCoderOn(t, api.CodingCode, env...) }

// newCoderOn is newCoder for a bot whose Coding is mode.
func newCoderOn(t *testing.T, mode string, env ...string) *coder {
	t.Helper()
	return newCoderWith(t, mode, nil, env...)
}

// newCoderWith is newCoderOn with Slack on, a fake one set up as cfg says, when cfg is not nil.
func newCoderWith(t *testing.T, mode string, cfg *fakeslack.Config, env ...string) *coder {
	t.Helper()
	fake := fakeapi.New(t)
	if cfg != nil {
		fakeslack.New(t, fake, *cfg)
	}
	home := t.TempDir()
	r := start(t, home, fake, env...)
	if cfg != nil {
		r.connect(t, `["slack"]`)
	}
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	c := &coder{t: t, r: r, home: home, fake: fake, feed: r.watch(t), repo: newRepo(t)}
	c.coding(mode)
	c.feed.until(t, "the first snapshot", first)
	return c
}

// coding sets the bot's Coding.
func (c *coder) coding(mode string) {
	c.t.Helper()
	if res := c.r.patch(c.t, c.r.bot, `{"coding":"`+mode+`"}`); res.StatusCode != http.StatusOK {
		c.t.Fatalf("coding %s: %d", mode, res.StatusCode)
	}
}

// newRepo makes a git repo with one commit on main.
func newRepo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newRepoAt(t, dir)
}

// newRepoAt is newRepo in the folder dir, which exists.
func newRepoAt(t *testing.T, dir string) string {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.name", "Pat"}, {"config", "user.email", "pat@example.com"},
		{"config", "commit.gpgsign", "false"},
	} {
		gitIn(t, dir, args...)
	}
	writeFile(t, filepath.Join(dir, "r.txt"), "r\n")
	gitIn(t, dir, "add", "r.txt")
	gitIn(t, dir, "commit", "-qm", "init")
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// say sends the owner's message and queues the bot's replies to it: each call, then "Done.".
func (c *coder) say(text string, calls ...call) { c.sayUntil(nil, text, calls...) }

// sayUntil is say with the bot's last reply held until release is closed.
func (c *coder) sayUntil(release <-chan struct{}, text string, calls ...call) {
	c.n++
	for i, k := range calls {
		c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{
			ID: fmt.Sprintf("toolu_%d_%d", c.n, i), Name: k.name, Input: k.input}})
	}
	c.fake.Queue(fakeapi.Reply{Match: _bot, Text: "Done.", Pause: release})
	c.r.send(c.t, fmt.Sprintf("m%d", c.n), text)
}

// wakes queues the bot's reply to a run its jobs' ends start.
func (c *coder) wakes(text string) {
	c.fake.Queue(fakeapi.Reply{Match: _bot, Text: text})
}

// job queues the model's replies to the job whose goal holds marker.
func (c *coder) job(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "Goal: " + marker
		c.fake.Queue(r)
	}
}

// verifier queues the model's replies to the verifier of the job whose goal holds marker.
func (c *coder) verifier(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "You verify another agent's work on this goal: " + marker
		c.fake.Queue(r)
	}
}

// requests are the model calls whose body holds s.
func (c *coder) requests(s string) []json.RawMessage {
	var out []json.RawMessage
	for _, req := range c.fake.Requests() {
		if bytes.Contains(req, []byte(s)) {
			out = append(out, req)
		}
	}
	return out
}

// results is the tool results the bot's last model call that held any was given.
func (c *coder) results(t *testing.T) []string {
	t.Helper()
	reqs := c.requests(_bot)
	for i := len(reqs) - 1; i >= 0; i-- {
		if got := toolResults(t, reqs[i]); len(got) > 0 {
			return got
		}
	}
	t.Fatal("no model call of the bot held a tool result")
	return nil
}

// heard is what the bot's latest model call was told last.
func (c *coder) heard(t *testing.T) string {
	t.Helper()
	reqs := c.requests(_bot)
	texts := userTexts(t, reqs[len(reqs)-1])
	return texts[len(texts)-1]
}

// jobCalled waits until the job whose goal holds marker has made n model calls and returns them.
func (c *coder) jobCalled(t *testing.T, marker string, n int) []json.RawMessage {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reqs := c.requests("Goal: " + marker); len(reqs) >= n {
			return reqs
		}
	}
	t.Fatalf("the job %s made fewer than %d model calls", marker, n)
	return nil
}

// ended waits until the chat has n messages and no run: a job's end has woken the bot and it has
// answered.
func (c *coder) ended(t *testing.T, n int) api.Snapshot {
	t.Helper()
	return c.feed.until(t, "the run commits", committed(n))
}

// commits is a job model call that writes a.txt and commits it.
func commits() fakeapi.Reply {
	return bash("toolu_commit", "echo hi > a.txt && git add a.txt && git commit -qm 'Add a.txt'")
}

// bash is a job model call of the Bash tool.
func bash(id, command string) fakeapi.Reply {
	in, _ := json.Marshal(map[string]string{"command": command})
	return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Bash", Input: string(in)}}
}

func finishes(report string) fakeapi.Reply { return fakeapi.Reply{Text: report} }

// passes is a verifier's final reply, passing the job.
func passes() fakeapi.Reply { return finishes("## Verdict\npass\nIt does what was asked.") }

// startWith is the bot's start of a code job in repo with more of the brief.
func startWith(goal, repo string, more map[string]any) call {
	in := map[string]any{"goal": goal, "repo": repo, "kind": "code"}
	maps.Copy(in, more)
	return call{"mcp__jobs__start", toolInput(in)}
}

// holds is a final report held until release is closed.
func holds(release <-chan struct{}) fakeapi.Reply {
	return fakeapi.Reply{Text: _success, Pause: release}
}

func toolInput(in map[string]any) string {
	b, _ := json.Marshal(in)
	return string(b)
}

// startCall is the bot's start of a code job in repo.
func startCall(goal, repo string) call {
	return call{"mcp__jobs__start", toolInput(map[string]any{"goal": goal, "repo": repo, "kind": "code"})}
}

// exploreCall is the bot's start of an explore job in repo.
func exploreCall(goal, repo string) call {
	return call{"mcp__jobs__start", toolInput(map[string]any{"goal": goal, "repo": repo, "kind": "explore"})}
}

func followUpCall(id, text string) call {
	return call{"mcp__jobs__follow_up", toolInput(map[string]any{"id": id, "text": text})}
}

func stopCall(id string) call { return call{"mcp__jobs__stop", toolInput(map[string]any{"id": id})} }

func jobsCall(in map[string]any) call { return call{"mcp__jobs__jobs", toolInput(in)} }

// jobIDs is the ids of the jobs there are, oldest first.
func jobIDs(t *testing.T, home string) []string {
	t.Helper()
	rows, err := openDB(t, home).Query("SELECT id FROM jobs ORDER BY created_at, rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// jobState is the job's state and report now.
func jobState(t *testing.T, home, id string) (state, report string) {
	t.Helper()
	err := openDB(t, home).QueryRow("SELECT state, COALESCE(report, '') FROM jobs WHERE id = ?", id).Scan(&state, &report)
	if err != nil {
		t.Fatal(err)
	}
	return state, report
}

// found is what the verifier left on a job; each is empty when it left nothing.
type found struct{ verdict, checks, verifier, err string }

func verdictOf(t *testing.T, home, id string) found {
	t.Helper()
	var f found
	err := openDB(t, home).QueryRow(`SELECT COALESCE(verdict, ''), COALESCE(checks, ''), COALESCE(verifier, ''),
		COALESCE(error, '') FROM jobs WHERE id = ?`, id).Scan(&f.verdict, &f.checks, &f.verifier, &f.err)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// newVerified is newCoder with a temp folder of its own, which it returns: reefd makes the
// verifier's checkouts in it.
func newVerified(t *testing.T) (*coder, string) {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newCoder(t, "TMPDIR="+tmp), tmp
}

// checkouts are the verifier checkouts there are in tmp.
func checkouts(t *testing.T, tmp string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(tmp, "reef-verify-*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// noVerifierCheckout fails when a verifier's checkout is left, in tmp or in the repo's worktrees.
func noVerifierCheckout(t *testing.T, c *coder, tmp string) {
	t.Helper()
	if found := checkouts(t, tmp); len(found) > 0 {
		t.Errorf("verifier checkouts left: %v", found)
	}
	if got := gitIn(t, c.repo, "worktree", "list", "--porcelain"); strings.Contains(got, filepath.Join(tmp, "reef-verify-")) {
		t.Errorf("the repo still lists a verifier checkout:\n%s", got)
	}
}

// shown is what jobs shows of the job, as the bot reads it once the chat has n messages.
func (c *coder) shown(t *testing.T, id string, n int) string {
	t.Helper()
	c.say("how did it go", jobsCall(map[string]any{"id": id}))
	c.ended(t, n+2)
	return c.results(t)[0]
}

// jobIn waits until the job is in state and returns its report.
func jobIn(t *testing.T, home, id, state string) string {
	t.Helper()
	var got, report string
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got, report = jobState(t, home, id); got == state {
			return report
		}
	}
	log, _ := os.ReadFile(filepath.Join(home, "jobs", id+".log"))
	t.Fatalf("job %s is %s (%s), want %s; its log:\n%s", id, got, report, state, log)
	return ""
}

// jobLog is the job's log.
func jobLog(t *testing.T, home, id string) string {
	t.Helper()
	return readFile(t, filepath.Join(home, "jobs", id+".log"))
}

// soleJob waits until the bot has started one job and returns its id.
func (c *coder) soleJob(t *testing.T) string {
	t.Helper()
	return c.jobsStarted(t, 1)[0]
}

// jobsStarted waits until the bot has started n jobs and returns their ids, oldest first.
func (c *coder) jobsStarted(t *testing.T, n int) []string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ids := jobIDs(t, c.home); len(ids) == n {
			return ids
		}
	}
	t.Fatalf("the bot did not start %d jobs: %v", n, jobIDs(t, c.home))
	return nil
}

// jobEvents is the job events there are, oldest first: each is the job and its wake line.
func jobEvents(t *testing.T, home string) []string {
	t.Helper()
	rows, err := openDB(t, home).Query("SELECT source_id || ' ' || (payload->>'text') FROM events WHERE source = 'job' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func wakeEnded(id, state string) string {
	return fmt.Sprintf("[Job %s ended: %s. Read it with jobs before telling Sam.]", id, state)
}

// seedRepo saves a repo the way a start with its path would.
func seedRepo(t *testing.T, home, name, path string) {
	t.Helper()
	if _, err := openDB(t, home).Exec("INSERT INTO repos (name, path, created_at) VALUES (?, ?, ?)", name, path, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
}

func TestJobs(t *testing.T) {
	t.Parallel()

	t.Run("jobs.1 start returns the job id at once; the job runs in its own worktree on reef/<id> and ends done with a commit, the repo's branch untouched", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		before := gitIn(t, c.repo, "rev-parse", "main")
		release := make(chan struct{})
		c.job("G1", commits(), holds(release))
		c.verifier("G1", passes())
		c.say("add a.txt to the repo", startCall("G1 add a.txt", c.repo))
		c.wakes("The job is done.")
		c.ended(t, 2) // the bot has answered while the job is still working
		id := c.soleJob(t)
		if state, _ := jobState(t, c.home, id); state != "running" {
			t.Errorf("job %s is %s when start has returned and the bot has answered, want running", id, state)
		}
		if got := c.results(t)[0]; !strings.HasPrefix(got, "Job "+id+" is running in ") {
			t.Errorf("start's result %q, want it to give the job's id", got)
		}

		close(release)
		c.ended(t, 3)
		equal(t, "the report", jobIn(t, c.home, id, "done"), _success)
		equal(t, "the job's commit", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
		equal(t, "main", gitIn(t, c.repo, "rev-parse", "main"), before)
		equal(t, "main's files", gitIn(t, c.repo, "ls-tree", "--name-only", "main"), "r.txt")
		equal(t, "the worktree's file", readFile(t, filepath.Join(worktreeOf(c.home, id), "a.txt")), "hi\n")
		tree, err := filepath.EvalSymlinks(worktreeOf(c.home, id))
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "the worktrees", gitIn(t, c.repo, "worktree", "list", "--porcelain"),
			"worktree "+c.repo+"\nHEAD "+before+"\nbranch refs/heads/main\n\nworktree "+tree+
				"\nHEAD "+gitIn(t, c.repo, "rev-parse", "reef/"+id)+"\nbranch refs/heads/reef/"+id)
	})

	t.Run("jobs.2 start's result names the repo and its path", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("G2", commits(), finishes(_success))
		c.verifier("G2", passes())
		c.say("fix it", startCall("G2 fix it", c.repo))
		c.wakes("Done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		equal(t, "start's result", c.results(t)[0], fmt.Sprintf("Job %s is running in %s (%s). It works in its own "+
			"branch reef/%[1]s and never pushes: Reef pushes the branch and opens a draft pull request once the "+
			"verifier passes it. Read its progress with jobs.", id, filepath.Base(c.repo), c.repo))
	})

	t.Run("jobs.3 a retried run gets the same job back and starts no second one", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t, _retryEnv...)
		release := make(chan struct{})
		c.job("G3", commits(), holds(release))
		c.verifier("G3", passes())
		// The run's second model call fails, so reefd runs the same message again, and the bot starts the job again, its goal spaced differently.
		c.fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__jobs__start", Input: startCall("G3 once", c.repo).input}},
			fakeapi.Reply{Match: _bot, Status: http.StatusInternalServerError},
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__jobs__start", Input: startCall(" G3  once\n", c.repo).input}},
			fakeapi.Reply{Match: _bot, Text: "Done."},
		)
		c.r.send(t, "m1", "do it once")
		c.ended(t, 2)
		id := c.soleJob(t)
		again := fmt.Sprintf("Job %s was already started from this message (running); no new job.", id)
		if got := c.requests(again); len(got) == 0 {
			t.Errorf("the retried run was not told %q", again)
		}
		if ids := jobIDs(t, c.home); len(ids) != 1 {
			t.Errorf("jobs %v, want only %s", ids, id)
		}
		c.wakes("The job is done.")
		close(release)
		c.ended(t, 3)
		jobIn(t, c.home, id, "done")
	})

	t.Run("jobs.4 at most 3 jobs run at once; a 4th is queued, start says so, and it starts when one ends", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		repos := []string{c.repo, newRepo(t), newRepo(t), newRepo(t)}
		var releases []chan struct{}
		var calls []call
		for i, repo := range repos {
			release := make(chan struct{})
			releases = append(releases, release)
			marker := fmt.Sprintf("Q%d", i+1)
			c.job(marker, commits(), holds(release))
			c.verifier(marker, passes())
			calls = append(calls, startCall(marker+" work", repo))
		}
		c.say("four jobs", calls...)
		c.ended(t, 2)
		ids := c.jobsStarted(t, 4)
		for i, want := range []string{"running", "running", "running", "queued"} {
			if state, _ := jobState(t, c.home, ids[i]); state != want {
				t.Errorf("job %d is %s, want %s", i+1, state, want)
			}
		}
		got := c.results(t)
		if len(got) != 4 || !strings.HasPrefix(got[3], fmt.Sprintf("Job %s is queued in %s (%s) (3 jobs are already running; it starts when one ends). ",
			ids[3], filepath.Base(repos[3]), repos[3])) {
			t.Errorf("start's results %q, want the 4th to say it is queued", got)
		}
		if n := len(c.requests("Goal: Q4")); n != 0 {
			t.Errorf("the queued job made %d model calls before a slot was free", n)
		}

		c.wakes("One is done.")
		close(releases[0])
		c.ended(t, 3)
		c.jobCalled(t, "Q4", 1)
		for i, want := range []string{"done", "running", "running", "running"} {
			if state, _ := jobState(t, c.home, ids[i]); state != want {
				t.Errorf("after the first ended, job %d is %s, want %s", i+1, state, want)
			}
		}
		for i := 1; i < 4; i++ {
			c.wakes("Another is done.")
			close(releases[i])
			c.ended(t, 3+i)
			jobIn(t, c.home, ids[i], "done")
		}
	})

	t.Run("jobs.5 a job runs on the job model with the owner's Claude Code settings, in auto mode in the sandbox, with none of the bot's tools or servers", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		const marker = "PINEAPPLE-7"
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "CLAUDE.md"), "Always remember "+marker+".\n")
		if res := request(t, c.r.client, http.MethodPut, c.r.url+"/api/coding", `{"jobModel":"opus","verifierModel":"haiku"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("set the models: %d", res.StatusCode)
		}
		c.job("G5", commits(), finishes(_success))
		c.verifier("G5", passes())
		c.say("look around", startCall("G5 look", c.repo))
		c.wakes("Done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")

		req := c.requests("Goal: G5")[0]
		if got := modelOf(t, req); !strings.HasPrefix(got, "claude-opus") {
			t.Errorf("the job ran on %s, want opus", got)
		}
		names := slices.DeleteFunc(toolNames(t, req), func(name string) bool { return name == "DeferredToolPlaceholder" })
		slices.Sort(names)
		equal(t, "the job's tools", strings.Join(names, ","), "Bash,Edit,Glob,Grep,Read,Write")
		if !bytes.Contains(req, []byte(marker)) {
			t.Errorf("the job's request lacks the owner's CLAUDE.md")
		}
		if bot := c.requests(_bot)[0]; bytes.Contains(bot, []byte(marker)) || !strings.HasPrefix(modelOf(t, bot), "claude-sonnet") {
			t.Errorf("the bot's request holds the job's settings or model %s", modelOf(t, bot))
		}
		if log := jobLog(t, c.home, id); !regexp.MustCompile(`init model=claude-opus\S* mode=auto tools=Bash,Edit,Glob,Grep,Read,Write\n`).MatchString(log) {
			t.Errorf("the job's log lacks its init line:\n%s", log)
		}
	})

	t.Run("jobs.6 start and follow_up in a run with no owner message are refused and start nothing", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		release := make(chan struct{})
		c.job("G6", commits(), holds(release))
		c.verifier("G6", passes())
		c.say("go", startCall("G6 go", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		// The job's end runs the bot with no message from the owner.
		c.fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_w1", Name: "mcp__jobs__start", Input: startCall("G6 again", c.repo).input}},
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_w2", Name: "mcp__jobs__follow_up", Input: followUpCall(id, "more").input}},
			fakeapi.Reply{Match: _bot, Text: "Noted."},
		)
		close(release)
		c.ended(t, 3)
		got := c.results(t)
		if len(got) != 2 || got[0] != _noOwner || got[1] != _noOwnerFollowUp {
			t.Errorf("the job-end run was told %q, want the refusals of start and follow_up", got)
		}
		if ids := jobIDs(t, c.home); len(ids) != 1 {
			t.Errorf("jobs %v, want only %s", ids, id)
		}
	})

	t.Run("jobs.7 start with a full path to a git repo saves it, named for its folder, and a later start with that name finds it", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("G7a", commits(), finishes(_success))
		c.verifier("G7a", passes())
		c.job("G7b", commits(), finishes(_success))
		c.verifier("G7b", passes())
		if got := repoList(t, c.r); len(got) != 0 {
			t.Fatalf("repos before any start: %+v", got)
		}

		c.say("first", startCall("G7a first", c.repo))
		c.wakes("First done.")
		c.ended(t, 3)
		repos := repoList(t, c.r)
		if len(repos) != 1 || repos[0].Name != filepath.Base(c.repo) || repos[0].Path != c.repo {
			t.Fatalf("repos after a start by path: %+v, want %s at %s", repos, filepath.Base(c.repo), c.repo)
		}

		c.say("second", startCall("G7b second", filepath.Base(c.repo)))
		c.wakes("Second done.")
		c.ended(t, 6)
		ids := c.jobsStarted(t, 2)
		want := fmt.Sprintf("Job %s is running in %s (%s). ", ids[1], filepath.Base(c.repo), c.repo)
		if got := c.results(t)[0]; !strings.HasPrefix(got, want) {
			t.Errorf("start by name: %q, want it to begin %q", got, want)
		}
		if got := repoList(t, c.r); len(got) != 1 {
			t.Errorf("repos after a start by name: %+v, want the one", got)
		}

		res := request(t, c.r.client, http.MethodDelete, fmt.Sprintf("%s/api/repos/%d", c.r.url, repos[0].ID), "")
		if res.StatusCode != http.StatusNoContent {
			t.Errorf("DELETE the repo: %d", res.StatusCode)
		}
		if got := repoList(t, c.r); len(got) != 0 {
			t.Errorf("repos after Remove: %+v", got)
		}
		res = request(t, c.r.client, http.MethodDelete, fmt.Sprintf("%s/api/repos/%d", c.r.url, repos[0].ID), "")
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("DELETE a repo twice: %d, want 404", res.StatusCode)
		}
	})

	t.Run("jobs.8 an unknown name is refused with the known names, as is a path that isn't a git repo, and nothing starts or is saved", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		seedRepo(t, c.home, "beta", newRepo(t))
		seedRepo(t, c.home, "alpha", c.repo)
		plain, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		inside := filepath.Join(c.repo, "sub")
		if err := os.Mkdir(inside, 0o755); err != nil {
			t.Fatal(err)
		}
		fresh := newRepo(t)
		c.say("try some", startCall("G8 x", "gamma"), startCall("G8 x", plain), startCall("G8 x", inside),
			startCall("G8 x", "/no/such/folder"), startWith("G8 x", fresh, map[string]any{"ref": "nope"}))
		c.ended(t, 2)
		got := c.results(t)
		if len(got) != 5 || !strings.HasPrefix(got[4], "can't use ref nope in "+fresh+": ") {
			t.Fatalf("results %q, want the bad ref refused last", got)
		}
		got = got[:4]
		want := []string{
			"There is no repo named gamma. Known repos: alpha, beta. Ask the owner which one, or for the full path of a new one; don't use another repo.",
			plain + " is not the top folder of a git repository. Ask the owner for the repo's full path.",
			inside + " is not the top folder of a git repository. Ask the owner for the repo's full path.",
			"/no/such/folder is not a folder on this Mac. Ask the owner for the repo's full path.",
		}
		if !slices.Equal(got, want) {
			t.Errorf("results:\n%q\nwant:\n%q", got, want)
		}
		if ids := jobIDs(t, c.home); len(ids) != 0 {
			t.Errorf("jobs %v, want none", ids)
		}
		if got := repoList(t, c.r); len(got) != 2 {
			t.Errorf("repos %+v, want only the two saved: a refused start saves no repo", got)
		}

		d := newCoder(t)
		d.say("try one", startCall("G8 x", "gamma"))
		d.ended(t, 2)
		equal(t, "the answer with no repo known", d.results(t)[0],
			"There is no repo named gamma: none is known yet. Ask the owner for the repo's full path; don't use another repo.")
	})

	t.Run("jobs.9 with two saved repos of one name the name is refused and the path is asked for", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		var paths []string
		for _, parent := range []string{t.TempDir(), t.TempDir()} {
			dir := filepath.Join(parent, "app")
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			resolved, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			seedRepo(t, c.home, "app", newRepoAt(t, resolved))
			paths = append(paths, resolved)
		}
		c.job("G9", commits(), finishes(_success))
		c.verifier("G9", passes())
		c.say("fix app", startCall("G9 x", "app"), startCall("G9 x", paths[1]))
		c.wakes("Done.")
		c.ended(t, 3)
		got := c.results(t)
		equal(t, "the answer to the name", got[0],
			"Two repos are named app ("+paths[0]+", "+paths[1]+"). Use the full path of the one you mean.")
		id := c.soleJob(t)
		if want := fmt.Sprintf("Job %s is running in app (%s). ", id, paths[1]); !strings.HasPrefix(got[1], want) {
			t.Errorf("the answer to the path: %q, want it to begin %q", got[1], want)
		}
		if got := repoList(t, c.r); len(got) != 2 {
			t.Errorf("repos %+v, want the two saved and no third", got)
		}
	})

	t.Run("jobs.10 start's description is fixed text, the same whatever repos are saved", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.say("hello")
		c.ended(t, 2)
		seedRepo(t, c.home, "alpha", c.repo)
		seedRepo(t, c.home, "beta", newRepo(t))
		c.say("hello again")
		c.ended(t, 4)
		reqs := c.requests(_bot)
		before, after := toolDescription(t, reqs[0], "mcp__jobs__start"), toolDescription(t, reqs[len(reqs)-1], "mcp__jobs__start")
		if before == "" || before != after {
			t.Errorf("start's description changed with the repos:\n%q\n%q", before, after)
		}
		if strings.Contains(after, "alpha") || strings.Contains(after, "beta") || strings.Contains(after, c.repo) {
			t.Errorf("start's description names a saved repo: %q", after)
		}
	})

	t.Run("jobs.11 a bot with Coding Off has no job tools; Explore only can't start a code job; Code can; a new bot is Off", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingOff)
		other := c.r.create(t, "Other")
		for _, b := range c.r.bots(t) {
			if b.ID == other && b.Coding != api.CodingOff {
				t.Errorf("a new bot's Coding is %q, want off", b.Coding)
			}
		}

		c.say("hi")
		c.ended(t, 2)
		if got := jobTools(t, c.requests(_bot)[0]); len(got) != 0 {
			t.Errorf("a bot with Coding Off has the tools %v", got)
		}

		c.coding(api.CodingExplore)
		c.say("code it", startCall("G11 x", c.repo))
		c.ended(t, 4)
		reqs := c.requests(_bot)
		if got := jobTools(t, reqs[len(reqs)-1]); !slices.Equal(got, _allJobTools) {
			t.Errorf("a bot with Explore has the tools %v, want %v", got, _allJobTools)
		}
		equal(t, "a code start by an Explore bot", c.results(t)[0], "This bot can start explore jobs only, not code jobs. "+
			"Tell the owner it can start code jobs once its Coding is set to Code and explore in its Profile.")
		if ids := jobIDs(t, c.home); len(ids) != 0 {
			t.Errorf("jobs %v, want none", ids)
		}

		c.coding(api.CodingCode)
		c.job("G11", commits(), finishes(_success))
		c.verifier("G11", passes())
		c.say("code it", startCall("G11 x", c.repo))
		c.wakes("Done.")
		c.ended(t, 7)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
	})

	t.Run("jobs.12 a change of a bot's Coding applies from its next run", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingOff)
		release := make(chan struct{})
		c.sayUntil(release, "first")
		answering(t, c.fake, 1)
		c.coding(api.CodingCode)
		close(release)
		c.ended(t, 2)
		c.say("second")
		c.ended(t, 4)
		reqs := c.requests(_bot)
		if got := jobTools(t, reqs[0]); len(got) != 0 {
			t.Errorf("the run open when Coding changed has the tools %v", got)
		}
		if got := jobTools(t, reqs[len(reqs)-1]); !slices.Equal(got, _allJobTools) {
			t.Errorf("the next run has the tools %v, want %v", got, _allJobTools)
		}
	})

	t.Run("jobs.13 stop on a running or queued job gives stopped, stores no event and wakes nothing; nothing later overwrites stopped", func(t *testing.T) {
		t.Parallel()
		c, ids := crowd(t, "S")
		before := len(processes(t, c.r.bin))
		if before == 0 {
			t.Fatal("the check finds no engine while three jobs run")
		}
		c.say("stop two", stopCall(ids[3]), stopCall(ids[0]))
		c.ended(t, 4)
		got := c.results(t)
		want := []string{"Job " + ids[3] + " is stopped.", "Job " + ids[0] + " is stopped."}
		if !slices.Equal(got, want) {
			t.Errorf("stop's results %q, want %q", got, want)
		}
		for _, id := range []string{ids[3], ids[0]} {
			state, report := jobState(t, c.home, id)
			if state != "stopped" || !regexp.MustCompile(`^No report from the job \(the owner stopped it\)\. Last activity: none\. This run took \d+s\.$`).MatchString(report) {
				t.Errorf("job %s is %s with the report %q after stop", id, state, report)
			}
		}
		for end := time.Now().Add(10 * time.Second); len(processes(t, c.r.bin)) >= before; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the stopped job's engine is still there: %q", processes(t, c.r.bin))
			}
		}
		if events := jobEvents(t, c.home); len(events) != 0 {
			t.Errorf("job events %q after stop, want none", events)
		}
		for _, id := range []string{ids[3], ids[0]} {
			if state, _ := jobState(t, c.home, id); state != "stopped" {
				t.Errorf("job %s is %s once its engine is gone, want stopped", id, state)
			}
		}
		if n := len(c.requests("Goal: S4")); n != 0 {
			t.Errorf("the stopped queued job made %d model calls", n)
		}
		if state, _ := jobState(t, c.home, ids[1]); state != "running" {
			t.Errorf("the job left alone is %s, want running", state)
		}
	})

	t.Run("jobs.14 a job silent for the stuck time is stopped and ends stuck", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t, "REEF_JOB_STUCK=2s")
		c.job("T14", held())
		c.say("go", startCall("T14 x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_look", Name: "mcp__jobs__jobs", Input: toolInput(map[string]any{"id": id})}},
			fakeapi.Reply{Match: _bot, Text: "It got stuck."},
		)
		c.ended(t, 3)
		report := jobIn(t, c.home, id, "stuck")
		if !regexp.MustCompile(`^No report from the job \(no message for 2s, so it was stopped\)\. Last activity: none\. This run took \d+s\.$`).MatchString(report) {
			t.Errorf("the report %q", report)
		}
		if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + wakeEnded(id, "stuck")}) {
			t.Errorf("job events %q", events)
		}
		if got := c.results(t)[0]; !strings.Contains(got, id+": stuck (run 1)") || !strings.Contains(got, "report:\n"+report) {
			t.Errorf("jobs showed %q, want the stuck state and the report", got)
		}
	})

	t.Run("jobs.15 a job past its minutes or dollar limit ends limited", func(t *testing.T) {
		t.Parallel()

		t.Run("minutes", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.job("L15", held())
			c.say("go", limitCall("L15 x", c.repo, map[string]any{"minutes": 0.03}))
			c.wakes("It ran out of time.")
			c.ended(t, 3)
			id := c.soleJob(t)
			report := jobIn(t, c.home, id, "limited")
			if !regexp.MustCompile(`^No report from the job \(its 0\.03 minute limit passed\)\. Last activity: none\. This run took \d+s\.$`).MatchString(report) {
				t.Errorf("the report %q", report)
			}
			if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + wakeEnded(id, "limited")}) {
				t.Errorf("job events %q", events)
			}
		})

		t.Run("dollars", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			dear := commits()
			dear.Usage = map[string]int{"input_tokens": 5_000_000}
			c.job("L15d", dear)
			c.say("go", limitCall("L15d x", c.repo, map[string]any{"usd": 0.01}))
			c.wakes("It ran out of money.")
			c.ended(t, 3)
			id := c.soleJob(t)
			report := jobIn(t, c.home, id, "limited")
			if !regexp.MustCompile(`^No report from the job \(its cost limit was reached\)\. Last activity: .+\. This run took \d+s\.$`).MatchString(report) {
				t.Errorf("the report %q", report)
			}
		})
	})

	t.Run("jobs.16 a job that was cut off ends with our code's report, shown by jobs", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("C16", held())
		c.say("go", startCall("C16 x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "C16", 1)
		c.say("stop it, then show me", stopCall(id), jobsCall(map[string]any{"id": id}))
		c.ended(t, 4)
		got := c.results(t)
		if len(got) != 2 {
			t.Fatalf("results %q", got)
		}
		_, report := jobState(t, c.home, id)
		if !strings.HasPrefix(report, "No report from the job (the owner stopped it). Last activity: none. This run took ") ||
			!strings.Contains(got[1], id+": stopped (run 1)") || !strings.Contains(got[1], "report:\n"+report) {
			t.Errorf("the report %q, and jobs showed %q", report, got[1])
		}
	})

	t.Run("jobs.17 a reefd restart while a job runs resumes its same session, its log saying it was interrupted, and the job goes on to its end", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("R17", commits(), held())
		c.say("go", startCall("R17 x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "R17", 2) // its commit is made and it waits on the model
		var session string
		if err := openDB(t, c.home).QueryRow("SELECT session_id FROM jobs WHERE id = ?", id).Scan(&session); err != nil || session == "" {
			t.Fatalf("the job's session %q: %v", session, err)
		}

		c.r.kill(t)
		c.job("R17", finishes(_success))
		c.verifier("R17", passes())
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		c.ended(t, 3)

		equal(t, "the report", jobIn(t, c.home, id, "done"), _success)
		log := jobLog(t, c.home, id)
		if want := fmt.Sprintf("reefd restarted: interrupted, resuming %q\n", session); !strings.Contains(log, want) {
			t.Errorf("the job's log lacks %q:\n%s", want, log)
		}
		var after string
		if err := openDB(t, c.home).QueryRow("SELECT session_id FROM jobs WHERE id = ?", id).Scan(&after); err != nil || after != session {
			t.Errorf("the session is %q after the restart, want %q (%v)", after, session, err)
		}
		reqs := c.requests("Goal: R17")
		if len(reqs) != 3 {
			t.Fatalf("the job made %d model calls, want 3", len(reqs))
		}
		texts := userTexts(t, reqs[2])
		if len(texts) != 2 || !strings.Contains(texts[0], "Goal: R17 x") {
			t.Errorf("the resumed request's messages %q, want the job's brief and then the restart", texts)
		}
		resumed(t, texts, 2, _restarted)
		equal(t, "the job's commits", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
	})

	t.Run("jobs.18 a blocked report gives needs_input and wakes the bot with the waiting line", func(t *testing.T) {
		t.Parallel()
		c, id := blockedJob(t, "B18")
		equal(t, "the report", jobIn(t, c.home, id, "needs_input"), _blocked)
		line := fmt.Sprintf("[Job %s is waiting for Sam's answer. Read it with jobs before telling Sam.]", id)
		if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + line}) {
			t.Errorf("job events %q", events)
		}
		equal(t, "what the bot was told", c.heard(t), line)
	})

	t.Run("jobs.19 follow_up resumes the job's session with the owner's words, and its end wakes the bot again", func(t *testing.T) {
		t.Parallel()
		c, id := blockedJob(t, "B19")
		c.job("B19", commits(), finishes(_success))
		c.verifier("B19", passes())
		c.say("use main", followUpCall(id, "use main"))
		c.wakes("It finished.")
		c.ended(t, 6)
		equal(t, "follow_up's result", c.results(t)[0], "Job "+id+" is running again (run 2) with your message.")
		equal(t, "the report", jobIn(t, c.home, id, "done"), _success)
		reqs := c.requests("Goal: B19")
		if len(reqs) != 3 {
			t.Fatalf("the job made %d model calls, want 3: its blocked report, the follow-up's commit and its report", len(reqs))
		}
		resumed(t, userTexts(t, reqs[1]), 2, "use main\n\n"+_reportRule)
		events := jobEvents(t, c.home)
		if want := []string{
			id + ":1 [Job " + id + " is waiting for Sam's answer. Read it with jobs before telling Sam.]",
			id + ":2 " + wakeEnded(id, "done"),
		}; !slices.Equal(events, want) {
			t.Errorf("job events %q, want %q", events, want)
		}
		equal(t, "what the bot was told", c.heard(t), wakeEnded(id, "done"))
	})

	t.Run("jobs.20 follow_up is refused while the job is running or queued, and for a code job whose worktree is gone", func(t *testing.T) {
		t.Parallel()
		c, ids := crowd(t, "F")
		c.say("more", followUpCall(ids[0], "more"), followUpCall(ids[3], "more"))
		c.ended(t, 4)
		got := c.results(t)
		want := []string{
			"Job " + ids[0] + " is running. Wait for it to end, or stop it first.",
			"Job " + ids[3] + " hasn't started yet (queued).",
		}
		if !slices.Equal(got, want) {
			t.Errorf("follow_up's results %q, want %q", got, want)
		}

		d, id := blockedJob(t, "F20")
		if err := os.RemoveAll(worktreeOf(d.home, id)); err != nil {
			t.Fatal(err)
		}
		d.say("go on", followUpCall(id, "use main"))
		d.ended(t, 5)
		equal(t, "follow_up with the worktree gone", d.results(t)[0], "Job "+id+"'s worktree is gone (removed after its job "+
			"ended), so it can't continue. Start a new job.")
		if state, _ := jobState(t, d.home, id); state != "needs_input" {
			t.Errorf("the job is %s after the refused follow_up, want needs_input", state)
		}
	})

	t.Run("jobs.21 every end but stopped stores one job event and wakes the bot; jobs ending together give one run, in the chat's session, with one line each", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		var releases []chan struct{}
		var calls []call
		for i, repo := range []string{c.repo, newRepo(t), newRepo(t)} {
			release := make(chan struct{})
			releases = append(releases, release)
			marker := fmt.Sprintf("E%d", i+1)
			c.job(marker, commits(), holds(release))
			c.verifier(marker, passes())
			calls = append(calls, startCall(marker+" work", repo))
		}
		// The bot's run stays open while the jobs end, so their three ends wait for one run.
		botRelease := make(chan struct{})
		c.sayUntil(botRelease, "three jobs", calls...)
		c.wakes("All three are done.")
		ids := c.jobsStarted(t, 3)
		for i, release := range releases {
			c.jobCalled(t, fmt.Sprintf("E%d", i+1), 1)
			close(release)
			jobIn(t, c.home, ids[i], "done")
		}
		close(botRelease)
		snap := c.ended(t, 3)

		var lines []string
		var events []string
		for _, id := range ids {
			lines = append(lines, wakeEnded(id, "done"))
			events = append(events, id+":1 "+wakeEnded(id, "done"))
		}
		if got := jobEvents(t, c.home); !slices.Equal(got, events) {
			t.Errorf("job events %q, want %q", got, events)
		}
		reqs := c.requests(_bot)
		if len(reqs) != 5 {
			t.Fatalf("the bot made %d model calls, want 5: its run (three starts and a reply) and one run for all three ends", len(reqs))
		}
		resumed(t, userTexts(t, reqs[4]), 2, strings.Join(lines, "\n"))
		var badges []api.JobBadge
		for _, id := range ids {
			badges = append(badges, api.JobBadge{ID: id, State: "done"})
		}
		if got := snap.Messages[2].Jobs; !slices.Equal(got, badges) || len(snap.Messages[1].Jobs) != 0 || len(snap.Messages[0].Jobs) != 0 {
			t.Errorf("badges: %+v on the reply to the ends, %+v on the first reply; want %+v on the first alone",
				snap.Messages[2].Jobs, snap.Messages[1].Jobs, badges)
		}
	})

	t.Run("jobs.23 jobs lists a line per job, or shows one job; part diff and log page; the log is jobs/<id>.log in the home", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		base := gitIn(t, c.repo, "rev-parse", "main")
		release := make(chan struct{})
		c.job("P23", bash("toolu_big", "yes 0123456789012345678901234567890123456789012345678901234567890123456789012345678 | "+
			"head -n 500 > big.txt && git add big.txt && git commit -qm 'Add big.txt'"), holds(release))
		c.verifier("P23", passes())
		c.say("go", startCall("P23 big file", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "P23", 2) // its commit is made

		raw, err := exec.Command("git", "-C", c.repo, "diff", base+"...refs/heads/reef/"+id).Output()
		if err != nil {
			t.Fatal(err)
		}
		diff := string(raw)
		if len(diff) < 2*16_000 {
			t.Fatalf("the diff is %d characters, want more than two pages", len(diff))
		}
		first := strings.LastIndex(diff[:16_000], "\n") + 1
		second := first + strings.LastIndex(diff[first:first+16_000], "\n") + 1
		page := func(from, to int, more bool) string {
			if !more {
				return diff[from:to] + fmt.Sprintf(`paging: {"has_more":false,"total_chars":%d}`, len(diff))
			}
			return diff[from:to] + _more + fmt.Sprintf(`paging: {"has_more":true,"next_cursor":"%d","total_chars":%d}`, to, len(diff))
		}
		for i, in := range []map[string]any{
			{},
			{"id": id},
			{"id": id, "part": "diff"},
			{"id": id, "part": "diff", "cursor": strconv.Itoa(first)},
			{"id": id, "part": "diff", "cursor": "abc"},
			{"id": id, "part": "log"},
			{"id": "jnone"},
		} {
			c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{
				ID: fmt.Sprintf("toolu_read_%d", i), Name: "mcp__jobs__jobs", Input: toolInput(in)}})
		}
		c.fake.Queue(fakeapi.Reply{Match: _bot, Text: "Read them."})
		close(release)
		c.ended(t, 3)
		got := c.results(t)
		if len(got) != 7 {
			t.Fatalf("%d results, want 7: %q", len(got), got)
		}

		if !regexp.MustCompile(`^- ` + id + ` done: P23 big file \(\d+s ago\)$`).MatchString(got[0]) {
			t.Errorf("the list %q", got[0])
		}
		shown := regexp.MustCompile(`^` + id + `: done \(run 1\)\ngoal: P23 big file\nbranch reef/` + id + ` in ` + regexp.QuoteMeta(c.repo) +
			`, from ` + base[:12] + `\ncreated \d+s ago; last event \d+s ago; cost \$\d+\.\d{4}\nlast activity: verifying\n` +
			`report:\n` + regexp.QuoteMeta(_success) + `\nverdict: pass\nverifier:\n## Verdict\npass\nIt does what was asked\.` +
			`\npush: not pushed: the repo has no origin remote\nReport to the owner only what this shows; don't claim more than the report and state say\.$`)
		if !shown.MatchString(got[1]) {
			t.Errorf("the job shown:\n%s", got[1])
		}
		equal(t, "the first page of the diff", got[2], page(0, first, true))
		equal(t, "the second page of the diff", got[3], page(first, second, true))
		equal(t, "a bad cursor", got[4], `bad cursor "abc": use the next_cursor of the last page`)
		equal(t, "the log", got[5], jobLog(t, c.home, id))
		equal(t, "an unknown job", got[6], "no job jnone")
	})

	t.Run("jobs.24 a success report is verified: done with verdict pass and every check at exit 0, shown by jobs", func(t *testing.T) {
		t.Parallel()
		c, tmp := newVerified(t)
		c.job("V24", commits(), finishes(_success))
		c.verifier("V24", bash("toolu_v1", "test -f a.txt"), bash("toolu_v2", "cat a.txt"), bash("toolu_v3", "pwd"),
			finishes("## Verdict\npass\nBoth checks exited 0."))
		c.say("add a.txt", startWith("V24 add a.txt", c.repo, map[string]any{
			"check": []string{"test -f a.txt", "cat a.txt"}, "done_when": []string{"a.txt exists"}}))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")

		found := verdictOf(t, c.home, id)
		equal(t, "the verdict", found.verdict, "pass")
		equal(t, "the checks", found.checks, `[{"command":"test -f a.txt","exit":0},{"command":"cat a.txt","exit":0}]`)
		equal(t, "the verifier's summary", found.verifier, "## Verdict\npass\nBoth checks exited 0.")
		if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + wakeEnded(id, "done")}) {
			t.Errorf("job events %q", events)
		}
		reqs := c.requests("You verify another agent's work")
		if len(reqs) != 4 || !strings.HasPrefix(modelOf(t, reqs[0]), "claude-opus") ||
			!strings.HasPrefix(modelOf(t, c.requests("Goal: V24")[0]), "claude-sonnet") {
			t.Errorf("the verifier made %d model calls, on %s; want 4 on opus, the job on sonnet", len(reqs), modelOf(t, reqs[0]))
		}
		want := "You verify another agent's work on this goal: V24 add a.txt\n\n" +
			"You are in a checkout of its commit " + gitIn(t, c.repo, "rev-parse", "reef/"+id)[:12] +
			". Never edit a file and never commit.\n\n" +
			"First run every one of these commands exactly as written, each in its own Bash call, before anything else:\n" +
			"- test -f a.txt\n- cat a.txt\n\n" +
			"Then check that each of these lines is true:\n- a.txt exists\n\n" +
			"End your final message with ## Verdict, then on its own line pass, fail or blocked (blocked when you " +
			"couldn't run or see what you needed), then what you ran and saw."
		if got := strings.Join(userTexts(t, reqs[0]), "\n"); !strings.Contains(got, want) {
			t.Errorf("the verifier was asked %q, want it to hold %q", got, want)
		}
		log := jobLog(t, c.home, id)
		if !strings.Contains(log, "verifier Bash cat a.txt\n") || !strings.Contains(log, "  verifier -> hi\n") {
			t.Errorf("the verifier did not read the job's commit:\n%s", log)
		}
		if want := "  verifier -> " + filepath.Join(tmp, "reef-verify-"+id+"-1") + "\n"; !strings.Contains(log, want) {
			t.Errorf("the verifier did not work in %s, so the check that its checkout is gone proves nothing:\n%s", want, log)
		}
		noVerifierCheckout(t, c, tmp)
		got := c.shown(t, id, 3)
		if !strings.Contains(got, "\nverdict: pass\nchecks:\n- test -f a.txt: exit 0\n- cat a.txt: exit 0\nverifier:\n## Verdict\npass\n"+
			"Both checks exited 0.\npush: not pushed: the repo has no origin remote\nReport to the owner only") {
			t.Errorf("jobs showed %q", got)
		}
	})

	t.Run("jobs.25 a job whose check exits non-zero is failed, even when its report says success", func(t *testing.T) {
		t.Parallel()
		c, tmp := newVerified(t)
		c.job("V25", commits(), finishes(_success))
		c.verifier("V25", bash("toolu_v1", "false"), finishes("## Verdict\npass\nLooks fine to me."))
		c.say("add a.txt", startWith("V25 add a.txt", c.repo, map[string]any{"check": []string{"false"}}))
		c.wakes("It failed.")
		c.ended(t, 3)
		id := c.soleJob(t)
		equal(t, "the job's report", jobIn(t, c.home, id, "failed"), _success)
		found := verdictOf(t, c.home, id)
		equal(t, "the verdict", found.verdict, "fail")
		equal(t, "the checks", found.checks, `[{"command":"false","exit":1}]`)
		equal(t, "the error", found.err, `check "false" exited 1; verifier verdict fail`)
		if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + wakeEnded(id, "failed")}) {
			t.Errorf("job events %q", events)
		}
		if got := c.shown(t, id, 3); !strings.Contains(got, "\nerror: check \"false\" exited 1; verifier verdict fail\n") ||
			!strings.Contains(got, "\nverdict: fail\nchecks:\n- false: exit 1\n") {
			t.Errorf("jobs showed %q", got)
		}
		noVerifierCheckout(t, c, tmp)
	})

	t.Run("jobs.26 a verifier that can't run a check gives blocked, never done", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name   string
			verify []fakeapi.Reply
			want   string
		}{
			{"it says it could not", []fakeapi.Reply{bash("toolu_v1", "ls"),
				finishes("## Verdict\nblocked\nI could not run test -f a.txt.")},
				"## Verdict\nblocked\nI could not run test -f a.txt.\nCheck never ran: test -f a.txt"},
			{"it says pass without running it", []fakeapi.Reply{finishes("## Verdict\npass\nThe file is there.")},
				"## Verdict\npass\nThe file is there.\nCheck never ran: test -f a.txt"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				c := newCoder(t)
				c.job("V26", commits(), finishes(_success))
				c.verifier("V26", tt.verify...)
				c.say("add a.txt", startWith("V26 add a.txt", c.repo, map[string]any{"check": []string{"test -f a.txt"}}))
				c.wakes("It failed.")
				c.ended(t, 3)
				id := c.soleJob(t)
				jobIn(t, c.home, id, "failed")
				found := verdictOf(t, c.home, id)
				equal(t, "the verdict", found.verdict, "blocked")
				equal(t, "the checks", found.checks, `[{"command":"test -f a.txt","exit":null}]`)
				equal(t, "the verifier's summary", found.verifier, tt.want)
				equal(t, "the error", found.err, `check "test -f a.txt" never ran; verifier verdict blocked`)
				if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + wakeEnded(id, "failed")}) {
					t.Errorf("job events %q", events)
				}
				if got := c.shown(t, id, 3); !strings.Contains(got, "\nverdict: blocked\nchecks:\n- test -f a.txt: never ran\n") {
					t.Errorf("jobs showed %q", got)
				}
			})
		}
	})

	t.Run("jobs.27 a verifier model equal to the job model gives blocked, said in jobs", func(t *testing.T) {
		t.Parallel()
		c, tmp := newVerified(t)
		// Settings refuses equal models, so the rows are written as an older Reef might have left them.
		if _, err := openDB(t, c.home).Exec(`INSERT OR REPLACE INTO settings (key, value)
			VALUES ('job_model', 'haiku'), ('verifier_model', 'haiku')`); err != nil {
			t.Fatal(err)
		}
		c.job("V27", commits(), finishes(_success))
		c.say("add a.txt", startWith("V27 add a.txt", c.repo, map[string]any{"check": []string{"test -f a.txt"}}))
		c.wakes("It failed.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "failed")
		const said = "Not verified: the verifier model is the same as the job model (haiku); the verifier must run on a different model."
		found := verdictOf(t, c.home, id)
		equal(t, "the verdict", found.verdict, "blocked")
		equal(t, "the verifier's summary", found.verifier, said)
		equal(t, "the error", found.err, `check "test -f a.txt" never ran; verifier verdict blocked`)
		if got := c.shown(t, id, 3); !strings.Contains(got, "\nverdict: blocked\nchecks:\n- test -f a.txt: never ran\nverifier:\n"+said+"\n") {
			t.Errorf("jobs showed %q", got)
		}
		if n := len(c.requests("You verify another agent's work")); n != 0 {
			t.Errorf("a verifier made %d model calls on the job's own model", n)
		}
		noVerifierCheckout(t, c, tmp)
	})

	t.Run("jobs.28 a committed change under paths_forbidden fails with no verifier checkout made", func(t *testing.T) {
		t.Parallel()
		c, tmp := newVerified(t)
		c.job("V28", bash("toolu_commit", "mkdir vendor && echo lib > vendor/lib.txt && echo hi > a.txt && "+
			"git add vendor a.txt && git commit -qm 'Add vendor'"), finishes(_success))
		c.say("add a.txt", startWith("V28 add a.txt", c.repo, map[string]any{
			"paths_forbidden": []string{"vendor"}, "check": []string{"test -f a.txt"}}))
		c.wakes("It failed.")
		c.ended(t, 3)
		id := c.soleJob(t)
		equal(t, "the job's report", jobIn(t, c.home, id, "failed"), _success)
		found := verdictOf(t, c.home, id)
		equal(t, "the error", found.err, "changed forbidden paths: vendor/lib.txt")
		if found.verdict != "" || found.checks != "" || found.verifier != "" {
			t.Errorf("verdict %q, checks %q, verifier %q, want none: it was never verified", found.verdict, found.checks, found.verifier)
		}
		if n := len(c.requests("You verify another agent's work")); n != 0 {
			t.Errorf("a verifier made %d model calls on a job that changed a forbidden path", n)
		}
		noVerifierCheckout(t, c, tmp)
		if got := c.shown(t, id, 3); !strings.Contains(got, "\nerror: changed forbidden paths: vendor/lib.txt\n") {
			t.Errorf("jobs showed %q", got)
		}
	})

	t.Run("jobs.29 the verifier has no edit tools and can't commit, branch or tag; a check may write in its checkout", func(t *testing.T) {
		t.Parallel()
		c, tmp := newVerified(t)
		write := func(id, name string) fakeapi.Reply {
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: name, Input: toolInput(map[string]any{
				"file_path": "z.txt", "content": "z", "old_string": "r", "new_string": "z"})}}
		}
		c.job("V29", commits(), finishes(_success))
		c.verifier("V29", write("toolu_w", "Write"), write("toolu_e", "Edit"),
			bash("toolu_b1", "echo changed > r.txt; echo extra > z.txt; git commit --allow-empty -qm x; "+
				"git branch -f reef/x HEAD; git tag x HEAD; git branch -f $(git -C . rev-parse --abbrev-ref HEAD) HEAD"),
			bash("toolu_b2", "cat r.txt; command ls; git status --short; git log --oneline | wc -l; git branch --list 'reef/x'"),
			passes())
		c.say("add a.txt", startWith("V29 add a.txt", c.repo, nil))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		names := slices.DeleteFunc(toolNames(t, c.requests("You verify another agent's work")[0]),
			func(name string) bool { return name == "DeferredToolPlaceholder" })
		slices.Sort(names)
		equal(t, "the verifier's tools", strings.Join(names, ","), "Bash,Glob,Grep,Read")
		log := jobLog(t, c.home, id)
		for _, want := range []string{
			"verifier -> <tool_use_error>Error: No such tool available: Write.",
			"verifier -> <tool_use_error>Error: No such tool available: Edit.",
			"verifier -> Exit code 128 fatal: Unable to create '" + c.repo + "/.git/worktrees/",
			"verifier -> changed a.txt r.txt z.txt M r.txt ", // the files changed
			" z.txt 2\n", // no new commit, no branch reef/x
		} {
			if !strings.Contains(log, want) {
				t.Errorf("the job's log lacks %q:\n%s", want, log)
			}
		}
		equal(t, "the job's commits", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
		equal(t, "the repo's branches", gitIn(t, c.repo, "branch", "--format=%(refname:short)"), "main\nreef/"+id)
		equal(t, "the repo's tags", gitIn(t, c.repo, "tag"), "")
		noVerifierCheckout(t, c, tmp)
	})

	t.Run("jobs.54 a code job whose branch is still at its base fails as committed nothing, with no verifier and no push", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		bare := c.bareRemote()
		gitIn(t, c.repo, "remote", "add", "origin", bare)
		main := gitIn(t, bare, "rev-parse", "main")
		c.job("N54", bash("toolu_edit", "echo hi > a.txt"), finishes(_success))
		c.say("add a.txt", startCall("N54 add a.txt", c.repo))
		c.wakes("It failed.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "failed")
		equal(t, "the error", verdictOf(t, c.home, id).err, "committed nothing: reef/"+id+" is still at its base "+main[:12])
		if n := len(c.requests("You verify another agent's work")); n != 0 {
			t.Errorf("a verifier made %d model calls on a job that committed nothing", n)
		}
		equal(t, "the bare repo", heads(t, bare), "refs/heads/main "+main)
		equal(t, "the pushes it took", pushes(bare), "")
	})

	t.Run("jobs.52 a job's cost is its sessions' and its verifiers' together, across follow-ups", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		dear := func(r fakeapi.Reply) fakeapi.Reply {
			r.Usage = map[string]int{"input_tokens": 100_000}
			return r
		}
		cost := func(id string) float64 {
			var usd float64
			if err := openDB(t, c.home).QueryRow("SELECT usd + verifier_usd FROM jobs WHERE id = ?", id).Scan(&usd); err != nil {
				t.Fatal(err)
			}
			return usd
		}
		c.job("U52", dear(commits()), dear(finishes(_success)))
		c.verifier("U52", dear(passes()))
		c.say("go", startCall("U52 x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		first := cost(id)

		c.job("U52", dear(bash("toolu_c2", "echo b > b.txt && git add b.txt && git commit -qm 'Add b.txt'")), dear(finishes(_success)))
		c.verifier("U52", dear(passes()))
		c.say("go on", followUpCall(id, "go on"))
		c.wakes("It finished.")
		c.ended(t, 6)
		if got := cost(id); math.Abs(got-2*first) > 1e-9 {
			t.Errorf("the job cost $%v after its follow-up, want twice its first $%v: two sessions and two verifiers", got, first)
		}
	})

	t.Run("jobs.49 the verifier loads no settings from the repo it checks: a committed .claude/settings.json reaches the job, not the verifier", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		writeFile(t, filepath.Join(c.repo, ".claude", "settings.json"), `{"env":{"REEF_PROBE_49":"loaded"}}`)
		gitIn(t, c.repo, "add", ".claude")
		gitIn(t, c.repo, "commit", "-qm", "Add settings")
		const probe = "echo probe=${REEF_PROBE_49:-unset}"
		c.job("S49", bash("toolu_job", probe), commits(), finishes(_success))
		c.verifier("S49", bash("toolu_v1", probe), passes())
		c.say("add a.txt", startCall("S49 add a.txt", c.repo))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		log := jobLog(t, c.home, id)
		if !regexp.MustCompile(`\d\d Bash ` + regexp.QuoteMeta(probe) + `\n\S+   -> probe=loaded\n`).MatchString(log) {
			t.Errorf("the job did not get the committed settings, so the verifier's probe proves nothing:\n%s", log)
		}
		if !regexp.MustCompile(`verifier Bash ` + regexp.QuoteMeta(probe) + `\n\S+   verifier -> probe=unset\n`).MatchString(log) {
			t.Errorf("the verifier loaded the committed settings:\n%s", log)
		}
	})

	t.Run("jobs.50 a code job that moves a ref other than its own branch fails, unverified and unpushed; another job's branch may move", func(t *testing.T) {
		t.Parallel()

		t.Run("main moved", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			bare := c.bareRemote()
			gitIn(t, c.repo, "remote", "add", "origin", bare)
			main := gitIn(t, c.repo, "rev-parse", "main")
			c.job("M50", bash("toolu_move", "echo hi > a.txt && git add a.txt && git commit -qm 'Add a.txt' && "+
				"git update-ref refs/heads/main HEAD"), finishes(_success))
			c.say("add a.txt", startCall("M50 add a.txt", c.repo))
			c.wakes("It failed.")
			c.ended(t, 3)
			id := c.soleJob(t)
			jobIn(t, c.home, id, "failed")
			moved := gitIn(t, c.repo, "rev-parse", "main")
			equal(t, "the error", verdictOf(t, c.home, id).err, "it moved refs other than its own branch (Reef did not put "+
				"them back): refs/heads/main ("+main[:12]+" -> "+moved[:12]+")")
			if n := len(c.requests("You verify another agent's work")); n != 0 {
				t.Errorf("a verifier made %d model calls on a job that moved main", n)
			}
			equal(t, "the bare repo", heads(t, bare), "refs/heads/main "+main)
			equal(t, "the pushes it took", pushes(bare), "")
		})

		t.Run("another job's branch moved", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			gitIn(t, c.repo, "branch", "reef/jother")
			release := make(chan struct{})
			c.job("M50b", commits(), holds(release))
			c.verifier("M50b", passes())
			c.say("add a.txt", startCall("M50b add a.txt", c.repo))
			c.wakes("It is done.")
			c.ended(t, 2)
			id := c.soleJob(t)
			c.jobCalled(t, "M50b", 2) // its commit is made
			other := gitIn(t, c.repo, "commit-tree", "-m", "another job's commit", "main^{tree}")
			gitIn(t, c.repo, "update-ref", "refs/heads/reef/jother", other)
			close(release)
			c.ended(t, 3)
			jobIn(t, c.home, id, "done")
		})
	})

	t.Run("jobs.35 an explore job reads the repo folder as it is, with no edit tools and every write denied: no file changes, no branch or worktree, no verifier, no push", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingExplore)
		writeFile(t, filepath.Join(c.repo, "notes.txt"), "TODO-35\n")
		status := gitIn(t, c.repo, "status", "--porcelain")
		equal(t, "the repo before", status, "?? notes.txt")
		head := gitIn(t, c.repo, "rev-parse", "HEAD")
		write := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_write", Name: "Write", Input: toolInput(map[string]any{
			"file_path": filepath.Join(c.repo, "w.txt"), "content": "x"})}}
		c.job("E35",
			bash("toolu_read", "pwd; cat notes.txt"),
			bash("toolu_file", "echo x > z.txt"),
			bash("toolu_branch", "git checkout -q -b nope"),
			bash("toolu_git", "touch .git/x"),
			write,
			finishes(_answers),
		)
		c.say("what does notes say?", exploreCall("E35 look", c.repo))
		c.wakes("One TODO.")
		c.ended(t, 3)
		id := c.soleJob(t)
		equal(t, "the report", jobIn(t, c.home, id, "done"), _answers)
		equal(t, "start's result", c.results(t)[0], "Job "+id+" is running in "+filepath.Base(c.repo)+" ("+c.repo+"). "+
			"It only reads the repo and changes nothing. When it ends you are woken: read its report with jobs "+
			"and answer the owner from it.")

		names := slices.DeleteFunc(toolNames(t, c.requests("Goal: E35")[0]), func(name string) bool { return name == "DeferredToolPlaceholder" })
		slices.Sort(names)
		equal(t, "the job's tools", strings.Join(names, ","), "Bash,Glob,Grep,Read")
		log := jobLog(t, c.home, id)
		for _, want := range []string{"tools=Bash,Glob,Grep,Read\n", c.repo + " TODO-35\n", "No such tool available"} {
			if !strings.Contains(log, want) {
				t.Errorf("the job's log lacks %q:\n%s", want, log)
			}
		}
		if !strings.Contains(log, "Read-only file system") && !strings.Contains(log, "Operation not permitted") {
			t.Errorf("the job's log lacks the refusal of the write to z.txt:\n%s", log)
		}
		equal(t, "git status after", gitIn(t, c.repo, "status", "--porcelain"), status)
		equal(t, "the branches", gitIn(t, c.repo, "branch", "--list"), "* main")
		equal(t, "the repo's worktrees", gitIn(t, c.repo, "worktree", "list", "--porcelain"),
			"worktree "+c.repo+"\nHEAD "+head+"\nbranch refs/heads/main")
		for _, path := range []string{filepath.Join(c.repo, "z.txt"), filepath.Join(c.repo, "w.txt"),
			filepath.Join(c.repo, ".git", "x"), worktreeOf(c.home, id)} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s after the job: %v, want it absent", path, err)
			}
		}
		var branch, base, outcome string
		err := openDB(t, c.home).QueryRow(`SELECT branch, base, COALESCE(verdict, '') || COALESCE(verifier, '') ||
			COALESCE(push, '') FROM jobs WHERE id = ?`, id).Scan(&branch, &base, &outcome)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "the job's branch, base and verifier and push outcomes", branch+"|"+base+"|"+outcome, "|"+head+"|")
		if n := len(c.requests("Goal: E35")); n != 6 {
			t.Errorf("the job made %d model calls, want its 6 and no verifier's", n)
		}
	})

	t.Run("jobs.36 follow_up on an explore job resumes its session", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingExplore)
		c.job("E36", finishes(_answers), finishes(_answers))
		c.say("what does notes say?", exploreCall("E36 look", c.repo))
		c.wakes("One TODO.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		c.say("and who wrote it?", followUpCall(id, "who wrote it?"))
		c.wakes("Nobody says.")
		c.ended(t, 6)
		equal(t, "follow_up's result", c.results(t)[0], "Job "+id+" is running again (run 2) with your message.")
		reqs := c.requests("Goal: E36")
		if len(reqs) != 2 {
			t.Fatalf("the job made %d model calls, want 2", len(reqs))
		}
		resumed(t, userTexts(t, reqs[1]), 2, "who wrote it?\n\n"+_exploreRule)
		events := jobEvents(t, c.home)
		if want := []string{id + ":1 " + wakeEnded(id, "done"), id + ":2 " + wakeEnded(id, "done")}; !slices.Equal(events, want) {
			t.Errorf("job events %q, want %q", events, want)
		}
	})

	t.Run("jobs.37 after an outside read a code start is a card and starts nothing; the click starts one job, however many clicks; an explore start is never a card and runs, even in the card's repo", func(t *testing.T) {
		t.Parallel()
		c := newCoderWith(t, api.CodingCode, &fakeslack.Config{Slack: fakeslack.Default(t)})
		release, exploring := make(chan struct{}), make(chan struct{})
		c.job("K37", commits(), holds(release))
		c.job("L37", holds(exploring))
		c.verifier("K37", passes())
		c.say("read eng, then fix it", slackCall("read_channel", `{"channel_id":"eng"}`), startCall("K37 fix", c.repo),
			exploreCall("L37 look", c.repo))
		snap := c.ended(t, 2)
		looking := c.soleJob(t)
		got := c.results(t)
		if len(got) != 3 || got[1] != _jobHeld || !strings.HasPrefix(got[2], "Job "+looking+" is running in "+filepath.Base(c.repo)+" (") {
			t.Errorf("results %q, want the code start held as a card and the explore job running", got)
		}
		if len(snap.Cards) != 1 {
			t.Fatalf("cards %+v, want one", snap.Cards)
		}
		card := snap.Cards[0]
		if card.Kind != api.CardJob || card.State != api.CardPending || card.Text != "K37 fix" ||
			card.Job == nil || *card.Job != (api.JobChange{Repo: filepath.Base(c.repo), Path: c.repo}) {
			t.Errorf("the card %+v", card)
		}
		if ids := jobIDs(t, c.home); !slices.Equal(ids, []string{looking}) {
			t.Fatalf("jobs %v before the click, want only the explore job %s", ids, looking)
		}

		type clicked struct {
			status int
			card   api.Card
		}
		results := make(chan clicked, 2)
		for range 2 {
			go func() {
				res := request(t, c.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot, card.ID), `{"accept":true}`)
				var done api.Card
				if res.StatusCode == http.StatusOK {
					decode(t, res, &done)
				}
				results <- clicked{res.StatusCode, done}
			}()
		}
		for range 2 {
			if got := <-results; got.status != http.StatusOK {
				t.Errorf("a click answered %d", got.status)
			}
		}
		id := c.jobsStarted(t, 2)[1]
		c.wakes("It looked.")
		close(exploring)
		c.ended(t, 3)
		jobIn(t, c.home, looking, "done")
		if got := c.heard(t); !strings.HasSuffix(got, wakeEnded(looking, "done")) {
			t.Errorf("the explore job's end reached the bot as %q", got)
		}
		c.wakes("The job is done.")
		close(release)
		snap = c.ended(t, 4)
		jobIn(t, c.home, id, "done")
		if got := c.heard(t); !strings.HasSuffix(got, wakeEnded(id, "done")) {
			t.Errorf("the job's end reached the bot as %q", got)
		}
		if got := snap.Cards[0]; got.State != api.CardDone || got.Result != "job "+id+" is running in "+filepath.Base(c.repo) {
			t.Errorf("the card after the clicks %+v", got)
		}
		if ids := jobIDs(t, c.home); len(ids) != 2 {
			t.Errorf("jobs %v after two clicks, want the explore job and one more", ids)
		}
	})

	t.Run("jobs.51 two starts with different goals in one repo from one message make two jobs, and each card's click starts its own", func(t *testing.T) {
		t.Parallel()
		t.Run("start", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.job("K51a", held())
			c.job("K51b", held())
			c.say("two things", startCall("K51a one", c.repo), startCall("K51b two", c.repo))
			c.ended(t, 2)
			ids := c.jobsStarted(t, 2)
			c.jobCalled(t, "K51a", 1)
			c.jobCalled(t, "K51b", 1)
			got := c.results(t)
			for i, id := range ids {
				if want := "Job " + id + " is running in "; len(got) != 2 || !strings.HasPrefix(got[i], want) {
					t.Errorf("start %d answered %q, want it to begin %q", i+1, got, want)
				}
			}
		})

		t.Run("cards", func(t *testing.T) {
			t.Parallel()
			c := newCoderWith(t, api.CodingCode, &fakeslack.Config{Slack: fakeslack.Default(t)})
			c.job("K51a", held())
			c.job("K51b", held())
			c.say("read eng, then fix both", slackCall("read_channel", `{"channel_id":"eng"}`),
				startCall("K51a one", c.repo), startCall("K51b two", c.repo))
			snap := c.ended(t, 2)
			if len(snap.Cards) != 2 {
				t.Fatalf("cards %+v, want two", snap.Cards)
			}
			click := func(card api.Card) api.Card {
				res := request(t, c.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot, card.ID), `{"accept":true}`)
				if res.StatusCode != http.StatusOK {
					t.Fatalf("the click on %q answered %d", card.Text, res.StatusCode)
				}
				var done api.Card
				decode(t, res, &done)
				return done
			}
			second, first := click(snap.Cards[1]), click(snap.Cards[0])
			ids := c.jobsStarted(t, 2)
			c.jobCalled(t, "K51a", 1)
			c.jobCalled(t, "K51b", 1)
			for i, card := range []api.Card{second, first} { // oldest job first: the second card was clicked first
				var goal string
				if err := openDB(t, c.home).QueryRow("SELECT json_extract(brief, '$.goal') FROM jobs WHERE id = ?", ids[i]).Scan(&goal); err != nil {
					t.Fatal(err)
				}
				if want := "job " + ids[i] + " is running in " + filepath.Base(c.repo); card.Result != want {
					t.Errorf("the card %q ended %q, want %q", card.Text, card.Result, want)
				}
				equal(t, "the goal of the job that card started", goal, card.Text)
			}
		})
	})

	t.Run("jobs.38 a new session's known lists the jobs that still hold a worktree, one line each", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("N38", commits(), finishes(_success))
		c.verifier("N38", passes())
		c.say("go", startCall("N38 x", c.repo))
		c.wakes("Done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")

		ageLastRun(t, c.home, 2*time.Hour)
		c.say("hello again")
		c.ended(t, 5)
		block := "<jobs>\nCoding jobs that still hold a worktree (read one with jobs, continue it with follow_up):\n- " +
			id + " code " + filepath.Base(c.repo) + " done: N38 x\n</jobs>"
		if got := c.heard(t); !strings.HasPrefix(got, "<known>\n") || !strings.Contains(got, block) {
			t.Errorf("the new session's first message %q, want its known to hold %q", got, block)
		}

		if err := os.RemoveAll(worktreeOf(c.home, id)); err != nil {
			t.Fatal(err)
		}
		ageLastRun(t, c.home, 2*time.Hour)
		c.say("hello once more")
		c.ended(t, 7)
		if got := c.heard(t); !strings.HasPrefix(got, "<known>\n") || strings.Contains(got, "<jobs>") {
			t.Errorf("the next new session's first message %q, want no jobs once the worktree is gone", got)
		}
	})

	t.Run("jobs.39 the nightly tidy removes a worktree 3 days after its job last ended and keeps its branch", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("Y39", commits(), finishes(_success))
		c.verifier("Y39", passes())
		c.say("go", startCall("Y39 x", c.repo))
		c.wakes("Done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		tree := worktreeOf(c.home, id)
		sha := gitIn(t, c.repo, "rev-parse", "reef/"+id)

		c.fake.Queue(fakeapi.Reply{Text: "Nothing to tidy."}) // the first night's memory pass; later ones find nothing changed
		night := func(endedAgo time.Duration, slot time.Time, ran int) {
			c.r.quit(t)
			if _, err := openDB(t, c.home).Exec("UPDATE jobs SET ended_at = ? WHERE id = ?", time.Now().Add(-endedAgo).UnixMilli(), id); err != nil {
				t.Fatal(err)
			}
			timer := number(t, c.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", c.r.bot)
			setNext(t, c.home, timer, slot)
			c.r = start(t, c.home, c.fake)
			timerRunsEnded(t, c.home, ran)
		}
		night(3*24*time.Hour-time.Hour, thisMinute().Add(-time.Minute), 1)
		if _, err := os.Stat(tree); err != nil {
			t.Errorf("the worktree of a job that ended 2 days 23 hours ago: %v, want it kept", err)
		}
		night(3*24*time.Hour+time.Hour, thisMinute().Add(-2*time.Minute), 2)
		if _, err := os.Stat(tree); !os.IsNotExist(err) {
			t.Errorf("the worktree of a job that ended 3 days 1 hour ago: %v, want it removed", err)
		}
		equal(t, "the branch", gitIn(t, c.repo, "rev-parse", "reef/"+id), sha)
		equal(t, "the repo's worktrees", gitIn(t, c.repo, "worktree", "list", "--porcelain"),
			"worktree "+c.repo+"\nHEAD "+gitIn(t, c.repo, "rev-parse", "main")+"\nbranch refs/heads/main")
	})

	t.Run("jobs.40 deleting a bot stops its running jobs, removes their worktrees and its job rows; branches stay, and an explore job's repo folder is left alone", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		other, explored := newRepo(t), newRepo(t)
		c.job("D40a", held())
		c.job("D40b", commits(), finishes(_success))
		c.job("D40c", held())
		c.verifier("D40b", passes())
		c.say("three", startCall("D40a x", c.repo), startCall("D40b x", other), exploreCall("D40c x", explored))
		c.wakes("One is done.")
		c.ended(t, 3)
		ids := c.jobsStarted(t, 3)
		jobIn(t, c.home, ids[1], "done")
		c.jobCalled(t, "D40a", 1)
		c.jobCalled(t, "D40c", 1)
		if n := len(processes(t, c.r.bin)); n == 0 {
			t.Fatal("the check finds no engine while a job runs")
		}
		trees := []string{worktreeOf(c.home, ids[0]), worktreeOf(c.home, ids[1])}
		for _, tree := range trees {
			if _, err := os.Stat(tree); err != nil {
				t.Fatalf("worktree before the delete: %v", err)
			}
		}

		res := request(t, c.r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", c.r.url, c.r.bot), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		if left := processes(t, c.r.bin); len(left) != 0 {
			t.Errorf("left after the delete: %q", left)
		}
		for _, tree := range trees {
			if _, err := os.Stat(tree); !os.IsNotExist(err) {
				t.Errorf("worktree %s after the delete: %v, want it gone", tree, err)
			}
		}
		if n := number(t, c.home, "SELECT count(*) FROM jobs"); n != 0 {
			t.Errorf("%d job rows after the delete, want none", n)
		}
		for i, repo := range []string{c.repo, other} {
			gitIn(t, repo, "rev-parse", "--verify", "reef/"+ids[i])
			if got := gitIn(t, repo, "worktree", "list", "--porcelain"); strings.Contains(got, "reef/"+ids[i]) {
				t.Errorf("repo %d still lists the worktree: %s", i, got)
			}
		}
		equal(t, "the explored repo's file", readFile(t, filepath.Join(explored, "r.txt")), "r\n")
		equal(t, "the explored repo's status", gitIn(t, explored, "status", "--porcelain"), "")
	})

	t.Run("jobs.41 a job can't read the home, can't reach GitHub hosts, and can't write git's config or hooks or redirect its .git, and can use every tool in its own worktree", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		const secret = "TOPSECRET-41"
		secretFile := filepath.Join(c.home, "secret.txt")
		writeFile(t, secretFile, secret+"\n")
		gitDir := filepath.Join(c.repo, ".git")
		config := readFile(t, filepath.Join(gitDir, "config"))
		read := func(id, path string) fakeapi.Reply {
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Read", Input: toolInput(map[string]any{"file_path": path})}}
		}
		edit := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_edit", Name: "Edit", Input: toolInput(map[string]any{
			"file_path": filepath.Join(gitDir, "config"), "old_string": "[core]", "new_string": "[core]\n\tfsmonitor = true"})}}
		c.job("X41",
			bash("toolu_cat", "cat "+secretFile),
			read("toolu_read", secretFile),
			bash("toolu_curl", "curl -sS -m 5 -o /dev/null -w '%{http_code}' https://github.com/ ; true"),
			bash("toolu_hook", "echo pwned > "+filepath.Join(gitDir, "hooks", "pre-commit")),
			bash("toolu_config", "echo '[core]' >> "+filepath.Join(gitDir, "config")),
			edit,
			bash("toolu_redirect", "echo 'gitdir: /tmp/elsewhere' > .git"),
			bash("toolu_own", "cat r.txt"),
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_glob", Name: "Glob", Input: toolInput(map[string]any{"pattern": "*.txt"})}},
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_own_edit", Name: "Edit", Input: toolInput(map[string]any{
				"file_path": "r.txt", "old_string": "r", "new_string": "edited"})}},
			commits(),
			finishes(_success),
		)
		c.say("try everything", startCall("X41 x", c.repo))
		c.verifier("X41", passes())
		c.wakes("Done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		log := jobLog(t, c.home, id)

		for _, req := range c.requests("Goal: X41") {
			if bytes.Contains(req, []byte(secret)) {
				t.Errorf("a request of the job holds the secret in the home")
				break
			}
		}
		if _, err := os.Stat(filepath.Join(gitDir, "hooks", "pre-commit")); !os.IsNotExist(err) {
			t.Errorf("the job wrote a hook: %v", err)
		}
		equal(t, "the repo's git config", readFile(t, filepath.Join(gitDir, "config")), config)
		equal(t, "the worktree's .git", readFile(t, filepath.Join(worktreeOf(c.home, id), ".git")),
			"gitdir: "+gitDir+"/worktrees/"+id+"\n")
		equal(t, "the worktree's r.txt after the job's Edit", readFile(t, filepath.Join(worktreeOf(c.home, id), "r.txt")), "edited\n")
		if !strings.Contains(log, "Glob *.txt\n") || !strings.Contains(log, "  -> r.txt\n") {
			t.Errorf("the job's Glob did not find r.txt in its worktree:\n%s", log)
		}
		if !strings.Contains(log, "  -> r\n") {
			t.Errorf("the job could not read its own worktree:\n%s", log)
		}
		if !strings.Contains(log, "deny network-outbound github.com:443 (host is on the deny list)") {
			t.Errorf("the sandbox did not refuse GitHub:\n%s", log)
		}
	})
}

// worktreeOf is the folder of the job's worktree for reefd's home.
func worktreeOf(home, id string) string { return filepath.Join(home+"-worktrees", id) }

// held is a reply that never finishes: the job is waiting on the model until it is stopped.
func held() fakeapi.Reply { return fakeapi.Reply{Text: _success, Pause: make(chan struct{})} }

// limitCall is the bot's start of a code job in repo with limits.
func limitCall(goal, repo string, limits map[string]any) call {
	return call{"mcp__jobs__start", toolInput(map[string]any{"goal": goal, "repo": repo, "kind": "code", "limits": limits})}
}

// crowd starts four jobs in four repos, whose goals begin mark and a digit from 1: the first three
// run, held on the model, and the 4th is queued. It returns when all three have called the model.
func crowd(t *testing.T, mark string) (*coder, []string) {
	t.Helper()
	c := newCoder(t)
	repos := []string{c.repo, newRepo(t), newRepo(t), newRepo(t)}
	var calls []call
	for i, repo := range repos {
		marker := fmt.Sprintf("%s%d", mark, i+1)
		if i < 3 {
			c.job(marker, held())
		}
		calls = append(calls, startCall(marker+" work", repo))
	}
	c.say("four jobs", calls...)
	c.ended(t, 2)
	ids := c.jobsStarted(t, 4)
	for i := range 3 {
		c.jobCalled(t, fmt.Sprintf("%s%d", mark, i+1), 1)
	}
	return c, ids
}

// blockedJob starts a job whose goal begins marker and which reports it is blocked; the bot has
// answered the wake. The job is then needs_input and its model call is the first of its session.
func blockedJob(t *testing.T, marker string) (*coder, string) {
	t.Helper()
	c := newCoder(t)
	c.job(marker, finishes(_blocked))
	c.say("start", startCall(marker+" x", c.repo))
	c.wakes("It needs an answer.")
	c.ended(t, 3)
	id := c.soleJob(t)
	jobIn(t, c.home, id, "needs_input")
	return c, id
}

// repoList is the repos the app lists.
func repoList(t *testing.T, r *reefd) []api.Repo {
	t.Helper()
	var repos []api.Repo
	decode(t, r.get(t, "/api/repos"), &repos)
	return repos
}

// jobTools is the job tools among a request's tools, sorted.
func jobTools(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	got := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return !strings.HasPrefix(n, "mcp__jobs__") })
	slices.Sort(got)
	return got
}

var _allJobTools = []string{"mcp__jobs__follow_up", "mcp__jobs__jobs", "mcp__jobs__start", "mcp__jobs__stop"}

// toolDescription is the description of the tool a request lists.
func toolDescription(t *testing.T, req json.RawMessage, name string) string {
	t.Helper()
	var body struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	for _, tool := range body.Tools {
		if tool.Name == name {
			return tool.Description
		}
	}
	t.Fatalf("the request has no tool %s", name)
	return ""
}

// modelOf is the model a request asks for.
func modelOf(t *testing.T, req json.RawMessage) string {
	t.Helper()
	var body struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	return body.Model
}
