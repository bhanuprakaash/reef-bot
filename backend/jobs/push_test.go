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

func TestLandings(t *testing.T) {
	const (
		github = "git@github.com:acme/widgets.git"
		pr     = "A draft PR opens once the work is checked."
		pushed = "Its branch is pushed once the work is checked."
		stays  = "The work stays on its own branch: the repo has no remote to push it to."
	)
	code := func(remote string) store.Job { return store.Job{Kind: KindCode, Remote: remote} }
	for _, tt := range []struct {
		name  string
		jobs  []store.Job
		reply string
		want  string
	}{
		{"GitHub", []store.Job{code(github)}, "I've started the fix.", pr},
		{"Azure DevOps", []store.Job{code("https://dev.azure.com/acme/web/_git/site")}, "I've started the fix.", pr},
		{"another remote", []store.Job{code("https://git.example.com/a.git")}, "I've started the fix.", pushed},
		{"no remote", []store.Job{code("")}, "I've started the fix.", stays},
		{"a reply that says a PR follows", []store.Job{code(github)}, "Started. A draft pull request opens when it passes.", ""},
		{"a reply that says the branch is pushed", []store.Job{code(github)}, "Started. Reef pushes its branch after the checks.", ""},
		{"a reply that only names the branch", []store.Job{code(github)}, "I've started the fix on its own branch.", pr},
		{"a reply about a PR template", []store.Job{code(github)}, "I've started on the PR template and the push notifications.", pr},
		{"a PR that no remote can have", []store.Job{code("")}, "Started. A draft PR follows.",
			"No draft PR will open, though: the repo has no remote, so the work stays on its own branch."},
		{"two jobs in one kind of place", []store.Job{code(github), code(github)}, "Started both.", pr},
		{"two jobs in two repos", []store.Job{code(github), code("")}, "Started both.", ""},
		{"an explore job", []store.Job{{Kind: KindExplore}}, "I'm reading the code.", ""},
		{"no job", nil, "Hello.", ""},
	} {
		t.Run("jobs.92 "+tt.name, func(t *testing.T) {
			var l Landings
			for _, j := range tt.jobs {
				l.add(j)
			}
			if got := l.Line(tt.reply); got != tt.want {
				t.Errorf("Line(%q) = %q, want %q", tt.reply, got, tt.want)
			}
		})
	}
}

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
		script := "#!/bin/sh\n[ \"$1 $2\" = \"auth token\" ] && exit 1\n[ \"$1\" = api ] && exit 0\necho https://github.com/acme/widgets/pull/7\n"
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
