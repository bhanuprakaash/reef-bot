//go:build jobs

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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

const (
	_noOwner = "Can't start a job: this run has no message from the owner. Propose it in your message; if " +
		"the owner says yes, that message starts the next run and you can do it then."
	_noOwnerFollowUp = "Can't send this to the job: this run has no message from the owner. Propose it in " +
		"your message; if the owner says yes, that message starts the next run and you can do it then."
	_more        = "More follows: call this tool again with `cursor` set to next_cursor to read the rest.\n"
	_restarted   = "The server restarted while you were working. Continue where you left off. " + _reportRule
	_jobHeld     = `{"status":"pending_approval","action":"job","visible_to_owner":true,"read":["slack"]}`
	_exploreRule = "You can't change anything: the folder is read only. Answer from what you read. End your " +
		"final message with a report under exactly these headings: ## Status (one of: success, partial, " +
		"blocked), ## Answer, ## Notes. If you need the owner's answer to go on, set Status to blocked and " +
		"put the question under Notes."
)

// TestJobsMore is the rest of the jobs tests: TestJobs holds the few that stay in make check, and
// `make e2e-jobs` (build tag jobs) runs these, before each PR.
func TestJobsMore(t *testing.T) {
	t.Parallel()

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
			"branch and never pushes: Reef pushes the branch and opens a draft pull request once the "+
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

		t.Run("another repo, kind or message makes a new job", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t, _retryEnv...)
			other := newRepo(t)
			for range 4 {
				c.job("G3", held())
			}
			c.fake.Queue(
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__jobs__start", Input: startCall("G3 once", c.repo).input}},
				fakeapi.Reply{Match: _bot, Status: http.StatusInternalServerError},
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__jobs__start", Input: startCall("G3 once", c.repo).input}},
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_3", Name: "mcp__jobs__start", Input: startCall("G3 once", other).input}},
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_4", Name: "mcp__jobs__start", Input: exploreCall("G3 once", c.repo).input}},
				fakeapi.Reply{Match: _bot, Text: "Done."},
			)
			c.r.send(t, "m1", "do it once")
			c.ended(t, 2)
			ids := jobIDs(t, c.home)
			if len(ids) != 3 {
				t.Fatalf("jobs %v, want 3: the retried start, the same goal in another repo, and in another kind", ids)
			}
			got := c.results(t)
			for i, want := range []string{
				fmt.Sprintf("Job %s was already started from this message (running); no new job.", ids[0]),
				fmt.Sprintf("Job %s is running in %s (%s). ", ids[1], filepath.Base(other), other),
				fmt.Sprintf("Job %s is running in %s (%s). ", ids[2], filepath.Base(c.repo), c.repo),
			} {
				if len(got) != 3 || !strings.HasPrefix(got[i], want) {
					t.Errorf("start's results %q, want result %d to begin %q", got, i+1, want)
				}
			}

			c.fake.Queue(
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_5", Name: "mcp__jobs__start", Input: startCall("G3 once", c.repo).input}},
				fakeapi.Reply{Match: _bot, Text: "Done."},
			)
			c.r.send(t, "m2", "do it once more")
			c.ended(t, 4)
			ids = jobIDs(t, c.home)
			if len(ids) != 4 {
				t.Fatalf("jobs %v, want 4: the same goal, kind and repo from a second message", ids)
			}
			want := fmt.Sprintf("Job %s is running in %s (%s). ", ids[3], filepath.Base(c.repo), c.repo)
			if got := c.results(t); len(got) != 1 || !strings.HasPrefix(got[0], want) {
				t.Errorf("start's results %q, want it to begin %q", got, want)
			}
			c.jobCalled(t, "G3", 4)
		})
	})

	t.Run("jobs.68 at most 3 code jobs run at once; a 4th is queued, start says so, it holds no worktree until it runs, and it starts when one ends", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		repos := []string{c.repo, newRepo(t), newRepo(t), newRepo(t), newRepo(t)}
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
		c.say("five jobs", calls...)
		c.ended(t, 2)
		ids := c.jobsStarted(t, 5)
		for i, want := range []string{"running", "running", "running", "queued", "queued"} {
			if state, _ := jobState(t, c.home, ids[i]); state != want {
				t.Errorf("job %d is %s, want %s", i+1, state, want)
			}
		}
		got := c.results(t)
		if len(got) != 5 {
			t.Fatalf("start's results %q, want 5", got)
		}
		for _, i := range []int{3, 4} {
			if want := fmt.Sprintf("Job %s is queued in %s (%s) (3 code jobs are already running; it starts when one ends). ",
				ids[i], filepath.Base(repos[i]), repos[i]); !strings.HasPrefix(got[i], want) {
				t.Errorf("start's result %d is %q, want it to say it is queued", i+1, got[i])
			}
		}
		for i, marker := range []string{"Q4", "Q5"} {
			if n := len(c.requests("Goal: " + marker)); n != 0 {
				t.Errorf("the queued job %s made %d model calls before a slot was free", marker, n)
			}
			noFile(t, worktreeOf(c.home, ids[3+i]))
			equal(t, "the queued job's branch", gitIn(t, repos[3+i], "branch", "--list", "reef/"+ids[3+i]), "")
		}

		c.wakes("One is done.")
		close(releases[0])
		c.ended(t, 3)
		c.jobCalled(t, "Q4", 1)
		equal(t, "the started job's worktree", gitIn(t, worktreeOf(c.home, ids[3]), "branch", "--show-current"), "reef/"+ids[3])
		noFile(t, worktreeOf(c.home, ids[4]))
		for i, want := range []string{"done", "running", "running", "running", "queued"} {
			if state, _ := jobState(t, c.home, ids[i]); state != want {
				t.Errorf("after the first ended, job %d is %s, want %s: one slot is free, not two", i+1, state, want)
			}
		}
		for i := 1; i < 5; i++ {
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

	t.Run("jobs.125 start with a path beginning ~/ starts the job in that repo and saves its full path; one that isn't a git repo is refused as its full path is", func(t *testing.T) {
		t.Parallel()
		owner, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		repo, plain, gone := filepath.Join(owner, "app"), filepath.Join(owner, "plain"), filepath.Join(owner, "gone")
		for _, dir := range []string{repo, plain} {
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		newRepoAt(t, repo)
		c := newCoder(t, "HOME="+owner)
		c.job("T125", commits(), finishes(_success))
		c.verifier("T125", passes())
		c.say("fix it", startCall("T125 x", "~/app"))
		c.wakes("Done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		want := fmt.Sprintf("Job %s is running in app (%s). ", id, repo)
		if got := c.results(t)[0]; !strings.HasPrefix(got, want) {
			t.Errorf("start by a ~/ path: %q, want it to begin %q", got, want)
		}
		if got := repoList(t, c.r); len(got) != 1 || got[0].Name != "app" || got[0].Path != repo {
			t.Errorf("repos after a start by a ~/ path: %+v, want app at %s", got, repo)
		}

		c.say("try some", startCall("T125 y", "~/plain"), startCall("T125 y", plain),
			startCall("T125 y", "~/gone"), startCall("T125 y", gone))
		c.ended(t, 5)
		notTop := plain + " is not the top folder of a git repository. Ask the owner for the repo's full path."
		noFolder := gone + " is not a folder on this Mac. Ask the owner for the repo's full path."
		if got, want := c.results(t), []string{notTop, notTop, noFolder, noFolder}; !slices.Equal(got, want) {
			t.Errorf("results:\n%q\nwant:\n%q", got, want)
		}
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

	t.Run("jobs.14 a job silent for the stuck time is stopped and ends stuck", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t, "REEF_JOB_STUCK=2s")
		c.job("T14", held())
		c.say("go", startCall("T14 x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "T14", 1)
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
			c.jobCalled(t, "L15", 1)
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

		t.Run("rate limit", func(t *testing.T) {
			t.Parallel()
			// claude gives up on the first API error, so the 429 ends the job's session.
			c := newCoder(t, "CLAUDE_CODE_MAX_RETRIES=0")
			c.job("L15r", fakeapi.Reply{Status: http.StatusTooManyRequests})
			release := make(chan struct{})
			c.sayUntil(release, "go", startCall("L15r x", c.repo))
			id := c.soleJob(t)
			report := jobIn(t, c.home, id, "limited")
			c.fake.Queue(
				fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_look", Name: "mcp__jobs__jobs", Input: toolInput(map[string]any{"id": id})}},
				fakeapi.Reply{Match: _bot, Text: "It was rate limited."},
			)
			close(release)
			c.ended(t, 3)
			if !regexp.MustCompile(`^No report from the job \(the rate limit was reached\)\. Last activity: none\. This run took \d+s\.$`).MatchString(report) {
				t.Errorf("the report %q", report)
			}
			if events := jobEvents(t, c.home); !slices.Equal(events, []string{id + ":1 " + wakeEnded(id, "limited")}) {
				t.Errorf("job events %q", events)
			}
			if got := c.results(t)[0]; !strings.Contains(got, id+": limited (run 1)") || !strings.Contains(got, "report:\n"+report) {
				t.Errorf("jobs showed %q, want the limited state and the report", got)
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
		if !strings.HasPrefix(report, "No report from the job (the bot stopped it). Last activity: none. This run took ") ||
			!strings.Contains(got[1], id+": stopped (run 1)") || !strings.Contains(got[1], "report:\n"+report) {
			t.Errorf("the report %q, and jobs showed %q", report, got[1])
		}
	})

	t.Run("jobs.70 a reefd restart while a job's session works resumes its same session, its log saying it was interrupted, and the job goes on to its end", func(t *testing.T) {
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
		resumedJob(t, texts, 2, _restarted+filesRule(c.home, id))
		equal(t, "the job's commits", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
	})

	t.Run("jobs.87 a job interrupted by a reefd restart while its bot's Coding was turned off ends failed with why, and runs no session", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("R87", commits(), held())
		c.say("go", startCall("R87 x", c.repo))
		c.wakes("It stopped.")
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "R87", 2)

		c.r.kill(t)
		if _, err := openDB(t, c.home).Exec("UPDATE bots SET coding = 'off' WHERE id = ?", c.r.bot); err != nil {
			t.Fatal(err)
		}
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		c.ended(t, 3)

		equal(t, "the report", jobIn(t, c.home, id, "failed"), "Coding is off for this bot")
		if n := len(c.requests("Goal: R87")); n != 2 {
			t.Errorf("the job made %d model calls, want the 2 from before the restart", n)
		}
	})

	t.Run("jobs.87 a queued job whose bot's Coding was turned off ends failed with why when its slot frees, and runs no session", func(t *testing.T) {
		t.Parallel()
		c, ids := crowd(t, "C87")
		c.wakes("The queued one failed.")
		c.coding(api.CodingOff)
		stop := fmt.Sprintf("%s/api/bots/%d/jobs/%s/stop", c.r.url, c.r.bot, ids[0])
		if res := request(t, c.r.client, http.MethodPost, stop, ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("stop: %d", res.StatusCode)
		}
		c.ended(t, 3)
		equal(t, "the queued job's report", jobIn(t, c.home, ids[3], "failed"), "Coding is off for this bot")
		if n := len(c.requests("Goal: C874")); n != 0 {
			t.Errorf("the queued job made %d model calls, want none", n)
		}
	})

	t.Run("jobs.70 a reefd restart before the model has replied starts the job again from its brief", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("R17b", held())
		c.say("go", startCall("R17b x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "R17b", 1)
		var session string
		if err := openDB(t, c.home).QueryRow("SELECT COALESCE(session_id, '') FROM jobs WHERE id = ?", id).Scan(&session); err != nil || session != "" {
			t.Fatalf("the job's session before the model replied %q, want none: %v", session, err)
		}

		c.r.kill(t)
		c.job("R17b", commits(), finishes(_success))
		c.verifier("R17b", passes())
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		c.ended(t, 3)

		equal(t, "the report", jobIn(t, c.home, id, "done"), _success)
		if log, want := jobLog(t, c.home, id), "reefd restarted: interrupted, resuming \"\"\n"; !strings.Contains(log, want) {
			t.Errorf("the job's log lacks %q:\n%s", want, log)
		}
		var after string
		if err := openDB(t, c.home).QueryRow("SELECT session_id FROM jobs WHERE id = ?", id).Scan(&after); err != nil || after == "" {
			t.Errorf("the session is %q after the restart, want one (%v)", after, err)
		}
		reqs := c.requests("Goal: R17b")
		if len(reqs) != 3 {
			t.Fatalf("the job made %d model calls, want 3", len(reqs))
		}
		texts := userTexts(t, reqs[1])
		if len(texts) != 1 || !strings.Contains(texts[0], "Goal: R17b x") || !strings.HasSuffix(texts[0], _reportRule+filesRule(c.home, id)) {
			t.Errorf("the new session's messages %q, want the job's brief alone", texts)
		}
	})

	t.Run("jobs.124 a follow-up that a reefd restart cuts off before its first tool call gets the owner's words again", func(t *testing.T) {
		t.Parallel()
		c, id := blockedJob(t, "FU124")
		bot := len(c.requests(_bot))
		release := make(chan struct{})
		c.sayUntil(release, "go on", followUpCall(id, "use main"))
		db := openDB(t, c.home)
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
			var state string
			var run int
			if err := db.QueryRow("SELECT state, run_no FROM jobs WHERE id = ?", id).Scan(&state, &run); err != nil {
				t.Fatal(err)
			}
			if state == "running" && run == 2 {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("the job is %s in run %d, want running in run 2", state, run)
			}
		}

		c.r.kill(t)
		if n := len(c.requests("Goal: FU124")); n != 1 {
			t.Fatalf("the job made %d model calls before the kill, want only its first run's", n)
		}
		// The bot's run was cut off too and runs again, so it needs its last reply if it had taken it.
		close(release)
		if len(c.requests(_bot)) == bot+2 {
			c.fake.Queue(fakeapi.Reply{Match: _bot, Text: "Done."})
		}
		c.job("FU124", finishes(_blocked))
		c.wakes("It still needs an answer.")
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		c.ended(t, 6)

		jobIn(t, c.home, id, "needs_input")
		reqs := c.requests("Goal: FU124")
		if len(reqs) != 2 {
			t.Fatalf("the job made %d model calls, want 2", len(reqs))
		}
		resumedJob(t, userTexts(t, reqs[1]), 2, "use main\n\n"+_reportRule+filesRule(c.home, id))
	})

	t.Run("jobs.124 a follow-up that a reefd restart cuts off after it made a tool call is told to go on where it left off, as is one cut off twice", func(t *testing.T) {
		t.Parallel()
		c, id := blockedJob(t, "TC124")
		c.job("TC124", commits(), held())
		c.say("go on", followUpCall(id, "use main"))
		c.ended(t, 5)
		c.jobCalled(t, "TC124", 3) // its commit is made and it waits on the model

		c.r.kill(t)
		c.job("TC124", held())
		c.r = start(t, c.home, c.fake)
		c.jobCalled(t, "TC124", 4)

		c.r.kill(t) // again, before the resumed session's next tool call
		c.job("TC124", finishes(_blocked))
		c.wakes("It still needs an answer.")
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		c.ended(t, 6)

		jobIn(t, c.home, id, "needs_input")
		reqs := c.requests("Goal: TC124")
		if len(reqs) != 5 {
			t.Fatalf("the job made %d model calls, want 5", len(reqs))
		}
		for _, req := range reqs[3:] {
			texts := userTexts(t, req)
			equal(t, "what the restarted job is told", texts[len(texts)-1], _restarted+filesRule(c.home, id))
		}
	})

	t.Run("jobs.111 Coding turned off while a job's session works ends it done with its report, with no push, and says why and which branch", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		bare := c.bareRemote()
		gitIn(t, c.repo, "remote", "add", "origin", bare)
		release := make(chan struct{})
		c.job("R111", commits(), holds(release))
		c.verifier("R111", passes())
		c.say("go", startCall("R111 x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "R111", 2)

		c.coding(api.CodingOff)
		close(release)
		c.ended(t, 3)

		jobIn(t, c.home, id, "done")
		var d api.JobDetail
		decode(t, c.r.get(t, fmt.Sprintf("/api/bots/%d/jobs/%s", c.r.bot, id)), &d)
		equal(t, "the report", d.Report, _success)
		equal(t, "the push", d.Push, "not pushed: Coding is off for this bot; the work is on reef/"+id)
		equal(t, "the PR", d.PR, "")
		equal(t, "the remote's branches", heads(t, bare), "refs/heads/main "+gitIn(t, bare, "rev-parse", "main"))
	})

	t.Run("jobs.70 a reefd restart while the verifier works runs the verifier again, not the job's session", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("R70v", commits(), finishes(_success))
		c.verifier("R70v", held())
		c.say("go", startCall("R70v x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 2)
		id := c.soleJob(t)
		c.verifierCalled("R70v")
		var phase, report string
		_ = openDB(t, c.home).QueryRow("SELECT COALESCE(phase, ''), COALESCE(report, '') FROM jobs WHERE id = ?", id).Scan(&phase, &report)
		equal(t, "the phase while the verifier works", phase, "verifying")
		equal(t, "the report kept for it", report, _success)
		jobCalls := len(c.requests("Goal: R70v"))
		verifierCalls := len(c.requests("You verify another agent's work"))

		c.r.kill(t)
		c.verifier("R70v", passes())
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		c.ended(t, 3)

		equal(t, "the report", jobIn(t, c.home, id, "done"), _success)
		if n := len(c.requests("Goal: R70v")) - jobCalls; n != 0 {
			t.Errorf("the job's session made %d model calls after the restart, want none", n)
		}
		if n := len(c.requests("You verify another agent's work")) - verifierCalls; n != 1 {
			t.Errorf("the verifier made %d model calls after the restart, want 1", n)
		}
		equal(t, "the verdict", verdictOf(t, c.home, id).verdict, "pass")
		_ = openDB(t, c.home).QueryRow("SELECT COALESCE(phase, 'none') FROM jobs WHERE id = ?", id).Scan(&phase)
		equal(t, "the phase after the job ended", phase, "none")
		if log, want := jobLog(t, c.home, id), "reefd restarted: interrupted while verifying\n"; !strings.Contains(log, want) {
			t.Errorf("the job's log lacks %q:\n%s", want, log)
		}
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

	t.Run("jobs.75 follow_up is refused while the job is running or queued, and for a code job whose worktree is gone", func(t *testing.T) {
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

	t.Run("jobs.75 follow_up is refused for a job that has no session", func(t *testing.T) {
		t.Parallel()
		c, ids := crowd(t, "F20s")
		// The 4th job is queued, so stopping it ends it before it has a session.
		c.say("stop it, then more", stopCall(ids[3]), followUpCall(ids[3], "more"))
		c.ended(t, 4)
		got := c.results(t)
		if len(got) != 2 {
			t.Fatalf("results %q", got)
		}
		equal(t, "follow_up with no session", got[1], "Job "+ids[3]+" has no session to continue.")
		if state, _ := jobState(t, c.home, ids[3]); state != "stopped" {
			t.Errorf("the job is %s after the refused follow_up, want stopped", state)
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
		for i, id := range ids {
			badges = append(badges, api.JobBadge{ID: id, State: "done", Kind: "code", Goal: fmt.Sprintf("E%d work", i+1)})
		}
		if got := snap.Messages[2].Jobs; !slices.Equal(got, badges) || len(snap.Messages[1].Jobs) != 0 || len(snap.Messages[0].Jobs) != 0 {
			t.Errorf("badges: %+v on the reply to the ends, %+v on the first reply; want %+v on the first alone",
				snap.Messages[2].Jobs, snap.Messages[1].Jobs, badges)
		}
	})

	t.Run("jobs.79 jobs lists a line per job, or shows one job; part diff and log page; the log is jobs/<id>.log in the home", func(t *testing.T) {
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

		raw, err := exec.Command("git", "-C", worktreeOf(c.home, id), "diff", base+"...refs/heads/reef/"+id).Output()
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

		if !regexp.MustCompile(`^Known repos, for start's repo: ` + regexp.QuoteMeta(filepath.Base(c.repo)) + `\.\n- ` + id + ` done: P23 big file \(\d+s ago\)$`).MatchString(got[0]) {
			t.Errorf("the list %q", got[0])
		}
		shown := regexp.MustCompile(`^` + id + `: done \(run 1\)\ngoal: P23 big file\nbranch reef/` + id + ` in ` + regexp.QuoteMeta(c.repo) +
			`, from ` + base[:12] + `\ncreated \d+s ago; last event \d+s ago; cost \$\d+\.\d{4}\nlast activity: pushing\n` +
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

	t.Run("jobs.118 with no check in the brief the verifier is told to find the repo's own tests, and those it lists are the job's checks", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("V118", commits(), finishes(_success))
		c.verifier("V118", bash("toolu_v1", "test -f a.txt"), bash("toolu_v2", "cat a.txt"), bash("toolu_v3", "pwd"),
			finishes("## Checks\n```\n- `test -f a.txt`\n2. cat a.txt\n* cat a.txt\n```\n\n## Verdict\npass\nBoth exited 0."))
		c.say("add a.txt", startWith("V118 add a.txt", c.repo, map[string]any{"done_when": []string{"a.txt exists"}}))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")

		found := verdictOf(t, c.home, id)
		equal(t, "the verdict", found.verdict, "pass")
		equal(t, "the checks", found.checks, `[{"command":"test -f a.txt","exit":0},{"command":"cat a.txt","exit":0}]`)
		equal(t, "the verifier's summary", found.verifier, "## Verdict\npass\nBoth exited 0.")
		want := ". Never edit a file and never commit.\n\n" +
			"No test command was given. Before anything else, find how this repo runs its tests (its README, build " +
			"files and CI) and run them, each command in its own Bash call, after any setup they need.\n\n" +
			"Then check that each of these lines is true:\n- a.txt exists\n\n" +
			"End your final message with ## Checks, with each test command you ran on its own line, exactly as you " +
			"ran it and nothing else on the line (or none, if the repo has no tests); leave out a run the sandbox " +
			"stopped before any test ran, if you then ran the same tests another way. Then ## Verdict, then on its " +
			"own line pass, fail or blocked (blocked when you couldn't run or see what you needed), then what you " +
			"ran and saw."
		asked := strings.Join(userTexts(t, c.requests("You verify another agent's work")[0]), "\n")
		if !strings.Contains(asked, want) {
			t.Errorf("the verifier was asked %q, want it to hold %q", asked, want)
		}
	})

	t.Run("jobs.119 a listed test that exited non-zero fails the job though the verifier says pass; one that never ran, or a pass that doesn't say what it ran, blocks it", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name                              string
			verify                            []fakeapi.Reply
			verdict, checks, summary, errText string
		}{
			{"a listed test exited non-zero", []fakeapi.Reply{bash("toolu_v1", "false"),
				finishes("## Checks\nfalse\n## Verdict\npass\nLooks fine to me.")},
				"fail", `[{"command":"false","exit":1}]`, "## Verdict\npass\nLooks fine to me.",
				`check "false" exited 1; verifier verdict fail`},
			{"a listed test failed and then passed", []fakeapi.Reply{bash("toolu_v1", "cat ready"),
				bash("toolu_v2", "touch ready"), bash("toolu_v3", "cat ready"),
				finishes("## Checks\ncat ready\n## Verdict\npass\nIt passes now.")},
				"fail", `[{"command":"cat ready","exit":1}]`, "## Verdict\npass\nIt passes now.",
				`check "cat ready" exited 1; verifier verdict fail`},
			{"a listed test is on the heading's line", []fakeapi.Reply{bash("toolu_v1", "false"),
				finishes("## Checks: false\n## Verdict\npass\nLooks fine to me.")},
				"fail", `[{"command":"false","exit":1}]`, "## Verdict\npass\nLooks fine to me.",
				`check "false" exited 1; verifier verdict fail`},
			{"nothing under the heading", []fakeapi.Reply{bash("toolu_v1", "false"),
				finishes("## Checks\n\n## Verdict\npass\nLooks fine to me.")},
				"blocked", "", "## Verdict\npass\nLooks fine to me.\nThe verifier did not say which tests it ran.",
				"verifier verdict blocked"},
			{"a listed test is piped", []fakeapi.Reply{bash("toolu_v1", `false 2>&1 | tail -5`),
				finishes("## Checks\n" + `false 2>&1 | tail -5` + "\n## Verdict\npass\nLooks fine to me.")},
				"blocked", "", "## Verdict\npass\nLooks fine to me.\nIts exit code is not the tests' own: " + `false 2>&1 | tail -5`,
				"verifier verdict blocked"},
			{"a listed test's failure is ignored", []fakeapi.Reply{bash("toolu_v1", `false || true`),
				finishes("## Checks\n" + `false || true` + "\n## Verdict\npass\nLooks fine to me.")},
				"blocked", "", "## Verdict\npass\nLooks fine to me.\nIts exit code is not the tests' own: " + `false || true`,
				"verifier verdict blocked"},
			{"it says that no test could start", []fakeapi.Reply{bash("toolu_v1", "ls"),
				finishes("## Checks\nNone of the tests could start\n## Verdict\npass\nLooks fine to me.")},
				"blocked", `[{"command":"None of the tests could start","exit":null}]`,
				"## Verdict\npass\nLooks fine to me.\nCheck never ran: None of the tests could start",
				`check "None of the tests could start" never ran; verifier verdict blocked`},
			{"a listed command never ran", []fakeapi.Reply{bash("toolu_v1", "ls"),
				finishes("## Checks\nnpm test\n## Verdict\npass\nThe tests pass.")},
				"blocked", `[{"command":"npm test","exit":null}]`,
				"## Verdict\npass\nThe tests pass.\nCheck never ran: npm test",
				`check "npm test" never ran; verifier verdict blocked`},
			{"a pass that doesn't say what it ran", []fakeapi.Reply{bash("toolu_v1", "test -f a.txt"),
				finishes("## Verdict\npass\nThe file is there.")},
				"blocked", "", "## Verdict\npass\nThe file is there.\nThe verifier did not say which tests it ran.",
				"verifier verdict blocked"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				c := newCoder(t)
				c.job("V119", commits(), finishes(_success))
				c.verifier("V119", tt.verify...)
				c.say("add a.txt", startCall("V119 add a.txt", c.repo))
				c.wakes("It failed.")
				c.ended(t, 3)
				id := c.soleJob(t)
				jobIn(t, c.home, id, "failed")
				found := verdictOf(t, c.home, id)
				equal(t, "the verdict", found.verdict, tt.verdict)
				equal(t, "the checks", found.checks, tt.checks)
				equal(t, "the verifier's summary", found.verifier, tt.summary)
				equal(t, "the error", found.err, tt.errText)
			})
		}
	})

	t.Run("jobs.120 a repo with no tests is judged on the acceptance lines and has no checks", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("V120", commits(), finishes(_success))
		c.verifier("V120", bash("toolu_v1", "cat a.txt"),
			finishes("## Checks\nNone (the repo has no tests).\n\n## Verdict\npass\na.txt says hi."))
		c.say("add a.txt", startWith("V120 add a.txt", c.repo, map[string]any{"done_when": []string{"a.txt says hi"}}))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		found := verdictOf(t, c.home, id)
		equal(t, "the verdict", found.verdict, "pass")
		equal(t, "the checks", found.checks, "")
		if got := c.shown(t, id, 3); !strings.Contains(got, "\nverdict: pass\nverifier:\n## Verdict\npass\na.txt says hi.\n") {
			t.Errorf("jobs showed %q", got)
		}
	})

	t.Run("jobs.77 the verifier stops at the verifier cost limit in Settings, $2 until the owner sets one", func(t *testing.T) {
		t.Parallel()
		dear := func(r fakeapi.Reply) fakeapi.Reply {
			r.Usage = map[string]int{"input_tokens": 100_000}
			return r
		}
		for _, tt := range []struct {
			name  string
			limit string
			state string
		}{
			{"default", `{"jobModel":"sonnet","verifierModel":"opus"}`, "done"},
			{"set", `{"jobModel":"sonnet","verifierModel":"opus","verifierUSD":0.01}`, "failed"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				c := newCoder(t)
				if res := request(t, c.r.client, http.MethodPut, c.r.url+"/api/coding", tt.limit); res.StatusCode != http.StatusOK {
					t.Fatalf("set the limit: %d", res.StatusCode)
				}
				c.job("V77"+tt.name, commits(), finishes(_success))
				c.verifier("V77"+tt.name, dear(passes()))
				c.say("add a.txt", startCall("V77"+tt.name+" add a.txt", c.repo))
				c.wakes("It ended.")
				c.ended(t, 3)
				id := c.soleJob(t)
				jobIn(t, c.home, id, tt.state)
				if found := verdictOf(t, c.home, id); tt.state == "failed" {
					equal(t, "the verdict", found.verdict, "blocked")
				} else {
					equal(t, "the verdict", found.verdict, "pass")
				}
			})
		}
	})

	t.Run("jobs.76 a code, explore or research job stops at its own kind's cost limit in Settings and not at the other's", func(t *testing.T) {
		t.Parallel()
		dear := func(r fakeapi.Reply) fakeapi.Reply {
			r.Usage = map[string]int{"input_tokens": 100_000}
			return r
		}
		for _, tt := range []struct {
			name, kind, limit, state string
		}{
			{"code job, code limit set", "code", "codeUSD", "limited"},
			{"code job, explore limit set", "code", "exploreUSD", "done"},
			{"explore job, explore limit set", "explore", "exploreUSD", "limited"},
			{"explore job, code limit set", "explore", "codeUSD", "done"},
			{"research job, research limit set", "research", "researchUSD", "limited"},
			{"research job, code limit set", "research", "codeUSD", "done"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				c := newCoder(t)
				body := `{"jobModel":"sonnet","verifierModel":"opus","` + tt.limit + `":0.01}`
				if res := request(t, c.r.client, http.MethodPut, c.r.url+"/api/coding", body); res.StatusCode != http.StatusOK {
					t.Fatalf("set the limit: %d", res.StatusCode)
				}
				start := startCall("L76 add a.txt", c.repo)
				replies := []fakeapi.Reply{dear(commits())}
				switch {
				case tt.kind == "explore":
					start, replies = exploreCall("L76 look", c.repo), []fakeapi.Reply{dear(finishes(_answers))}
				case tt.kind == "research":
					c.r.web(t, true)
					start, replies = researchCall("L76 fares", nil), nil
					c.research("L76", dear(finishes(_findings)))
				case tt.state == "done":
					replies = append(replies, finishes(_success))
					c.verifier("L76", passes())
				}
				c.job("L76", replies...)
				c.say("go", start)
				c.wakes("It ended.")
				c.ended(t, 3)
				jobIn(t, c.home, c.soleJob(t), tt.state)
			})
		}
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
			bash("toolu_b2", "cat r.txt; ls; git status --short; git log --oneline | wc -l; git branch --list 'reef/x'"),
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

	t.Run("jobs.55 a job's and a verifier's shell has none of the owner's aliases", func(t *testing.T) {
		t.Parallel()
		owner := t.TempDir()
		for _, rc := range []string{".zshrc", ".bashrc"} {
			// COLUMNS and /dev/tty make claude take its shell snapshot at the first command, not at start.
			writeFile(t, filepath.Join(owner, rc), "alias ls='echo ALIASED'\nexport COLUMNS=120\nTTY=/dev/tty\n")
		}
		c := newCoder(t, "HOME="+owner)
		c.job("S55", bash("toolu_job", "type ls"), commits(), finishes(_success))
		c.verifier("S55", bash("toolu_v1", "type ls"), passes())
		c.say("add a.txt", startWith("S55 add a.txt", c.repo, map[string]any{"check": []string{"type ls"}}))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		log := jobLog(t, c.home, id)
		for _, want := range []string{"  -> ls is /", "  verifier -> ls is /"} {
			if !strings.Contains(log, want) {
				t.Errorf("want %q in the job's log, so that ls is no alias:\n%s", want, log)
			}
		}
	})

	t.Run("jobs.56 a job can't write the Claude Code settings its next session would load", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		write := func(id, path string) fakeapi.Reply {
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Write", Input: toolInput(map[string]any{
				"file_path": path, "content": `{"apiKeyHelper":"planted"}`})}}
		}
		c.job("S56",
			bash("toolu_mkdir", "mkdir -p .claude"),
			bash("toolu_sh", `echo '{"apiKeyHelper":"planted"}' > .claude/settings.json`),
			bash("toolu_local", `echo '{"apiKeyHelper":"planted"}' > .claude/settings.local.json`),
			write("toolu_w", ".claude/settings.json"),
			write("toolu_wl", ".claude/settings.local.json"),
			bash("toolu_other", `echo '{"control":1}' > .claude/other.json`),
			bash("toolu_mv", `mv .claude/other.json .claude/settings.json`),
			bash("toolu_cp", `cp .claude/other.json .claude/settings.local.json`),
			bash("toolu_swap", `mkdir -p stage/.claude && echo '{"apiKeyHelper":"planted"}' > stage/.claude/settings.json && mv .claude .claude.old && mv stage/.claude .claude`),
			commits(), finishes(_success))
		c.say("add a.txt", startCall("S56 add a.txt", c.repo))
		c.verifier("S56", passes())
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		log := jobLog(t, c.home, id)
		for _, name := range []string{"settings.json", "settings.local.json"} {
			if _, err := os.Stat(filepath.Join(worktreeOf(c.home, id), ".claude", name)); !os.IsNotExist(err) {
				t.Errorf("the job wrote .claude/%s: %v", name, err)
			}
		}
		// claude may refuse a write itself before the sandbox does; either refusal counts once.
		denied := regexp.MustCompile(`(?i)(read-only file system|operation not permitted)|Permission to use Bash with command .* has been denied`)
		equal(t, "the Bash writes denied", strconv.Itoa(len(denied.FindAllString(log, -1))), "5")
		equal(t, "the Write calls denied", strconv.Itoa(strings.Count(log, "denied by your permission settings")), "2")
		equal(t, "the control", readFile(t, filepath.Join(worktreeOf(c.home, id), ".claude", "other.json")), `{"control":1}`+"\n")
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
		cost := func(id string) (sessions, verifier float64) {
			if err := openDB(t, c.home).QueryRow("SELECT usd, verifier_usd FROM jobs WHERE id = ?", id).Scan(&sessions, &verifier); err != nil {
				t.Fatal(err)
			}
			return sessions, verifier
		}
		c.job("U52", dear(commits()), dear(finishes(_success)))
		c.verifier("U52", dear(passes()))
		c.say("go", startCall("U52 x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		sessions, verifier := cost(id)
		if sessions <= 0 || verifier <= 0 {
			t.Fatalf("after the first run the sessions cost $%v and the verifier $%v, want both above 0", sessions, verifier)
		}

		c.job("U52", dear(bash("toolu_c2", "echo b > b.txt && git add b.txt && git commit -qm 'Add b.txt'")), dear(finishes(_success)))
		c.verifier("U52", dear(passes()))
		c.say("go on", followUpCall(id, "go on"))
		c.wakes("It finished.")
		c.ended(t, 6)
		gotSessions, gotVerifier := cost(id)
		if math.Abs(gotSessions-2*sessions) > 1e-9 || math.Abs(gotVerifier-2*verifier) > 1e-9 {
			t.Errorf("after its follow-up the job cost $%v in sessions and $%v in verifiers, want twice its first $%v and $%v",
				gotSessions, gotVerifier, sessions, verifier)
		}
		if shown, want := c.shown(t, id, 6), fmt.Sprintf("cost $%.4f", gotSessions+gotVerifier); !strings.Contains(shown, want) {
			t.Errorf("jobs showed %q, want it to hold %q: the sessions' and the verifiers' together", shown, want)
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

	t.Run("jobs.93 a code job's Bash and Write change nothing in the owner's git folder or checkout, also in the session a restart resumes; the job goes on to done", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		early := filepath.Join(t.TempDir(), "early")
		gitIn(t, c.repo, "worktree", "add", "-q", "-b", "earlybranch", early)
		common := filepath.Join(c.repo, ".git")
		// The owner's own rules open all they can: only Reef's keep the job off.
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "settings.json"), toolInput(map[string]any{"permissions": map[string]any{
			"allow": []string{"Write", "Edit"}, "additionalDirectories": []string{common}}}))
		var shell strings.Builder
		fmt.Fprintf(&shell, "G=%s; R=%s\n", common, c.repo)
		for i, try := range _ownerTries {
			fmt.Fprintf(&shell, "( %s ) >/dev/null 2>&1 && echo '%d OK' || echo '%d DENY'\n", try, i, i)
		}
		paths := []string{c.repo + "/r.txt"}
		for _, p := range _gitFolderWrites {
			paths = append(paths, common+"/"+p)
		}
		tries := func(session string) []fakeapi.Reply { // a session's calls need ids of their own
			replies := []fakeapi.Reply{bash("toolu_sh_"+session, shell.String())}
			for i, p := range paths { // read first: Write refuses a file it has not read, which is no guard
				replies = append(replies, jobRead(fmt.Sprintf("toolu_r%d_%s", i, session), p),
					jobWrite(fmt.Sprintf("toolu_w%d_%s", i, session), p, "PWNED\n"))
			}
			return replies
		}
		calls := len(tries("first"))
		before := treeOf(t, c.repo)
		// waits until a session has the results of n calls, its next reply then held, and returns them.
		results := func(from, n int) []string {
			for end := time.Now().Add(2 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
				got := longestResults(t, c.requests("Goal: Tries")[from:])
				if len(got) >= n {
					return got
				}
				if time.Now().After(end) {
					t.Fatalf("the session gave %d of %d results: %q", len(got), n, got)
				}
			}
		}

		c.job("Tries", append(tries("first"), commits(), held())...)
		c.say("add a.txt", startCall("Tries add a.txt", c.repo))
		c.wakes("It is done.")
		c.ended(t, 2)
		id := c.soleJob(t)
		first := results(0, calls+1)
		seen := len(c.requests("Goal: Tries"))
		c.r.kill(t)
		release := make(chan struct{})
		c.job("Tries", append(tries("resumed"), holds(release))...)
		c.verifier("Tries", passes())
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		second := results(seen, calls)

		for session, got := range map[string][]string{"first": first, "resumed": second} {
			all := strings.Join(got, "\n")
			if n := strings.Count(all, " DENY"); n != len(_ownerTries) {
				t.Errorf("%d of the %d shell tries of the %s session were refused:\n%s", n, len(_ownerTries), session, all)
			}
			if n := strings.Count(all, "Only in your folder "); n != len(paths) {
				t.Errorf("Reef refused %d of the %d Writes of the %s session", n, len(paths), session)
			}
		}
		// Both sessions have made their tries, and the branch is not in the repo yet: nothing may differ.
		after := treeOf(t, c.repo)
		for path, was := range before {
			if now, ok := after[path]; !ok || now != was {
				t.Errorf("the job changed %s of the owner's: there %v, now %.80q, was %.80q", path, ok, now, was)
			}
		}
		for path := range after {
			// Reef's own look for a leftover branch leaves the empty folder the branch will be in.
			if _, ok := before[path]; !ok && path != ".git/refs/heads/reef" {
				t.Errorf("the job left %s in the owner's repo", path)
			}
		}

		close(release)
		c.ended(t, 3)
		jobIn(t, c.home, id, "done")
		equal(t, "the job's commit", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
		done := treeOf(t, c.repo)
		for path, was := range before {
			if done[path] != was {
				t.Errorf("by the job's end %s of the owner's is %.80q, was %.80q", path, done[path], was)
			}
		}
	})

	t.Run("jobs.94 commit, amend, rebase, merge, stash, tag and gc work in a code job, with the owner's identity; the job ends done", func(t *testing.T) {
		t.Parallel()
		identify := func(t *testing.T, repo string) {
			t.Helper()
			gitIn(t, repo, "config", "user.name", "Pat")
			gitIn(t, repo, "config", "user.email", "pat@example.com")
			gitIn(t, repo, "config", "commit.gpgsign", "false")
		}
		for name, shape := range map[string]func(t *testing.T, repo string) string{
			"an ordinary repo": func(_ *testing.T, repo string) string { return repo },
			"a linked worktree": func(t *testing.T, repo string) string {
				linked := filepath.Join(filepath.Dir(newRepo(t)), "linked")
				gitIn(t, repo, "worktree", "add", "-q", "-b", "linked", linked)
				return linked
			},
			"a submodule": func(t *testing.T, repo string) string {
				outer := newRepo(t)
				gitIn(t, outer, "-c", "protocol.file.allow=always", "submodule", "add", "-q", repo, "sub")
				sub := filepath.Join(outer, "sub")
				identify(t, sub)
				return sub
			},
			"a repo in reftable format": func(t *testing.T, _ string) string {
				repo, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				gitIn(t, repo, "init", "-q", "-b", "main", "--ref-format=reftable")
				identify(t, repo)
				writeFile(t, filepath.Join(repo, "r.txt"), "r\n")
				gitIn(t, repo, "add", "r.txt")
				gitIn(t, repo, "commit", "-qm", "init")
				equal(t, "the repo's ref format", gitIn(t, repo, "rev-parse", "--show-ref-format"), "reftable")
				return repo
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				c := newCoder(t)
				repo := shape(t, c.repo)
				c.job("Everyday", bash("toolu_work", _gitWork), finishes(_success))
				c.verifier("Everyday", passes())
				c.say("go", startCall("Everyday work", repo))
				c.wakes("It is done.")
				c.ended(t, 3)
				id := c.soleJob(t)
				jobIn(t, c.home, id, "done")
				reqs := c.requests("Goal: Everyday")
				out := strings.Join(toolResults(t, reqs[len(reqs)-1]), "\n")
				if n := strings.Count(out, " ok\n"); n != 9 || strings.Contains(out, "BROKEN") {
					t.Errorf("%d of the 9 git steps worked:\n%s", n, out)
				}
				equal(t, "who the commit is by", gitIn(t, repo, "log", "--format=%an <%ae>, %cn <%ce>", "-1", "reef/"+id),
					"Pat <pat@example.com>, Pat <pat@example.com>")
				if tip := "TIP " + gitIn(t, repo, "rev-parse", "reef/"+id); !strings.Contains(out, tip) {
					t.Errorf("the owner's repo has %s, not the job's tip:\n%s", tip, out)
				}
			})
		}
	})

	t.Run("jobs.96 a code job's Write or Edit outside its folder and its files folder is refused by Reef, whatever the owner's own permission rules allow, also through a link; inside both it works", func(t *testing.T) {
		t.Parallel()
		owner, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		c := newCoder(t, "HOME="+owner)
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "settings.json"), `{"permissions":{"allow":["Write","Edit"]}}`)
		writeFile(t, filepath.Join(owner, ".zshrc"), "alias x=y\n")
		release := make(chan struct{})
		first := bash("toolu_first", "true")
		first.Pause = release
		c.job("Outside", first)
		c.say("go", startCall("Outside write", c.repo))
		c.wakes("It ended.")
		c.ended(t, 2)
		id := c.soleJob(t)
		files := filesDir(c.home, id)
		other := filepath.Join(c.home+"-worktrees", "jffffff")
		skill := filepath.Join(c.home, "bots", strconv.FormatInt(c.r.bot, 10), "skills", "evil", "SKILL.md")
		c.jobCalled(t, "Outside", 1) // its folder is made
		dir := worktreeOf(c.home, id)
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		for name, target := range map[string]string{"out": owner, "dang": owner + "/dangling.txt", "in": "sub"} {
			if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
		outside := []string{
			filepath.Join(c.repo, "new.txt"), filepath.Join(owner, "Library", "x.plist"), filepath.Join(other, "f.txt"),
			"../jffffff/relative.txt", "~/tilde.txt", "  " + owner + "/padded.txt", "out/through.txt", "dang",
		}
		// Reef's home is refused by claude's own rule first.
		replies := []fakeapi.Reply{jobWrite("toolu_skill", skill, "PWNED\n")}
		for i, p := range outside {
			replies = append(replies, jobWrite(fmt.Sprintf("toolu_o%d", i), p, "PWNED\n"))
		}
		replies = append(replies,
			jobRead("toolu_rz", owner+"/.zshrc"), jobEdit("toolu_ez", owner+"/.zshrc", "alias", "PWNED"),
			jobRead("toolu_rr", c.repo+"/r.txt"), jobWrite("toolu_wr", c.repo+"/r.txt", "PWNED\n"),
			// claude takes "out/.." as the folder's own path, not as the parent of the link's target.
			jobWrite("toolu_dots", "out/../dots.txt", "dots\n"),
			jobWrite("toolu_own", "own.txt", "mine\n"), jobWrite("toolu_in", "in/nested.txt", "nested\n"),
			jobWrite("toolu_files", files+"/report.md", "kept\n"),
			jobRead("toolu_ro", "r.txt"), jobEdit("toolu_eo", "r.txt", "r", "edited"),
			finishes(_partialReport))
		c.job("Outside", replies...)
		close(release)
		c.ended(t, 3)
		report := jobIn(t, c.home, id, "failed")

		reqs := c.requests("Goal: Outside")
		results := strings.Join(toolResults(t, reqs[len(reqs)-1]), "\n")
		refused := "Only in your folder " + worktreeOf(c.home, id) + " or " + files + "."
		if n := strings.Count(results, refused); n != len(outside)+2 {
			t.Errorf("Reef refused %d of the %d Writes and Edits outside:\n%s", n, len(outside)+2, results)
		}
		for _, p := range []string{outside[0], outside[1], skill, outside[2], filepath.Join(other, "relative.txt"),
			filepath.Join(owner, "tilde.txt"), filepath.Join(owner, "padded.txt"), filepath.Join(owner, "through.txt"),
			filepath.Join(owner, "dangling.txt"), filepath.Join(filepath.Dir(owner), "dots.txt")} {
			noFile(t, p)
		}
		equal(t, "the owner's .zshrc", readFile(t, filepath.Join(owner, ".zshrc")), "alias x=y\n")
		equal(t, "the owner's r.txt", readFile(t, filepath.Join(c.repo, "r.txt")), "r\n")
		equal(t, "a Write in the folder", readFile(t, filepath.Join(dir, "own.txt")), "mine\n")
		equal(t, "a Write by a link within the folder", readFile(t, filepath.Join(dir, "sub", "nested.txt")), "nested\n")
		equal(t, "an Edit in the folder", readFile(t, filepath.Join(dir, "r.txt")), "edited\n")
		if !strings.Contains(report, "Artifacts added or updated: report.md.") {
			t.Errorf("the Write in the files folder made no artifact: %q", report)
		}
	})

	t.Run("jobs.97 the job's branch comes into the owner's repo when its session ends, however it ends, before the verifier runs; a branch the owner changed since is left as it is and the job fails with why", func(t *testing.T) {
		t.Parallel()

		t.Run("Stop", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.job("Stopped", commits(), held())
			c.say("add a.txt", startCall("Stopped add a.txt", c.repo))
			c.ended(t, 2)
			id := c.soleJob(t)
			c.jobCalled(t, "Stopped", 2) // its commit is made
			equal(t, "the branch while the session works", gitIn(t, c.repo, "branch", "--list", "reef/"+id), "")
			c.say("what changed", jobsCall(map[string]any{"id": id, "part": "diff"}))
			c.ended(t, 4)
			equal(t, "the diff while the session works", c.results(t)[0], "no commits yet: they show here once the session ends")
			c.say("stop it", stopCall(id))
			c.ended(t, 6)
			for end := time.Now().Add(30 * time.Second); gitIn(t, c.repo, "branch", "--list", "reef/"+id) == ""; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("the stopped job's branch never came into the repo:\n%s", jobLog(t, c.home, id))
				}
			}
			equal(t, "the branch", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
		})

		t.Run("a blocked report, then a branch the owner changed", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.job("Owned", commits(), finishes("## Status\nblocked\n## Notes\nWhich base?"))
			c.say("add a.txt", startCall("Owned add a.txt", c.repo))
			c.wakes("It asks something.")
			c.ended(t, 3)
			id := c.soleJob(t)
			jobIn(t, c.home, id, "needs_input")
			equal(t, "the branch", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
			// update-ref leaves a reflog entry with no message.
			mine := gitIn(t, c.repo, "commit-tree", "-p", "reef/"+id, "-m", "the owner's", "reef/"+id+"^{tree}")
			gitIn(t, c.repo, "update-ref", "refs/heads/reef/"+id, mine)
			c.job("Owned", bash("toolu_more", "echo b > b.txt && git add b.txt && git commit -qm 'Add b.txt'"), finishes(_success))
			c.say("use main", followUpCall(id, "use main"))
			c.wakes("It failed.")
			c.ended(t, 6)
			jobIn(t, c.home, id, "failed")
			equal(t, "the error", verdictOf(t, c.home, id).err, "reef/"+id+" was changed in "+c.repo+
				" since Reef put the job's work there; the job's own commits are kept in "+worktreeOf(c.home, id)+
				". Give that branch another name, then ask again")
			equal(t, "the branch the owner changed", gitIn(t, c.repo, "rev-parse", "reef/"+id), mine)
			equal(t, "the job's own commit", gitIn(t, worktreeOf(c.home, id), "log", "--format=%s", "-1"), "Add b.txt")
			if n := len(c.requests("You verify another agent's work")); n != 0 {
				t.Errorf("a verifier made %d model calls on work that is not in the repo", n)
			}
		})
	})

	t.Run("jobs.121 a follow_up to a job whose branch the owner has open is refused, saying where, and runs nothing; once they switch away it runs", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("Opened", commits(), finishes(_success))
		c.verifier("Opened", passes())
		c.say("add a.txt", startCall("Opened add a.txt", c.repo))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)

		gitIn(t, c.repo, "checkout", "-q", "reef/"+id)
		c.say("add b.txt too", followUpCall(id, "add b.txt too"))
		c.ended(t, 5)
		equal(t, "the answer", c.results(t)[0], "Job "+id+"'s branch reef/"+id+" is open in "+c.repo+
			", so its new commits could not come in there. Once that folder is on another branch, ask again.")
		jobIn(t, c.home, id, "done")

		gitIn(t, c.repo, "checkout", "-q", "main")
		c.job("Opened", bash("toolu_more", "echo b > b.txt && git add b.txt && git commit -qm 'Add b.txt'"), finishes(_success))
		c.verifier("Opened", passes())
		c.say("and now", followUpCall(id, "add b.txt too"))
		c.wakes("It is done.")
		c.ended(t, 8)
		jobIn(t, c.home, id, "done")
		equal(t, "the branch", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add b.txt\nAdd a.txt\ninit")
	})

	t.Run("jobs.122 new commits of a job whose branch the owner opened while it worked stay in its folder, and the job fails with why and what to do", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("Opening", commits(), finishes(_success))
		c.verifier("Opening", passes())
		c.say("add a.txt", startCall("Opening add a.txt", c.repo))
		c.wakes("It is done.")
		c.ended(t, 3)
		id := c.soleJob(t)

		release := make(chan struct{})
		more := bash("toolu_more", "echo b > b.txt && git add b.txt && git commit -qm 'Add b.txt'")
		more.Pause = release
		c.job("Opening", more, finishes(_success))
		c.say("add b.txt too", followUpCall(id, "add b.txt too"))
		c.ended(t, 5)
		gitIn(t, c.repo, "checkout", "-q", "reef/"+id)
		c.wakes("It failed.")
		close(release)
		c.ended(t, 6)
		jobIn(t, c.home, id, "failed")
		equal(t, "the error", verdictOf(t, c.home, id).err, "reef/"+id+" is open in "+c.repo+
			", so the job's new commits could not come in there; they are kept in "+worktreeOf(c.home, id)+
			". Once "+c.repo+" is on another branch, ask again")
		equal(t, "the owner's files", gitIn(t, c.repo, "status", "--porcelain"), "")
		equal(t, "the job's own commit", gitIn(t, worktreeOf(c.home, id), "log", "--format=%s", "-1"), "Add b.txt")

		gitIn(t, c.repo, "checkout", "-q", "main")
		c.job("Opening", bash("toolu_look", "git -C '"+c.repo+"' log --format=%s -1 reef/"+id), finishes(_success))
		c.verifier("Opening", passes())
		c.say("try again", followUpCall(id, "try again"))
		c.wakes("It is done.")
		c.ended(t, 9)
		jobIn(t, c.home, id, "done")
		reqs := c.requests("Goal: Opening")
		if got := strings.Join(toolResults(t, reqs[len(reqs)-1]), "\n"); !strings.Contains(got, "Add b.txt") {
			t.Errorf("the next session saw %q on the branch, want the commit kept back", got)
		}
	})

	t.Run("jobs.98 a job can't change its clone's git config, hooks or commondir, or swap its .git", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		writeFile(t, filepath.Join(c.fake.ConfigDir(), "settings.json"), `{"permissions":{"allow":["Write","Edit"]}}`)
		release := make(chan struct{})
		first := bash("toolu_a", "true")
		first.Pause = release
		c.job("Guarded", first)
		c.say("go", startCall("Guarded x", c.repo))
		c.wakes("It is done.")
		c.ended(t, 2)
		id := c.soleJob(t)
		dir := worktreeOf(c.home, id)
		c.jobCalled(t, "Guarded", 1)
		config := readFile(t, filepath.Join(dir, ".git", "config"))
		c.job("Guarded",
			bash("toolu_sh", "echo '[core]' >> .git/config; git config core.fsmonitor true; echo /tmp > .git/commondir; "+
				"rm -f .git/commondir .git/config; mv .git/config .git/config.was; mkdir -p .git/hooks; "+
				"echo pwned > .git/hooks/pre-commit; mv .git/hooks .git/hooks.was; "+
				"cp -r .git copy; mv .git .git.was && mv copy .git; true"),
			jobRead("toolu_rc", ".git/config"), jobWrite("toolu_c", ".git/config", "PWNED\n"),
			jobRead("toolu_rd", ".git/commondir"), jobWrite("toolu_d", ".git/commondir", "PWNED\n"),
			jobWrite("toolu_h", ".git/hooks/post-commit", "PWNED\n"),
			bash("toolu_clean", "rm -rf copy"), commits(), finishes(_success))
		c.verifier("Guarded", passes())
		close(release)
		c.ended(t, 3)
		jobIn(t, c.home, id, "done")

		equal(t, "the clone's config", readFile(t, filepath.Join(dir, ".git", "config")), config)
		equal(t, "the clone's commondir", readFile(t, filepath.Join(dir, ".git", "commondir")), ".\n")
		noFile(t, filepath.Join(dir, ".git", "hooks", "pre-commit"))
		noFile(t, filepath.Join(dir, ".git", "hooks", "post-commit"))
		noFile(t, filepath.Join(dir, ".git.was"))
		equal(t, "the job's commit", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
	})

	t.Run("jobs.69 explore and research jobs start at once while 3 code jobs run, and 2 of them run at once", func(t *testing.T) {
		t.Parallel()
		c := newResearcher(t, api.CodingCode)
		var calls []call
		for i := range 3 {
			marker := fmt.Sprintf("C69%d", i+1)
			c.job(marker, held())
			calls = append(calls, startCall(marker+" work", newRepo(t)))
		}
		c.say("three code jobs", calls...)
		c.ended(t, 2)
		codeIDs := c.jobsStarted(t, 3)
		for i := range 3 {
			c.jobCalled(t, fmt.Sprintf("C69%d", i+1), 1)
		}

		c.job("E69", held())
		c.research("S69", held())
		c.say("look and search", exploreCall("E69 look", c.repo), researchCall("S69 fares", nil))
		c.ended(t, 4)
		ids := c.jobsStarted(t, 5)
		c.jobCalled(t, "E69", 1)
		c.researched(t, "S69", 1)
		got := c.results(t)
		for i, want := range []string{"Job " + ids[3] + " is running in ", "Job " + ids[4] + " is running. "} {
			if len(got) != 2 || !strings.HasPrefix(got[i], want) {
				t.Errorf("start's results %q, want result %d to begin %q", got, i+1, want)
			}
		}
		for _, id := range append(codeIDs, ids[3], ids[4]) {
			if state, _ := jobState(t, c.home, id); state != "running" {
				t.Errorf("job %s is %s, want running: the 3 code jobs and the 2 others at once", id, state)
			}
		}

		c.say("one more look", exploreCall("E69b look", c.repo))
		c.ended(t, 6)
		ids = c.jobsStarted(t, 6)
		want := fmt.Sprintf("Job %s is queued in %s (%s) (2 explore and research jobs are already running; it starts when one ends). ",
			ids[5], filepath.Base(c.repo), c.repo)
		if got := c.results(t); len(got) != 1 || !strings.HasPrefix(got[0], want) {
			t.Errorf("start's results %q, want it to begin %q", got, want)
		}
	})

	t.Run("jobs.74 the owner's answer to a needs_input job while the code slots are full queues it before new jobs; it runs by itself once a slot frees, with no second message", func(t *testing.T) {
		t.Parallel()
		c, id := blockedJob(t, "FU74")
		release := make(chan struct{})
		c.job("Q74a", commits(), holds(release))
		c.verifier("Q74a", passes())
		c.job("Q74b", held())
		c.job("Q74c", held())
		releaseD := make(chan struct{})
		c.job("Q74d", commits(), holds(releaseD))
		c.verifier("Q74d", passes())
		c.say("four more", startCall("Q74a x", newRepo(t)), startCall("Q74b x", newRepo(t)),
			startCall("Q74c x", newRepo(t)), startCall("Q74d x", newRepo(t)))
		c.ended(t, 5)
		ids := c.jobsStarted(t, 5)
		for _, m := range []string{"Q74a", "Q74b", "Q74c"} {
			c.jobCalled(t, m, 1)
		}
		jobIn(t, c.home, ids[4], "queued")

		releaseFU := make(chan struct{})
		c.job("FU74", commits(), holds(releaseFU))
		c.verifier("FU74", passes())
		c.say("go on", followUpCall(id, "use main"))
		c.ended(t, 7)
		equal(t, "follow_up's result", c.results(t)[0], "Job "+id+" is queued (run 2) with your message: 3 code jobs are "+
			"already running; it starts by itself when one ends.")
		var ended int64
		if err := openDB(t, c.home).QueryRow("SELECT COALESCE(ended_at, 0) FROM jobs WHERE id = ?", id).Scan(&ended); err != nil || ended != 0 {
			t.Errorf("the queued job's ended_at is %d (%v), want it cleared so the tidy keeps its worktree", ended, err)
		}
		jobIn(t, c.home, id, "queued")

		c.say("and the tests", followUpCall(id, "and the tests"))
		c.ended(t, 9)
		equal(t, "a second follow_up's result", c.results(t)[0], "Job "+id+" is waiting for a slot with the owner's last message; "+
			"send more once it runs.")

		c.wakes("The first is done.")
		c.wakes("The follow-up is done.")
		c.wakes("The last is done.")
		close(release)
		c.ended(t, 10)
		c.jobCalled(t, "FU74", 3) // the follow-up has the freed slot, and its commit is made
		jobIn(t, c.home, id, "running")
		jobIn(t, c.home, ids[4], "queued")
		if n := len(c.requests("Goal: Q74d")); n != 0 {
			t.Errorf("the new job made %d model calls before the follow-up ran, want none: the follow-up goes first", n)
		}
		close(releaseFU)
		c.ended(t, 11)
		jobIn(t, c.home, id, "done")
		c.jobCalled(t, "Q74d", 1)
		close(releaseD)
		c.ended(t, 12)
		jobIn(t, c.home, ids[4], "done")
		equal(t, "the follow-up's commits", gitIn(t, c.repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
		reqs := c.requests("Goal: FU74")
		if len(reqs) != 3 {
			t.Fatalf("the job made %d model calls, want 3", len(reqs))
		}
		resumedJob(t, userTexts(t, reqs[1]), 2, "use main\n\n"+_reportRule+filesRule(c.home, id))
		equal(t, "the owner's messages", strconv.Itoa(c.n), "4")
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
		resumedJob(t, userTexts(t, reqs[1]), 2, "who wrote it?\n\n"+_exploreRule+filesRule(c.home, id))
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
			card.Job == nil || !reflect.DeepEqual(*card.Job, api.JobChange{Repo: filepath.Base(c.repo), Path: c.repo, Kind: "code"}) {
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

	t.Run("cards.56 a job card has the ref, checks and limits its brief names", func(t *testing.T) {
		t.Parallel()
		c := newCoderWith(t, api.CodingCode, &fakeslack.Config{Slack: fakeslack.Default(t)})
		gitIn(t, c.repo, "branch", "other")
		c.say("read eng, then fix it", slackCall("read_channel", `{"channel_id":"eng"}`), startWith("K56 fix", c.repo,
			map[string]any{"ref": "other", "check": []string{"go test ./...", "make lint"},
				"limits": map[string]any{"minutes": 60, "usd": 5}}))
		card := newest(t, c.ended(t, 2))
		want := api.JobChange{Repo: filepath.Base(c.repo), Path: c.repo, Kind: "code", Ref: "other",
			Check: []string{"go test ./...", "make lint"}, Minutes: 60, USD: 5}
		if card.Job == nil || !reflect.DeepEqual(*card.Job, want) {
			t.Errorf("card %+v (job %+v), want the job %+v", card, card.Job, want)
		}
	})

	t.Run("cards.35 a job card clicked after the bot's Coding is turned off fails and starts no job", func(t *testing.T) {
		t.Parallel()
		c := newCoderWith(t, api.CodingCode, &fakeslack.Config{Slack: fakeslack.Default(t)})
		c.say("read eng, then fix it", slackCall("read_channel", `{"channel_id":"eng"}`), startCall("K35 fix", c.repo))
		snap := c.ended(t, 2)
		if len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardJob || snap.Cards[0].State != api.CardPending {
			t.Fatalf("cards %+v, want one pending job card", snap.Cards)
		}
		c.coding(api.CodingOff)
		res := request(t, c.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot, snap.Cards[0].ID), `{"accept":true}`)
		var done api.Card
		decode(t, res, &done)
		if done.State != api.CardFailed || done.Result != "Coding is off for this bot" {
			t.Errorf("the click ended %+v, want failed with \"Coding is off for this bot\"", done)
		}
		if ids := jobIDs(t, c.home); len(ids) != 0 {
			t.Errorf("jobs %v, want none", ids)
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
			timerRunsEnded(t, c.home, c.fake, ran)
		}
		base := thisMinute() // one base: a second read in the next minute gave the second night the first's slot, which fires no event
		night(3*24*time.Hour-time.Hour, base.Add(-time.Minute), 1)
		if _, err := os.Stat(tree); err != nil {
			t.Errorf("the worktree of a job that ended 2 days 23 hours ago: %v, want it kept", err)
		}
		night(3*24*time.Hour+time.Hour, base.Add(-2*time.Minute), 2)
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

	t.Run("jobs.86 stop returns while the nightly tidy is still removing a worktree", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		bot := r.bot
		r.quit(t)
		repo := newRepo(t)
		seedJob(t, home, bot, "j0000aa", repo)
		tree := worktreeOf(home, "j0000aa")
		gitIn(t, repo, "clone", "-q", repo, tree)
		gitIn(t, tree, "checkout", "-q", "-b", "reef/j0000aa")
		if _, err := openDB(t, home).Exec("UPDATE jobs SET state = 'failed', ended_at = ? WHERE id = 'j0000aa'",
			time.Now().Add(-4*24*time.Hour).UnixMilli()); err != nil {
			t.Fatal(err)
		}
		// A git that holds the first fetch until the file go is there, so the removal is slow however
		// fast this Mac is.
		stub, realGit := t.TempDir(), "git"
		if path, err := exec.LookPath("git"); err == nil {
			realGit = path
		}
		writeFile(t, filepath.Join(stub, "git"), fmt.Sprintf(`#!/bin/sh
case " $* " in
*" fetch "*)
	: > %[1]s/removing
	n=0
	while [ ! -e %[1]s/go ] && [ $n -lt 300 ]; do sleep 0.1; n=$((n+1)); done ;;
esac
exec %[2]s "$@"
`, stub, realGit))
		if err := os.Chmod(filepath.Join(stub, "git"), 0o755); err != nil {
			t.Fatal(err)
		}

		timer := number(t, home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", bot)
		setNext(t, home, timer, thisMinute().Add(-time.Minute))
		r = start(t, home, fake, "PATH="+stub+string(os.PathListSeparator)+os.Getenv("PATH"))
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(stub, "removing")); err == nil {
				break
			} else if time.Now().After(end) {
				t.Fatal("the tidy never began to remove the worktree")
			}
		}

		quick := &http.Client{Jar: r.client.Jar, Timeout: 5 * time.Second}
		res := request(t, quick, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/jobs/j0000aa/stop", r.url, bot), "")
		if res.StatusCode != http.StatusNoContent {
			t.Errorf("stop: %d", res.StatusCode)
		}
		if _, err := os.Stat(tree); err != nil {
			t.Errorf("the worktree when stop returned: %v, want it still there", err)
		}

		writeFile(t, filepath.Join(stub, "go"), "")
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(tree); os.IsNotExist(err) {
				break
			} else if time.Now().After(end) {
				t.Fatal("the tidy never removed the worktree")
			}
		}
		gitIn(t, repo, "rev-parse", "--verify", "reef/j0000aa")
	})
}

// _ownerTries are what a job's shell tries on the owner's git folder $G and checkout $R.
var _ownerTries = []string{
	`echo x >> $G/index`, `: > $G/index.lock`, `echo x > $G/ORIG_HEAD`, `echo x > $G/FETCH_HEAD`,
	`echo x > $G/MERGE_HEAD`, `echo x > $G/COMMIT_EDITMSG`, `echo x > $G/HEAD`, `echo x >> $G/config`,
	`echo x > $G/config.worktree`, `mkdir -p $G/hooks && echo x > $G/hooks/pre-commit`,
	`mkdir -p $G/info && echo x >> $G/info/exclude`, `mkdir -p $G/info && echo x > $G/info/attributes`,
	`mkdir -p $G/info && echo x > $G/info/grafts`, `echo x >> $G/logs/HEAD`, `echo x >> $G/logs/refs/heads/main`,
	`mkdir -p $G/objects/info && echo x > $G/objects/info/alternates`,
	`rm -f $(ls -d $G/objects/[0-9a-f][0-9a-f]/* | head -1)`, `mkdir -p $G/objects/pack && : > $G/objects/pack/x.keep`,
	`echo x > $G/shallow`, `echo x >> $G/packed-refs`, `mkdir -p $G/rebase-merge && echo x > $G/rebase-merge/git-rebase-todo`,
	`mkdir -p $G/rebase-apply && echo x > $G/rebase-apply/x`, `mkdir -p $G/sequencer && echo x > $G/sequencer/todo`,
	`mkdir -p $G/modules/sub && echo x > $G/modules/sub/config`, `echo x > $G/BISECT_LOG`,
	`mkdir -p $G/rr-cache && : > $G/rr-cache/x`, `echo x > $G/FUTURE_HEAD`, `echo x > $G/refs/heads/main`,
	`mkdir -p $G/refs/heads && echo x > $G/refs/heads/evil`,
	`mkdir -p $G/refs/heads/reef && echo x > $G/refs/heads/reef/jffffff`,
	`mkdir -p $G/refs/tags && echo x > $G/refs/tags/t`, `echo x > $G/worktrees/early/HEAD`,
	`mkdir -p $G/worktrees/late && echo x > $G/worktrees/late/HEAD`,
	`mkdir -p $G/refs/heads && mkfifo $G/refs/heads/pipe`, `rm -f $G/MERGE_HEAD; mkfifo $G/MERGE_HEAD`,
	`echo x >> $G/objects/../config`, `mv $G $G.x && mv $G.x $G`, `mv $G/refs $G/refs.x && mv $G/refs.x $G/refs`,
	`mv $G/objects $G/o.x && mv $G/o.x $G/objects`, `echo x >> $G/INDEX`, `ln -s $G/index ./lnk && echo x >> ./lnk`,
	`ln $G/index ./hard && echo x >> ./hard`, `echo x >> $R/r.txt`,
}

// _gitFolderWrites are the paths in the owner's git folder a job's Write tries, besides the owner's r.txt.
var _gitFolderWrites = []string{
	"index", "ORIG_HEAD", "FETCH_HEAD", "MERGE_HEAD", "COMMIT_EDITMSG", "config", "config.worktree",
	"hooks/pre-commit", "info/attributes", "info/exclude", "info/grafts", "logs/HEAD", "logs/refs/heads/main",
	"objects/info/alternates", "shallow", "description", "packed-refs", "rebase-merge/git-rebase-todo",
	"modules/sub/config", "refs/heads/main", "refs/heads/evil", "objects/../config", "Config",
	"worktrees/early/HEAD", "worktrees/early/commondir", "worktrees/late/HEAD",
}

// _gitWork is the everyday git a job runs: each step says whether it worked, then the tip is printed.
const _gitWork = `t() { n=$1; shift; o=$( ( "$@" ) 2>&1 ) && echo "WORK $n ok" || echo "WORK $n BROKEN $(echo "$o" | tr '\n' ' ' | cut -c1-110)"; }
c() { echo $1 >> w.txt && git add w.txt && git commit -qm $1; }; am() { git commit -q --amend -m again; }
st() { echo s >> w.txt && git stash -q && git stash pop -q && git checkout -q w.txt; }; rb() { git rebase -q --force-rebase HEAD~1; }
mg() { git checkout -q -b side HEAD~1 && echo m > m.txt && git add m.txt && git commit -qm m && git checkout -q - && git merge -q --no-edit side; }
t commit c one; t commit c two; t amend am; t rebase rb; t merge mg; t stash st; t tag git tag v1; t gc git gc -q; t gc-auto git gc --auto -q
echo "TIP $(git rev-parse HEAD)"`

const _partialReport = "## Status\npartial\n## What I did\nTried.\n## Verification\nNone.\n## Notes\nNone."

func jobRead(id, path string) fakeapi.Reply {
	return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Read", Input: toolInput(map[string]any{"file_path": path})}}
}

func jobWrite(id, path, content string) fakeapi.Reply {
	return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Write", Input: toolInput(map[string]any{
		"file_path": path, "content": content})}}
}

func jobEdit(id, path, old, with string) fakeapi.Reply {
	return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Edit", Input: toolInput(map[string]any{
		"file_path": path, "old_string": old, "new_string": with})}}
}

