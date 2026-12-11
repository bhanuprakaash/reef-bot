package jobs

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"reefbot/engine"
	"reefbot/store"
)

func TestRun_removesStrayWorktrees(t *testing.T) {
	t.Run("jobs.64 each start removes the worktrees of jobs that are gone, such as a deleted bot's, and keeps their branches", func(t *testing.T) {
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
		// A temp dir may be a link, and git writes the real path into a worktree's .git file.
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
		other, err := st.CreateBot(ctx, store.NewBot{Name: "Quill", Model: "sonnet", Effort: "medium"}, "Hi.")
		if err != nil {
			t.Fatal(err)
		}

		r := New(st, engine.Config{}, home, nil, time.Minute,
			func(context.Context) string { return "" }, slog.New(slog.DiscardHandler))
		for bot, id := range map[int64]string{bots[0].ID: "j000001", other.ID: "j000002"} {
			err := st.AddJob(ctx, store.NewJob{ID: id, Key: id, Bot: bot, Kind: KindCode, Brief: "{}", Repo: repo,
				RepoName: "r", Branch: "reef/" + id, Base: sha})
			if err != nil {
				t.Fatal(err)
			}
			must(repo, "worktree", "add", "-q", "-b", "reef/"+id, r.worktree(id), sha)
		}
		if _, err := st.StopJob(ctx, bots[0].ID, "j000001", "stopped"); err != nil { // so Run starts nothing
			t.Fatal(err)
		}
		if err := st.DeleteBot(ctx, other.ID); err != nil {
			t.Fatal(err)
		}
		artifacts := r.files("j000002")
		if err := os.MkdirAll(artifacts, 0o700); err != nil {
			t.Fatal(err)
		}

		run, stop := context.WithCancel(ctx)
		done := make(chan error)
		go func() { done <- r.Run(run, func(int64) {}, func(int64) {}) }()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(r.worktree("j000002")); err != nil {
				break
			}
		}
		stop()
		if err := <-done; err != nil {
			t.Fatal(err)
		}

		if _, err := os.Stat(r.worktree("j000002")); err == nil {
			t.Error("the worktree of the deleted bot's job is still there after the start")
		}
		if list := must(repo, "worktree", "list"); strings.Contains(list, "j000002") {
			t.Errorf("the repo still lists the removed worktree:\n%s", list)
		}
		if branches := must(repo, "branch", "--list", "reef/j000002"); branches == "" {
			t.Error("the removed worktree's branch is gone")
		}
		for _, kept := range []string{r.worktree("j000001"), artifacts} {
			if _, err := os.Stat(kept); err != nil {
				t.Errorf("%s was removed: %v", kept, err)
			}
		}
	})
}
