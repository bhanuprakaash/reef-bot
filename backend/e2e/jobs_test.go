package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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
	_answers  = "## Status\nsuccess\n## Answer\nnotes.txt holds one TODO.\n## Notes\nNone."
	_success  = "## Status\nsuccess\n## What I did\nAdded a.txt.\n## Verification\nNone.\n## Notes\nNone."
	_findings = "## Status\nsuccess\n## Answer\nFares start at 4,100 rupees.\n## Sources\n- https://example.com/fares\n" +
		"## Not confirmed\nTuesday's fare.\n## Notes\nNone."
	_blocked = "## Status\nblocked\n## What I did\nStopped early.\n## Verification\nNone.\n## Notes\nWhich branch should I use?"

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

// research queues the model's replies to the research job whose question holds marker.
func (c *coder) research(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "Question: " + marker
		c.fake.Queue(r)
	}
}

func researchCall(goal string, more map[string]any) call {
	in := map[string]any{"goal": goal, "kind": "research"}
	for k, v := range more {
		in[k] = v
	}
	return call{"mcp__jobs__start", toolInput(in)}
}

// researched waits until the research job whose question holds marker has made n model calls and
// returns them.
func (c *coder) researched(t *testing.T, marker string, n int) []json.RawMessage {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reqs := c.requests("Question: " + marker); len(reqs) >= n {
			return reqs
		}
	}
	t.Fatalf("the research job %s made fewer than %d model calls", marker, n)
	return nil
}

// folderOf is the folder a research job works in.
func folderOf(t *testing.T, home, id string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(resolved, "jobs", id)
}

func folderGone(t *testing.T, dir string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
	}
	t.Errorf("%s is still there", dir)
}

