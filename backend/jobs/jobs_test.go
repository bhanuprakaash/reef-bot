package jobs

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/store"

	_ "modernc.org/sqlite"
)

func allowAll(context.Context, int64, string) (string, error) { return "", nil }

func TestRemoveStrays(t *testing.T) {
	t.Run("jobs.83 removes the worktrees of jobs that are gone, such as a deleted bot's, and keeps their branches", func(t *testing.T) {
		ctx := t.Context()
		must := func(dir string, args ...string) string {
			t.Helper()
			out, err := git(ctx, dir, args...)
			if err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
			return strings.TrimSpace(out)
		}
		repo, home := t.TempDir(), t.TempDir()
		must(repo, "init", "-q", "-b", "main")
		must(repo, "-c", "user.name=Pat", "-c", "user.email=pat@example.com", "commit", "-q", "--allow-empty", "-m", "init")
		sha := must(repo, "rev-parse", "main")
		st, err := store.Open(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		bots, err := st.Bots(ctx)
		if err != nil || len(bots) != 1 {
			t.Fatalf("Bots = %v, %v", bots, err)
		}
		other, err := st.CreateBot(ctx, store.NewBot{Name: "Quill", Model: "sonnet", Effort: "medium"}, "Hi.")
		if err != nil {
			t.Fatal(err)
		}

		r := New(st, engine.Config{}, home, nil, time.Minute,
			func(context.Context) string { return "" }, allowAll, slog.New(slog.DiscardHandler))
		for bot, id := range map[int64]string{bots[0].ID: "j000001", other.ID: "j000002"} {
			err := st.AddJob(ctx, store.NewJob{ID: id, Key: id, Bot: bot, Kind: KindCode, Brief: "{}", Repo: repo,
				RepoName: "r", Branch: "reef/" + id, Base: sha})
			if err != nil {
				t.Fatal(err)
			}
			if err := clone(ctx, repo, r.worktree(id), "reef/"+id, sha); err != nil {
				t.Fatal(err)
			}
			must(repo, "branch", "reef/"+id, sha) // as bring leaves it
		}
		if err := st.DeleteBot(ctx, other.ID); err != nil {
			t.Fatal(err)
		}
		gone, kept := r.files("j000002"), r.files("j000001")
		for _, dir := range []string{gone, kept} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}

		if err := r.RemoveStrays(ctx); err != nil {
			t.Fatal(err)
		}

		if _, err := os.Stat(r.worktree("j000002")); err == nil {
			t.Error("the folder of the deleted bot's job is still there after the start")
		}
		if branches := must(repo, "branch", "--list", "reef/j000002"); branches == "" {
			t.Error("the removed job's branch is gone")
		}
		if _, err := os.Stat(gone); err == nil {
			t.Error("the artifacts folder of the deleted bot's job is still there after the start")
		}
		for _, kept := range []string{r.worktree("j000001"), kept} {
			if _, err := os.Stat(kept); err != nil {
				t.Errorf("%s was removed: %v", kept, err)
			}
		}
	})
}

func TestRemoveStrays_unreadableGitFile(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	st, err := store.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := New(st, engine.Config{}, home, nil, time.Minute,
		func(context.Context) string { return "" }, allowAll, slog.New(slog.DiscardHandler))
	dir := r.worktree("j0000ff")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".git"), 0o600); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- r.RemoveStrays(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep is stuck on a worktree whose .git is a FIFO")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the worktree whose .git is a FIFO is still there")
	}
}