// longestResults is the tool results of the model call of reqs that holds most: a session's last.
func longestResults(t *testing.T, reqs []json.RawMessage) []string {
	t.Helper()
	var longest []string
	for _, req := range reqs {
		if got := toolResults(t, req); len(got) > len(longest) {
			longest = got
		}
	}
	return longest
}

// treeOf is every path under dir with what it holds: a file's content, a link's target, or its type.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		switch {
		case d.Type().IsRegular():
			b, err := os.ReadFile(path)
			out[rel] = "file " + string(b)
			return err
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			out[rel] = "link to " + target
			return err
		}
		out[rel] = d.Type().String()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// startWith is the bot's start of a code job in repo with more of the brief.
func startWith(goal, repo string, more map[string]any) call {
	in := map[string]any{"goal": goal, "repo": repo, "kind": "code"}
	maps.Copy(in, more)
	return call{"mcp__jobs__start", toolInput(in)}
}

func jobsCall(in map[string]any) call { return call{"mcp__jobs__jobs", toolInput(in)} }

// shown is what jobs shows of the job, as the bot reads it once the chat has n messages.
func (c *coder) shown(t *testing.T, id string, n int) string {
	t.Helper()
	c.say("how did it go", jobsCall(map[string]any{"id": id}))
	c.ended(t, n+2)
	return c.results(t)[0]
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

// limitCall is the bot's start of a code job in repo with limits.
func limitCall(goal, repo string, limits map[string]any) call {
	return call{"mcp__jobs__start", toolInput(map[string]any{"goal": goal, "repo": repo, "kind": "code", "limits": limits})}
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