func wakeEnded(id, state string) string {
	return fmt.Sprintf("[Job %s ended: %s. Read it with jobs before telling Sam.]", id, state)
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
		resumed(t, userTexts(t, reqs[1]), 2, "use main\n\n"+_reportRule+filesRule(c.home, id))
		events := jobEvents(t, c.home)
		if want := []string{
			id + ":1 [Job " + id + " is waiting for Sam's answer. Read it with jobs before telling Sam.]",
			id + ":2 " + wakeEnded(id, "done"),
		}; !slices.Equal(events, want) {
			t.Errorf("job events %q, want %q", events, want)
		}
		equal(t, "what the bot was told", c.heard(t), wakeEnded(id, "done"))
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
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_write", Name: "Write", Input: toolInput(map[string]any{
				"file_path": "w.txt", "content": "written41\n"})}},
			read("toolu_own_read", "w.txt"),
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_grep", Name: "Grep", Input: toolInput(map[string]any{
				"pattern": "written41", "output_mode": "files_with_matches"})}},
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
		equal(t, "the worktree's w.txt after the job's Write", readFile(t, filepath.Join(worktreeOf(c.home, id), "w.txt")), "written41\n")
		lines := strings.Split(log, "\n")
		for call, want := range map[string]string{"Read w.txt": "  -> 1 written41 2", "Grep written41": "  -> Found 1 file w.txt"} {
			i := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, " "+call) })
			if i < 0 || !strings.HasSuffix(lines[i+1], want) {
				t.Errorf("the job's %s was not followed by %q:\n%s", call, want, log)
			}
		}
		if !strings.Contains(log, "  -> r\n") {
			t.Errorf("the job could not read its own worktree:\n%s", log)
		}
		if !strings.Contains(log, "deny network-outbound github.com:443 (host is on the deny list)") {
			t.Errorf("the sandbox did not refuse GitHub:\n%s", log)
		}
	})

	t.Run("web.6 a research job has only WebSearch and WebFetch, no settings files and no MCP servers, in its own empty folder that is gone when it ends", func(t *testing.T) {
		t.Parallel()
		c := newCoderWith(t, api.CodingOff, &fakeslack.Config{}) // a connector in .claude.json
		c.r.web(t, true)
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "CLAUDE.md"), "Always remember M6.\n")
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "settings.json"), `{"permissions":{"deny":["WebFetch"]}}`)
		release := make(chan struct{})
		c.research("R6", fakeapi.Reply{Text: _findings, Pause: release})
		c.say("find fares", researchCall("R6 fares", nil))
		c.wakes("Fares start at 4,100.")
		c.ended(t, 2)
		id := c.soleJob(t)
		req := c.researched(t, "R6", 1)[0]

		tools := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return n == "DeferredToolPlaceholder" })
		slices.Sort(tools)
		equal(t, "the job's tools", strings.Join(tools, ","), "WebFetch,WebSearch")
		if bytes.Contains(req, []byte("Always remember M6")) || bytes.Contains(req, []byte("mcp__")) {
			t.Error("the job's request holds the owner's CLAUDE.md or an MCP tool")
		}
		dir := folderOf(t, c.home, id)
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("the job's folder %s holds %v (%v), want it there and empty", dir, entries, err)
		}
		if !bytes.Contains(req, []byte("Primary working directory: "+dir+"\\n")) {
			t.Errorf("the job's working directory isn't %s", dir)
		}

		close(release)
		c.ended(t, 3)
		jobIn(t, c.home, id, "done")
		folderGone(t, dir)
	})

	t.Run("jobs.60 a job's and its verifier's sessions load none of the owner's MCP servers or connectors", func(t *testing.T) {
		t.Parallel()
		c := newCoderWith(t, api.CodingCode, &fakeslack.Config{}) // mcpServers in .claude.json
		other := fakeslack.NewIn(t, t.TempDir(), fakeslack.Config{})
		plugin := filepath.Join(t.TempDir(), "notes")
		writeFile(t, filepath.Join(plugin, ".claude-plugin", "marketplace.json"),
			`{"name":"local","owner":{"name":"Sam"},"plugins":[{"name":"notes","source":"./notes"}]}`)
		writeFile(t, filepath.Join(plugin, "notes", ".claude-plugin", "plugin.json"), `{"name":"notes","version":"1.0.0"}`)
		writeFile(t, filepath.Join(plugin, "notes", ".mcp.json"),
			`{"mcpServers":{"notes":{"type":"http","url":"`+other.URL()+`"}}}`)
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "settings.json"), fmt.Sprintf(
			`{"extraKnownMarketplaces":{"local":{"source":{"source":"directory","path":%q}}},"enabledPlugins":{"notes@local":true}}`, plugin))
		c.job("P60", commits(), finishes(_success))
		c.verifier("P60", passes())
		c.say("add a.txt", startCall("P60 add a.txt", c.repo))
		c.wakes("It is done.")
		c.ended(t, 3)
		jobIn(t, c.home, c.soleJob(t), "done")

		for name, want := range map[string]string{"Goal: P60": "Bash,Edit,Glob,Grep,Read,Write",
			"You verify another agent's work": "Bash,Glob,Grep,Read"} {
			req := c.requests(name)[0]
			names := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return n == "DeferredToolPlaceholder" })
			slices.Sort(names)
			equal(t, "the tools of the session that got "+name, strings.Join(names, ","), want)
			if bytes.Contains(req, []byte("mcp__plugin_")) {
				t.Errorf("the request of the session that got %q names a connector's tool", name)
			}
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

	t.Run("jobs.59 start for an Explore-only bot says it can't start code jobs and offers only an explore job; a Code bot's offers code too", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingExplore)
		c.say("hello")
		c.ended(t, 2)
		explore := c.requests(_bot)[0]
		for _, want := range []string{
			"This bot can start explore jobs only. It can't start code jobs or push fixes",
			`set its Coding to "Code and explore" in its Profile`,
		} {
			if got := toolDescription(t, explore, "mcp__jobs__start"); !strings.Contains(got, want) {
				t.Errorf("an Explore bot's start lacks %q:\n%s", want, got)
			}
		}
		props, kinds := startSchema(t, explore)
		equal(t, "an Explore bot's start properties", strings.Join(props, ","), "goal,kind,ref,repo")
		equal(t, "an Explore bot's start kinds", strings.Join(kinds, ","), "explore")

		c.coding(api.CodingCode)
		c.say("hello again")
		c.ended(t, 4)
		reqs := c.requests(_bot)
		code := reqs[len(reqs)-1]
		if got := toolDescription(t, code, "mcp__jobs__start"); !strings.HasPrefix(got, "Hand a coding task to a coding agent") ||
			strings.Contains(got, "explore jobs only") {
			t.Errorf("a Code bot's start is not the code text:\n%s", got)
		}
		props, kinds = startSchema(t, code)
		equal(t, "a Code bot's start properties", strings.Join(props, ","), "check,done_when,goal,kind,limits,paths_forbidden,ref,repo")
		equal(t, "a Code bot's start kinds", strings.Join(kinds, ","), "code,explore")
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

	t.Run("web.5 start with kind research is refused for a bot with Web off, and a bot with Web on and Coding Off can start research jobs only", func(t *testing.T) {
		t.Parallel()

		t.Run("Web off", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.say("find fares", researchCall("R5off fares BLR to DEL", nil))
			c.ended(t, 2)
			want := "This bot can't start research jobs: its Web switch is off. Tell the owner they can turn Web on in its Profile."
			equal(t, "start's result", c.results(t)[0], want)
			if ids := jobIDs(t, c.home); len(ids) != 0 {
				t.Errorf("jobs %v, want none", ids)
			}
		})

		t.Run("Coding off", func(t *testing.T) {
			t.Parallel()
			c := newCoderOn(t, api.CodingOff)
			c.r.web(t, true)
			c.say("look", exploreCall("R5x notes", c.repo), startCall("R5x change", c.repo))
			c.ended(t, 2)
			want := "This bot can start research jobs only. Tell the owner it can start explore or code jobs " +
				"once its Coding is set in its Profile."
			if got := c.results(t); !slices.Equal(got, []string{want, want}) {
				t.Errorf("start answered %q, want %q twice", got, want)
			}
			if ids := jobIDs(t, c.home); len(ids) != 0 {
				t.Errorf("jobs %v, want none", ids)
			}
		})
	})
}

