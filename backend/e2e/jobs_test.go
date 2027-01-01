package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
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

func TestJobs(t *testing.T) {
	t.Parallel()

	t.Run("jobs.1 start returns the job id at once; the job runs in its own clone on reef/<id> and ends done with a commit, the repo's branch untouched", func(t *testing.T) {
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
		dir, err := filepath.EvalSymlinks(worktreeOf(c.home, id))
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "the job folder's file", readFile(t, filepath.Join(dir, "a.txt")), "hi\n")
		equal(t, "the job folder's own repo and branch",
			gitIn(t, dir, "rev-parse", "--absolute-git-dir", "--abbrev-ref", "HEAD"), filepath.Join(dir, ".git")+"\nreef/"+id)
		equal(t, "the repo's worktrees", gitIn(t, c.repo, "worktree", "list", "--porcelain"),
			"worktree "+c.repo+"\nHEAD "+before+"\nbranch refs/heads/main")
	})

	t.Run("jobs.92 the reply of a run that started a code job says where the work goes when the model leaves it out", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		gitIn(t, c.repo, "remote", "add", "origin", "https://github.com/acme/widgets.git")
		c.job("Land", held())
		start := startCall("Land it", c.repo)
		c.fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: start.name, Input: start.input}},
			fakeapi.Reply{Match: _bot, Text: "I've started the fix."},
		)
		c.r.send(t, "m1", "fix it")
		got := c.feed.until(t, "the reply", committed(2))
		equal(t, "the reply", got.Messages[1].Text, "I've started the fix.\n\nA draft PR opens once the work is checked.")
		c.jobCalled(t, "Land", 1)
	})

	t.Run("jobs.80 a job's change redraws its own bot's chat and no other's", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		scout := c.r.as(c.r.create(t, "Scout"))
		other := scout.watch(t)
		greeted := len(other.until(t, "the first snapshot", first).Messages)
		other.last = nil // so the frames counted below are new ones
		c.job("Lone", commits(), finishes(_success))
		c.verifier("Lone", passes())
		c.say("go", startCall("Lone work", c.repo))
		c.wakes("Done.")
		c.ended(t, 3)
		jobIn(t, c.home, c.soleJob(t), "done")

		c.fake.Queue(fakeapi.Reply{Match: _bot, Text: "Scout here."})
		scout.send(t, "m1", "hello")
		redrawn := 0
		other.until(t, "the other bot's own message", func(s api.Snapshot) bool {
			if len(s.Messages) > greeted {
				return true
			}
			redrawn++
			return false
		})
		if redrawn != 0 {
			t.Errorf("the other bot's stream drew %d snapshots for the first bot's job, want none", redrawn)
		}
		other.until(t, "its run ends", committed(greeted+2))
	})

	// Another bot's job is stopped: one queued ahead of the bot's, or one running, whose slot the one
	// ahead then takes.
	for kind, stopped := range map[string]int{"queued": 3, "running": 0} {
		t.Run("jobs.80 a queued job's place is redrawn when a "+kind+" job of another bot is stopped", func(t *testing.T) {
			t.Parallel()
			c, ids := crowd(t, "M")
			scout := c.r.as(c.r.create(t, "Scout"))
			if res := scout.patch(t, scout.bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
				t.Fatalf("coding: %d", res.StatusCode)
			}
			other := scout.watch(t)
			greeted := len(other.until(t, "the first snapshot", first).Messages)
			c.fake.Queue(
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_scout", Name: "mcp__jobs__start", Input: startCall("M5 work", newRepo(t)).input}},
				fakeapi.Reply{Match: _bot, Text: "Queued."})
			scout.send(t, "m1", "go")
			ahead := func(want int) func(api.Snapshot) bool {
				return func(s api.Snapshot) bool {
					return len(s.Jobs) == 1 && s.Jobs[0].State == "queued" && s.Jobs[0].Ahead == want
				}
			}
			other.until(t, "its job queued behind the other bot's", ahead(1))
			other.until(t, "its run ends", committed(greeted+2))
			if kind == "running" {
				c.job("M4", held())
			}
			stop := fmt.Sprintf("%s/api/bots/%d/jobs/%s/stop", c.r.url, c.r.bot, ids[stopped])
			if res := request(t, c.r.client, http.MethodPost, stop, ""); res.StatusCode != http.StatusNoContent {
				t.Fatalf("stop: %d", res.StatusCode)
			}
			other.until(t, "its job next in the queue", ahead(0))
			if kind == "running" {
				c.jobCalled(t, "M4", 1)
			}
		})
	}

	t.Run("jobs.80 a queued job's place is redrawn when a bot with a queued job ahead of it is deleted", func(t *testing.T) {
		t.Parallel()
		c, _ := crowd(t, "M")
		// Two bots queue a job behind the crowd's: the second's has two ahead of it.
		var watched []*feed
		var third int64
		for i, name := range []string{"Third", "Scout"} {
			bot := c.r.create(t, name)
			if i == 0 {
				third = bot
			}
			b := c.r.as(bot)
			if res := b.patch(t, bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
				t.Fatalf("coding: %d", res.StatusCode)
			}
			f := b.watch(t)
			greeted := len(f.until(t, "the first snapshot", first).Messages)
			c.fake.Queue(
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_" + name, Name: "mcp__jobs__start", Input: startCall("M"+name+" work", newRepo(t)).input}},
				fakeapi.Reply{Match: _bot, Text: "Queued."})
			b.send(t, "m1", "go")
			f.until(t, "its job queued", func(s api.Snapshot) bool {
				return len(s.Jobs) == 1 && s.Jobs[0].State == "queued" && s.Jobs[0].Ahead == i+1
			})
			f.until(t, "its run ends", committed(greeted+2))
			watched = append(watched, f)
		}
		del := fmt.Sprintf("%s/api/bots/%d", c.r.url, third)
		if res := request(t, c.r.client, http.MethodDelete, del, ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		watched[1].until(t, "its job with one ahead", func(s api.Snapshot) bool {
			return len(s.Jobs) == 1 && s.Jobs[0].State == "queued" && s.Jobs[0].Ahead == 1
		})
	})

	t.Run("jobs.81 a bot's snapshot holds its queued and running jobs and its 25 newest with a count of all, and GET /api/bots/{bot}/jobs pages the rest newest first", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		seedJobs(t, c.home, c.r.bot, 130)
		if _, err := openDB(t, c.home).Exec(`UPDATE jobs SET state = 'running' WHERE id = 'j000001'`); err != nil {
			t.Fatal(err)
		}
		snap := c.r.watch(t).until(t, "the first snapshot", first)
		got := make([]string, len(snap.Jobs))
		for i, j := range snap.Jobs {
			got[i] = j.ID
		}
		want := []string{"j000130", "j000129", "j000128", "j000127", "j000126", "j000125", "j000124", "j000123",
			"j000122", "j000121", "j000120", "j000119", "j000118", "j000117", "j000116", "j000115", "j000114",
			"j000113", "j000112", "j000111", "j000110", "j000109", "j000108", "j000107", "j000106", "j000001"}
		if !slices.Equal(got, want) || snap.JobCount != 130 {
			t.Errorf("snapshot jobs %v with a count of %d, want %v and 130", got, snap.JobCount, want)
		}

		var listed []string
		before := ""
		for {
			var page api.JobPage
			decode(t, c.r.get(t, fmt.Sprintf("/api/bots/%d/jobs?before=%s", c.r.bot, before)), &page)
			for _, j := range page.Jobs {
				listed = append(listed, j.ID)
			}
			if !page.More {
				break
			}
			before = listed[len(listed)-1]
		}
		if len(listed) != 130 || listed[0] != "j000130" || listed[129] != "j000001" || !slices.IsSortedFunc(listed, func(a, b string) int { return strings.Compare(b, a) }) {
			t.Errorf("the pages list %d jobs from %s to %s, want 130 from j000130 to j000001 in order", len(listed), listed[0], listed[len(listed)-1])
		}
	})

	t.Run("jobs.108 a job the bot stops says the bot stopped it, one the owner stops says the owner did", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("B108", held())
		c.job("O108", held())
		c.say("go", startCall("B108 x", c.repo), startCall("O108 y", c.repo))
		c.ended(t, 2)
		ids := c.jobsStarted(t, 2)
		c.jobCalled(t, "B108", 1)
		c.jobCalled(t, "O108", 1)
		c.say("stop the first", stopCall(ids[0]))
		c.ended(t, 4)
		stop := fmt.Sprintf("%s/api/bots/%d/jobs/%s/stop", c.r.url, c.r.bot, ids[1])
		if res := request(t, c.r.client, http.MethodPost, stop, ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("stop: %d", res.StatusCode)
		}
		for i, who := range []string{"bot", "owner"} {
			if _, report := jobState(t, c.home, ids[i]); !strings.HasPrefix(report, "No report from the job (the "+who+" stopped it).") {
				t.Errorf("job %s's report %q, want that the %s stopped it", ids[i], report, who)
			}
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
		for id, took := range map[string]string{ids[3]: "", ids[0]: ` This run took \d+s\.`} { // ids[3] was queued
			state, report := jobState(t, c.home, id)
			if state != "stopped" || !regexp.MustCompile(`^No report from the job \(the bot stopped it\)\. Last activity: none\.`+took+`$`).MatchString(report) {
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
		resumedJob(t, userTexts(t, reqs[1]), 2, "use main\n\n"+_reportRule+filesRule(c.home, id))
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
		if !regexp.MustCompile(`z\.txt\n.*-> .*(?i:read-only file system|operation not permitted)`).MatchString(log) {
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
		equal(t, "the job's commondir", readFile(t, filepath.Join(worktreeOf(c.home, id), ".git", "commondir")), ".\n")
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
		c := newCoderWith(t, api.CodingOff, nil)
		ownersConnector(t, c.fake.ConfigDir(), fakeslack.New(t, fakeslack.Config{}))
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
		c := newCoderWith(t, api.CodingCode, nil)
		ownersConnector(t, c.fake.ConfigDir(), fakeslack.New(t, fakeslack.Config{}))
		other := fakeslack.New(t, fakeslack.Config{})
		plugin := filepath.Join(t.TempDir(), "notes")
		writeFile(t, filepath.Join(plugin, ".claude-plugin", "marketplace.json"),
			`{"name":"local","owner":{"name":"Sam"},"plugins":[{"name":"notes","source":"./notes"}]}`)
		writeFile(t, filepath.Join(plugin, "notes", ".claude-plugin", "plugin.json"), `{"name":"notes","version":"1.0.0"}`)
		writeFile(t, filepath.Join(plugin, "notes", ".mcp.json"),
			`{"mcpServers":{"notes":`+ownersServer(other)+`}}`)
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
		_, kinds := startSchema(t, c.requests(_bot)[0])
		equal(t, "an Explore bot's start kinds", strings.Join(kinds, ","), "explore")

		c.coding(api.CodingCode)
		c.say("hello again")
		c.ended(t, 4)
		reqs := c.requests(_bot)
		_, kinds = startSchema(t, reqs[len(reqs)-1])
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

	t.Run("jobs.83 each start removes the worktrees and artifacts folders of jobs that are gone, keeping their branches, and this home's leftover verifier checkouts, not another's", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		tmp, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		r := start(t, home, fake)
		r.quit(t)
		seedJob(t, home, r.bot, "j0000bb", t.TempDir())
		seedJob(t, home, r.bot, "j0000dd", t.TempDir())
		if _, err := openDB(t, home).Exec(`UPDATE jobs SET phase = 'verifying' WHERE id = 'j0000dd'`); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(worktreeOf(home, "j0000aa"), "a.txt"), "left behind")
		writeFile(t, filepath.Join(filesDir(home, "j0000aa"), "report.md"), "of a gone job")
		writeFile(t, filepath.Join(filesDir(home, "j0000bb"), "report.md"), "of a job that is there")
		ours, other := filepath.Join(tmp, "reef-verify-j0000bb-1"), filepath.Join(tmp, "reef-verify-j0000cc-1")
		writeFile(t, filepath.Join(ours, "a.txt"), "left by a verifier")
		writeFile(t, filepath.Join(other, "a.txt"), "of another reefd's job")
		verifying := filepath.Join(tmp, "reef-verify-j0000dd-1")
		writeFile(t, filepath.Join(verifying, "a.txt"), "left by a verifier the restart cut off")

		start(t, home, fake, "TMPDIR="+tmp)

		noFile(t, worktreeOf(home, "j0000aa"))
		noFile(t, filesDir(home, "j0000aa"))
		noFile(t, ours)
		noFile(t, verifying)
		equal(t, "the artifacts of a job that is there", readFile(t, filepath.Join(filesDir(home, "j0000bb"), "report.md")), "of a job that is there")
		equal(t, "another job's checkout", readFile(t, filepath.Join(other, "a.txt")), "of another reefd's job")
	})

	t.Run("jobs.84 deleting a bot removes its jobs' logs and no other bot's", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		gone, kept := r.create(t, "Quill"), r.bot
		r.quit(t)
		seedJob(t, home, gone, "j0000aa", t.TempDir())
		seedJob(t, home, gone, "j0000ab", t.TempDir())
		seedJob(t, home, kept, "j0000bb", t.TempDir())
		for _, id := range []string{"j0000aa", "j0000ab", "j0000bb"} {
			writeFile(t, filepath.Join(home, "jobs", id+".log"), "12:00:00 init\n")
		}

		r = start(t, home, fake)
		res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, gone), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}

		noFile(t, filepath.Join(home, "jobs", "j0000aa.log"))
		noFile(t, filepath.Join(home, "jobs", "j0000ab.log"))
		equal(t, "the other bot's log", readFile(t, filepath.Join(home, "jobs", "j0000bb.log")), "12:00:00 init\n")
	})

	t.Run("jobs.85 a job's detail carries the reason it failed beside its report", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		r.quit(t)
		seedJob(t, home, r.bot, "j0000aa", t.TempDir())
		_, err := openDB(t, home).Exec(`UPDATE jobs SET state = 'failed', report = 'All done.', verdict = 'fail',
			error = 'check "make test" exited 1; verifier verdict fail' WHERE id = 'j0000aa'`)
		if err != nil {
			t.Fatal(err)
		}

		r = start(t, home, fake)
		var detail struct {
			Report string `json:"report"`
			Error  string `json:"error"`
		}
		decode(t, r.get(t, fmt.Sprintf("/api/bots/%d/jobs/j0000aa", r.bot)), &detail)

		equal(t, "the report", detail.Report, "All done.")
		equal(t, "the error", detail.Error, `check "make test" exited 1; verifier verdict fail`)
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

// seedJob adds a code job of the bot that has ended, as done, in repo.
func seedJob(t *testing.T, home string, bot int64, id, repo string) {
	t.Helper()
	now := time.Now().UnixMilli()
	_, err := openDB(t, home).Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch, base,
		created_at, updated_at, last_event_at, ended_at) VALUES (?1, ?2, ?1, 'code', '{}', ?3, 'done', 'reef/' || ?1,
		'main', ?4, ?4, ?4, ?4)`, id, bot, repo, now)
	if err != nil {
		t.Fatal(err)
	}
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
