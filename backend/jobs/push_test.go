package jobs

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/engine"
	"reefbot/store"
)

func TestPush(t *testing.T) {
	t.Run("jobs.53 the draft PR's URL is stored as soon as gh returns it, before the job ends", func(t *testing.T) {
		ctx := context.Background()
		const github = "https://github.com/acme/widgets.git"
		must := func(dir string, args ...string) string {
			t.Helper()
			out, err := git(ctx, dir, args...)
			if err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
			return strings.TrimSpace(out)
		}
		bare, repo := t.TempDir(), t.TempDir()
		must(bare, "init", "-q", "--bare", "-b", "main")
		must(repo, "init", "-q", "-b", "main")
		must(repo, "-c", "user.name=Pat", "-c", "user.email=pat@example.com", "commit", "-q", "--allow-empty", "-m", "init")
		must(repo, "push", "-q", bare, "main")
		must(repo, "config", "url."+bare+".insteadOf", github)
		must(repo, "branch", "reef/jt")
		sha := must(repo, "rev-parse", "main")

		forge := t.TempDir()
		script := "#!/bin/sh\n[ \"$1 $2\" = \"auth token\" ] && exit 1\necho https://github.com/acme/widgets/pull/7\n"
		if err := os.WriteFile(filepath.Join(forge, "gh"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", forge+string(os.PathListSeparator)+os.Getenv("PATH"))

		home := t.TempDir()
		st, err := store.Open(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		err = st.AddJob(ctx, store.NewJob{ID: "jt", Key: "k", Bot: 1, Kind: KindCode, Brief: "{}", Repo: repo,
			Branch: "reef/jt", Base: sha, Remote: github})
		if err != nil {
			t.Fatal(err)
		}
		j, _, err := st.Job(ctx, 1, "jt")
		if err != nil {
			t.Fatal(err)
		}

		r := New(st, engine.Config{}, home, nil, time.Minute,
			func(context.Context) string { return "" }, allowAll, slog.New(slog.DiscardHandler))
		outcome, pr := r.push(ctx, j, Brief{Goal: "g"}, store.JobEnd{}, sha)
		if pr != "https://github.com/acme/widgets/pull/7" {
			t.Fatalf("push opened %q: %s", pr, outcome)
		}
		if got, _, err := st.Job(ctx, 1, "jt"); err != nil || got.PR != pr {
			t.Errorf("the job's PR is %q (%v) before the job ends, want %q", got.PR, err, pr)
		}
	})
}

func TestGitHubAccount(t *testing.T) {
	// A gh that has a token for the account bhanupotteri only.
	dir := t.TempDir()
	script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = --user ] && user=$2; shift; done\n" +
		"[ \"$user\" = bhanupotteri ] && { echo token-of-bhanupotteri; exit 0; }\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	t.Run("jobs.34 the GitHub account is the remote's owner when that is a gh account, else the active one", func(t *testing.T) {
		for _, tt := range []struct {
			remote string
			want   []string
		}{
			{"git@github.com:bhanupotteri/repo-from-bot.git", []string{"GH_TOKEN=token-of-bhanupotteri"}},
			{"https://github.com/bhanupotteri/repo-from-bot", []string{"GH_TOKEN=token-of-bhanupotteri"}},
			{"https://github.com/acme/widgets.git", nil},
		} {
			slug := _github.FindStringSubmatch(tt.remote)
			if slug == nil {
				t.Fatalf("%s is not a GitHub remote", tt.remote)
			}
			got := ghAs(context.Background(), slug[1])
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s: environment %q, want %q", tt.remote, got, tt.want)
			}
		}
	})
}