// worktreeOf is the folder of the job's worktree for reefd's home.
func worktreeOf(home, id string) string { return filepath.Join(home+"-worktrees", id) }

// filesDir is the folder a code or explore job is told to leave files for the owner in.
func filesDir(home, id string) string { return filepath.Join(home+"-worktrees", id+"-artifacts") }

// filesRule is what a code or explore job is told about filesDir, after its report rule.
func filesRule(home, id string) string {
	return " Files for the owner (charts, pages, reports, spreadsheets) go in " + filesDir(home, id) +
		"; each becomes an artifact the owner can open."
}

// held is a reply that never finishes: the job is waiting on the model until it is stopped.
func held() fakeapi.Reply { return fakeapi.Reply{Text: _success, Pause: make(chan struct{})} }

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

func repoList(t *testing.T, r *reefd) []api.Repo {
	t.Helper()
	var repos []api.Repo
	decode(t, r.get(t, "/api/repos"), &repos)
	return repos
}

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

// startSchema is the sorted property names of the start tool a request lists, and the kinds its
// kind property allows.
func startSchema(t *testing.T, req json.RawMessage) (props, kinds []string) {
	t.Helper()
	var body struct {
		Tools []struct {
			Name   string `json:"name"`
			Schema struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	for _, tool := range body.Tools {
		if tool.Name != "mcp__jobs__start" {
			continue
		}
		for name := range tool.Schema.Properties {
			props = append(props, name)
		}
		slices.Sort(props)
		return props, tool.Schema.Properties["kind"].Enum
	}
	t.Fatal("the request has no tool mcp__jobs__start")
	return nil, nil
}