func TestTidy_holdsTheJobsItRemoves(t *testing.T) {
	ctx := t.Context()
	must := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(ctx, dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out)
	}
	repo, home := t.TempDir(), t.TempDir()
	must(repo, "init", "-q", "-b", "main")
	must(repo, "-c", "user.name=Pat", "-c", "user.email=pat@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	sha := must(repo, "rev-parse", "main")
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bots, err := st.Bots(ctx)
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	bot := bots[0].ID
	r := New(st, engine.Config{}, home, nil, time.Minute,
		func(context.Context) string { return "" }, allowAll, slog.New(slog.DiscardHandler))
	r.ctx, r.abort, r.wake = ctx, func(error) {}, func(int64) {}
	err = st.AddJob(ctx, store.NewJob{ID: "j000001", Key: "k", Bot: bot, Kind: KindCode, Brief: "{}", Repo: repo,
		RepoName: "r", Branch: "reef/j000001", Base: sha})
	if err != nil {
		t.Fatal(err)
	}
	if started, err := st.StartQueued(ctx, 1, 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	if err := st.SetJobSession(ctx, "j000001", "s1"); err != nil {
		t.Fatal(err)
	}
	if applied, err := st.EndJob(ctx, "j000001", store.JobEnd{State: store.JobFailed, Report: "ok"}, "ended"); err != nil || !applied {
		t.Fatalf("EndJob = %v, %v", applied, err)
	}
	if err := clone(ctx, repo, r.worktree("j000001"), "reef/j000001", sha); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(r.worktree("j000001"), "w.txt"), []byte("w\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "w.txt"}, {"commit", "-qm", "work"}} {
		must(r.worktree("j000001"), append([]string{"-c", "user.name=Pat", "-c", "user.email=pat@example.com",
			"-c", "commit.gpgsign=false"}, args...)...)
	}

	// A git that holds the fetch that brings the job's branch until the file go is there.
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	stub := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in\n*\" fetch \"*)\n\t: > " + stub + "/removing\n" +
		"\tn=0\n\twhile [ ! -e " + stub + "/go ] && [ $n -lt 300 ]; do sleep 0.1; n=$((n+1)); done ;;\nesac\n" +
		"exec " + realGit + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(stub, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", stub+string(os.PathListSeparator)+os.Getenv("PATH"))

	tidied := make(chan error, 1)
	go func() { tidied <- r.Tidy(ctx, bot, time.Now().Add(4*24*time.Hour)) }()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(stub, "removing")); err == nil {
			break
		} else if time.Now().After(end) {
			t.Fatal("the tidy never began to remove the worktree")
		}
	}

	access := Access{Coding: api.CodingCode}
	res := r.FollowUp(ctx, bot, access, []int64{7}, "j000001", "use main")
	if got := res.Content[0].Text; !res.IsError || !strings.Contains(got, "still ending") {
		t.Errorf("a follow_up while the worktree is removed = %q (error %v), want it still ending", got, res.IsError)
	}
	stopped := make(chan struct{})
	go func() {
		_, _ = r.StopBot(ctx, bot)
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Error("StopBot returned while the worktree was being removed")
	case <-time.After(300 * time.Millisecond):
	}

	if err := os.WriteFile(filepath.Join(stub, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-tidied:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the tidy did not end")
	}
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("StopBot did not return once the worktree was removed")
	}
	if _, err := os.Stat(r.worktree("j000001")); err == nil {
		t.Error("the worktree is still there after the tidy")
	}
	if got := must(repo, "log", "-1", "--format=%s", "reef/j000001"); got != "work" {
		t.Errorf("the removed folder's branch ends %q in the repo, want its last commit", got)
	}
	r.mu.Lock()
	left := len(r.active)
	r.mu.Unlock()
	if left != 0 {
		t.Errorf("%d jobs still held after the tidy, want none", left)
	}
}

func TestFollowUp_sameMessagesRunOnce(t *testing.T) {
	for _, c := range []struct {
		name                string
		runNo               int
		first, again, third string
		wantRun             int
	}{
		{"jobs.66 follow_up called twice with the same owner messages after the job ended runs one session", 1,
			"Job j000001 is running again (run 2) with your message.",
			"Job j000001 already ran with this message (run 2).",
			"Job j000001 is running again (run 3) with your message.", 2},
		// Follow-ups from before the table kept them leave run_no ahead of the follow-ups it lists.
		{"jobs.66 the run number counts runs from before follow-ups were kept", 4,
			"Job j000001 is running again (run 5) with your message.",
			"Job j000001 already ran with this message (run 5).",
			"Job j000001 is running again (run 6) with your message.", 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := t.Context()
			home := t.TempDir()
			st, err := store.Open(ctx, home)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			bots, err := st.Bots(ctx)
			if err != nil || len(bots) != 1 {
				t.Fatalf("Bots = %v, %v", bots, err)
			}
			bot := bots[0].ID
			err = st.AddJob(ctx, store.NewJob{ID: "j000001", Key: "k", Bot: bot, Kind: KindExplore, Brief: "{}",
				Repo: t.TempDir(), RepoName: "r"})
			if err != nil {
				t.Fatal(err)
			}
			if started, err := st.StartQueued(ctx, 1, 1); err != nil || len(started) != 1 {
				t.Fatalf("started %v, %v", started, err)
			}
			if err := st.SetJobSession(ctx, "j000001", "s1"); err != nil {
				t.Fatal(err)
			}
			if applied, err := st.EndJob(ctx, "j000001", store.JobEnd{State: store.JobDone, Report: "ok"}, "ended"); err != nil || !applied {
				t.Fatalf("EndJob = %v, %v", applied, err)
			}
			setRunNo(t, home, c.runNo)

			// With claude missing a resumed job ends failed at once, which is all this test needs of a session.
			r := New(st, engine.Config{}, home, nil, time.Minute,
				func(context.Context) string { return "claude is missing" }, allowAll, slog.New(slog.DiscardHandler))
			woke := make(chan int64, 4)
			r.ctx, r.abort, r.wake = ctx, func(error) {}, func(bot int64) { woke <- bot }
			t.Cleanup(r.wg.Wait)
			access := Access{Coding: api.CodingExplore}
			say := func(owner ...int64) (string, bool) {
				t.Helper()
				res := r.FollowUp(ctx, bot, access, owner, "j000001", "use main")
				return res.Content[0].Text, res.IsError
			}

			if got, isErr := say(7, 8); isErr || got != c.first {
				t.Fatalf("the first follow_up = %q (error %v)", got, isErr)
			}
			<-woke
			// The wake comes from inside the session, before it leaves r.active.
			r.mu.Lock()
			ending := r.active["j000001"]
			r.mu.Unlock()
			if ending != nil {
				<-ending.done
			}
			if got, isErr := say(8, 7); isErr || got != c.again {
				t.Errorf("the same messages again = %q (error %v)", got, isErr)
			}
			if j, _, err := st.Job(ctx, bot, "j000001"); err != nil || j.RunNo != c.wantRun || j.State != store.JobFailed {
				t.Errorf("job after the second call = run %d, %s, %v; want run %d, failed", j.RunNo, j.State, err, c.wantRun)
			}
			if got, isErr := say(9); isErr || got != c.third {
				t.Errorf("a follow_up with another message = %q (error %v)", got, isErr)
			}
		})
	}
}

// setRunNo sets the run number of the job in the store at home, as a row from before follow-ups were
// kept has it.
func setRunNo(t *testing.T, home string, runNo int) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(home, "reef.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(t.Context(), "UPDATE jobs SET run_no = ?", runNo); err != nil {
		t.Fatal(err)
	}
}

func TestFollowUp_filesOfTheLastRun(t *testing.T) {
	t.Run("jobs.112 a follow-up that writes no file names none, though reefd died before the last run's folder was removed", func(t *testing.T) {
		const reports = "#!/bin/sh\nread -r run\n" +
			`printf '{"id":1,"result":{"subtype":"success","result":"## Status\\nsuccess"}}\n'` + "\n"
		g := newRig(t, KindExplore, reports, `{"goal":"Where is it?"}`)
		if started, err := g.st.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		if err := g.st.SetJobSession(t.Context(), "j000001", "s1"); err != nil {
			t.Fatal(err)
		}
		if applied, err := g.st.EndJob(t.Context(), "j000001", store.JobEnd{State: store.JobDone, Report: "ok"}, "ended"); err != nil || !applied {
			t.Fatalf("EndJob = %v, %v", applied, err)
		}
		// The end is stored and the folder, which lists what that run made artifacts, is still there.
		leave(t, g.r, "j000001", map[string]string{_kept: "report.md\n"})

		ended := make(chan struct{})
		g.r.wake = func(int64) { close(ended) }
		res := g.r.FollowUp(t.Context(), g.bot, Access{Coding: api.CodingExplore}, []int64{7}, "j000001", "and where else?")
		if res.IsError {
			t.Fatalf("follow_up: %q", res.Content[0].Text)
		}
		<-ended
		if j := g.job(); j.Report != _succeeded {
			t.Errorf("the follow-up's report %q, want %q", j.Report, _succeeded)
		}
	})
}

func TestRemoveStrays_logs(t *testing.T) {
	t.Run("jobs.113 a start removes the logs no job row names", func(t *testing.T) {
		g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
		logs := filepath.Join(g.home, "jobs")
		for _, name := range []string{"j000001.log", "j000002.log", "notes.log", "j000003.txt"} {
			if err := os.WriteFile(filepath.Join(logs, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}

		if err := g.r.RemoveStrays(t.Context()); err != nil {
			t.Fatal(err)
		}

		if got, want := entryNames(logs), []string{"j000001.log", "j000003.txt", "notes.log"}; !slices.Equal(got, want) {
			t.Errorf("the jobs folder holds %q, want %q", got, want)
		}
	})
}
