package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/engine"
	"reefbot/store"
)

func TestReportName(t *testing.T) {
	for question, want := range map[string]string{
		"Fares from BLR to DEL?": "fares-from-blr-to-del.md",
		"What are the cheapest flights from Bengaluru to Delhi in March, and which airline is best?": "what-are-the-cheapest-flights-from-bengaluru-to-delhi-in-mar.md",
		"???": "report.md",
	} {
		if got := reportName(question); got != want {
			t.Errorf("reportName(%q) = %q, want %q", question, got, want)
		}
	}
}

func keeper(t *testing.T) (*Runner, *artifacts.Artifacts) {
	t.Helper()
	home := t.TempDir()
	art := artifacts.New(home)
	st, err := store.Open(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, engine.Config{}, home, art, 0, func(context.Context) string { return "" }, allowAll,
		slog.New(slog.DiscardHandler)), art
}

// leave writes the files, name to content, in the job's folder.
func leave(t *testing.T, r *Runner, id string, files map[string]string) {
	t.Helper()
	from := r.files(id)
	if err := os.MkdirAll(from, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(from, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// versions is how many changes the artifact's History holds.
func versions(t *testing.T, art *artifacts.Artifacts, name string) int {
	t.Helper()
	d, err := art.Detail(1, name)
	if err != nil {
		t.Fatal(err)
	}
	return len(d.History)
}

func names(t *testing.T, art *artifacts.Artifacts) []string {
	t.Helper()
	list, err := art.List(1)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range list {
		out = append(out, a.Name)
	}
	slices.Sort(out)
	return out
}

func TestKeep_moveEachFileOnce(t *testing.T) {
	t.Parallel()
	t.Run("art.21 a link, a hard link, a pipe and a dotfile are not saved; each file is moved once", func(t *testing.T) {
		r, art := keeper(t)
		j := store.Job{ID: "j1", Bot: 1, Kind: KindCode}
		from := r.files(j.ID)
		outside := filepath.Join(t.TempDir(), "secret.txt")
		if err := os.MkdirAll(filepath.Join(from, ".claude", ".cc-writes"), 0o700); err != nil { // claude's own, empty
			t.Fatal(err)
		}
		for path, body := range map[string]string{
			outside:                          "secret\n",
			filepath.Join(from, "chart.csv"): "a,b\n",
			filepath.Join(from, ".hidden"):   "x\n",
		} {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(outside, filepath.Join(from, "link.csv")); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(outside, filepath.Join(from, "hard.csv")); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(filepath.Join(from, "pipe.csv"), 0o600); err != nil {
			t.Fatal(err)
		}

		end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
		if want := []string{"chart.csv"}; !slices.Equal(end.Artifacts, want) {
			t.Errorf("artifacts %v, want %v", end.Artifacts, want)
		}
		if want := "Done.\n\nArtifacts added or updated: chart.csv.\nNot saved: hard.csv.\n" +
			"Not saved as artifacts: .hidden, hard.csv, link.csv. They were moved to " + r.runFolder(j, 0) + ", where they stay for 3 days."; end.Report != want {
			t.Errorf("report %q, want %q", end.Report, want)
		}
		if _, err := os.Stat(filepath.Join(from, "chart.csv")); err == nil {
			t.Error("chart.csv is still in the folder once it is an artifact")
		}

		// The session ends again after a crash that came before the job's end was stored.
		end = r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
		if want := []string{"chart.csv"}; !slices.Equal(end.Artifacts, want) {
			t.Errorf("artifacts after the second end %v, want %v", end.Artifacts, want)
		}
		if got, want := names(t, art), []string{"chart.csv"}; !slices.Equal(got, want) {
			t.Errorf("the bot's artifacts %v, want %v", got, want)
		}
	})
}

func TestKeep_sizeLimit(t *testing.T) {
	t.Parallel()
	t.Run("art.21 a file of exactly 25 MB is saved; one byte more is skipped", func(t *testing.T) {
		r, art := keeper(t)
		j := store.Job{ID: "j3", Bot: 1, Kind: KindCode}
		from := r.files(j.ID)
		if err := os.MkdirAll(from, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, size := range map[string]int64{"fits.bin": artifacts.MaxFile, "over.bin": artifacts.MaxFile + 1} {
			if err := os.WriteFile(filepath.Join(from, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(filepath.Join(from, name), size); err != nil {
				t.Fatal(err)
			}
		}

		end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
		if want := "Done.\n\nArtifacts added or updated: fits.bin.\nSkipped over.bin: over 25 MB.\n" +
			"Not saved as artifacts: over.bin. They were moved to " + r.runFolder(j, 0) + ", where they stay for 3 days."; end.Report != want {
			t.Errorf("report %q, want %q", end.Report, want)
		}
		if got, want := names(t, art), []string{"fits.bin"}; !slices.Equal(got, want) {
			t.Errorf("the bot's artifacts %v, want %v", got, want)
		}
	})
}

func TestKeep_updateInPlace(t *testing.T) {
	t.Parallel()
	t.Run("art.21 a file named like an artifact updates it in place: one artifact, a new version in its History", func(t *testing.T) {
		r, art := keeper(t)
		for i, body := range []string{"v1\n", "v2\n"} {
			j := store.Job{ID: "j" + strconv.Itoa(i), Bot: 1, Kind: KindCode}
			leave(t, r, j.ID, map[string]string{"notes.md": body})
			end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
			if want := []string{"notes.md"}; !slices.Equal(end.Artifacts, want) {
				t.Errorf("artifacts %v, want %v", end.Artifacts, want)
			}
		}
		if got, want := names(t, art), []string{"notes.md"}; !slices.Equal(got, want) {
			t.Errorf("the bot's artifacts %v, want %v", got, want)
		}
		body, err := art.Content(1, "notes.md", "")
		if err != nil || string(body) != "v2\n" {
			t.Errorf("notes.md = %q, %v, want the new content", body, err)
		}
		if got := versions(t, art, "notes.md"); got != 2 {
			t.Errorf("notes.md has %d versions, want 2", got)
		}
	})
}

func TestKeep_crashBetweenAddAndKept(t *testing.T) {
	t.Parallel()
	t.Run("art.20 a file added before the crash that stopped the session is one artifact with one commit when the job ends again", func(t *testing.T) {
		for name, kept := range map[string]bool{"before .kept is written": false, "before the file is removed": true} {
			t.Run(name, func(t *testing.T) {
				r, art := keeper(t)
				j := store.Job{ID: "j1", Bot: 1, Kind: KindCode}
				leave(t, r, j.ID, map[string]string{"chart.csv": "a,b\n"})
				end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
				if want := []string{"chart.csv"}; !slices.Equal(end.Artifacts, want) {
					t.Fatalf("artifacts %v, want %v", end.Artifacts, want)
				}
				if !kept {
					if err := os.Remove(filepath.Join(r.files(j.ID), _kept)); err != nil {
						t.Fatal(err)
					}
				}
				leave(t, r, j.ID, map[string]string{"chart.csv": "a,b\n"})

				end = r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
				if want := []string{"chart.csv"}; !slices.Equal(end.Artifacts, want) {
					t.Errorf("artifacts after the second end %v, want %v", end.Artifacts, want)
				}
				if want := "Done.\n\nArtifacts added or updated: chart.csv."; end.Report != want {
					t.Errorf("report %q, want %q", end.Report, want)
				}
				if got, want := names(t, art), []string{"chart.csv"}; !slices.Equal(got, want) {
					t.Errorf("the bot's artifacts %v, want %v", got, want)
				}
				if got := versions(t, art, "chart.csv"); got != 1 {
					t.Errorf("chart.csv has %d commits, want 1", got)
				}
			})
		}
	})
}

func TestKeep_budget(t *testing.T) {
	t.Parallel()
	t.Run("art.24 a file that would take the bot's artifacts over the budget is skipped; an update counts only what it adds", func(t *testing.T) {
		r, art := keeper(t)
		if err := r.st.SetArtifactBudget(t.Context(), 20); err != nil {
			t.Fatal(err)
		}
		if _, err := art.Add(1, "j0", "keep.txt", strings.NewReader("12345678")); err != nil {
			t.Fatal(err)
		}
		j := store.Job{ID: "j1", Bot: 1, Kind: KindCode}
		leave(t, r, j.ID, map[string]string{
			"a.txt": "123456", "b.txt": "12345678", "c.txt": "1234", "keep.txt": "1234567890"})

		end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
		if want := []string{"a.txt", "c.txt", "keep.txt"}; !slices.Equal(end.Artifacts, want) {
			t.Errorf("artifacts %v, want %v", end.Artifacts, want)
		}
		if want := "Done.\n\nArtifacts added or updated: a.txt, c.txt, keep.txt.\nSkipped b.txt: artifacts full.\n" +
			"Not saved as artifacts: b.txt. They were moved to " + r.runFolder(j, 0) + ", where they stay for 3 days."; end.Report != want {
			t.Errorf("report %q, want %q", end.Report, want)
		}
		if got, want := names(t, art), []string{"a.txt", "c.txt", "keep.txt"}; !slices.Equal(got, want) {
			t.Errorf("the bot's artifacts %v, want %v", got, want)
		}
	})
}

func TestKeep_caseOnlyName(t *testing.T) {
	t.Parallel()
	r, art := keeper(t)
	if err := r.st.SetArtifactBudget(t.Context(), 15); err != nil {
		t.Fatal(err)
	}
	if _, err := art.Add(1, "j0", "Keep.txt", strings.NewReader("12345678")); err != nil {
		t.Fatal(err)
	}
	j := store.Job{ID: "j1", Bot: 1, Kind: KindCode}
	leave(t, r, j.ID, map[string]string{"keep.txt": "1234567890"}) // APFS names it the same file as Keep.txt

	end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
	if strings.Contains(end.Report, "artifacts full") || len(end.Artifacts) != 1 {
		t.Errorf("artifacts %v, report %q: a case-only rename of an 8 byte artifact to 10 bytes fits 15", end.Artifacts, end.Report)
	}
}

func TestWork_refusedJobLeavesNoFolder(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{KindExplore, KindResearch} {
		t.Run(kind, func(t *testing.T) {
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
			refuse := func(context.Context, int64, string) (string, error) { return "Coding is off.", nil }
			r := New(st, engine.Config{}, home, artifacts.New(home), time.Minute,
				func(context.Context) string { return "" }, refuse, slog.New(slog.DiscardHandler))
			r.ctx, r.abort, r.wake = ctx, func(error) {}, func(int64) {}
			if err := st.AddJob(ctx, store.NewJob{ID: "j000001", Key: "k", Bot: bot, Kind: kind,
				Brief: `{"goal":"Fares?"}`, Repo: t.TempDir(), RepoName: "r"}); err != nil {
				t.Fatal(err)
			}
			if started, err := st.StartQueued(ctx, 1, 1); err != nil || len(started) != 1 {
				t.Fatalf("started %v, %v", started, err)
			}
			j, _, err := st.Job(ctx, bot, "j000001")
			if err != nil {
				t.Fatal(err)
			}
			folder := r.files(j.ID)
			if kind == KindResearch {
				folder = r.scratch(j.ID)
			}
			if err := os.MkdirAll(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, "chart.csv"), []byte("a,b\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			r.work(ctx, j, nil, "go", "")

			if _, err := os.Stat(folder); err == nil {
				t.Errorf("%s is still there, with the .kept of a run that ended", folder)
			}
		})
	}
}

func TestKeep_failedCommit(t *testing.T) {
	t.Parallel()
	t.Run("art.22 a file whose commit fails stays in artifacts, the report and the end say it isn't in History, and the job's copy is removed", func(t *testing.T) {
		r, art := keeper(t)
		if err := art.Ensure(1); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(art.Dir(1), ".git", "index.lock"), nil, 0o600); err != nil { // git can't add while it exists
			t.Fatal(err)
		}
		j := store.Job{ID: "j1", Bot: 1, Kind: KindCode}
		leave(t, r, j.ID, map[string]string{"report.md": "x\n"})

		end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."})
		if want := "Done.\n\nNot in History: report.md is in artifacts, but its commit failed."; end.Report != want {
			t.Errorf("report %q, want %q", end.Report, want)
		}
		if len(end.Artifacts) != 0 {
			t.Errorf("artifacts %v, want none", end.Artifacts)
		}
		if want := []string{"report.md"}; !slices.Equal(end.Uncommitted, want) {
			t.Errorf("uncommitted %v, want %v", end.Uncommitted, want)
		}
		if body, err := os.ReadFile(filepath.Join(art.Dir(1), "report.md")); err != nil || string(body) != "x\n" {
			t.Errorf("the artifact = %q, %v, want the file", body, err)
		}
		if _, err := os.Stat(filepath.Join(r.files(j.ID), "report.md")); err == nil {
			t.Error("the job's copy is still in its folder")
		}
		if _, err := os.Stat(filepath.Join(r.files(j.ID), _kept)); err == nil {
			t.Error("the file is listed in .kept")
		}
	})
}

func TestKeep_researchReportOnce(t *testing.T) {
	t.Parallel()
	r, art := keeper(t)
	j := store.Job{ID: "j2", Bot: 1, Kind: KindResearch, Brief: `{"goal":"Fares to Delhi?"}`}

	for range 2 {
		end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "## Answer\n4,100."})
		if want := []string{"fares-to-delhi.md"}; !slices.Equal(end.Artifacts, want) {
			t.Errorf("artifacts %v, want %v", end.Artifacts, want)
		}
	}
	if got, want := names(t, art), []string{"fares-to-delhi.md"}; !slices.Equal(got, want) {
		t.Errorf("the bot's artifacts %v, want %v", got, want)
	}
}

func TestOverdue(t *testing.T) {
	r := &Runner{stuck: 10 * time.Second}
	now := time.Now()
	for _, tt := range []struct {
		name    string
		heard   bool
		first   time.Duration // how long ago the first message came
		last    time.Duration // how long ago the latest message came, or the wait began
		minutes float64
		want    error
	}{
		{"jobs.14 no message yet, within the start-up limit", false, 0, engine.StartLimit - time.Second, 0, nil},
		{"jobs.14 no message yet, past the start-up limit", false, 0, engine.StartLimit + time.Second, 0, errNoStart},
		{"jobs.14 a cold start longer than the stuck time is not stuck", false, 0, r.stuck + time.Minute, 0, nil},
		{"jobs.14 silent past the stuck time after a message", true, time.Hour, r.stuck + time.Second, 0, errStuck},
		{"jobs.14 silent within the stuck time after a message", true, time.Hour, r.stuck - time.Second, 0, nil},
		{"jobs.15 past the minutes limit since the first message", true, 2*time.Minute + time.Second, time.Second, 2, errLimited},
		{"jobs.15 within the minutes limit since the first message", true, 2*time.Minute - time.Second, time.Second, 2, nil},
		{"jobs.15 no first message, so the minutes limit hasn't begun", false, 0, time.Minute, 0.01, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var p pulse
			p.last.Store(now.Add(-tt.last).UnixNano())
			p.heard.Store(tt.heard)
			if tt.heard {
				p.first.Store(now.Add(-tt.first).UnixNano())
			}
			var b Brief
			if tt.minutes > 0 {
				b.Limits = &Limits{Minutes: tt.minutes}
			}
			if got := r.overdue(&p, b, now); !errors.Is(got, tt.want) {
				t.Errorf("overdue = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSpecBudget(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	t.Cleanup(func() { _ = os.RemoveAll(home + "-worktrees") })
	must := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(ctx, dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out)
	}
	repo := t.TempDir()
	must(repo, "init", "-q", "-b", "main")
	must(repo, "-c", "user.name=Pat", "-c", "user.email=pat@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	st, err := store.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	set, err := st.CodingSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r := New(st, engine.Config{}, home, nil, time.Minute,
		func(context.Context) string { return "" }, allowAll, slog.New(slog.DiscardHandler))

	for _, tt := range []struct {
		name  string
		kind  string
		brief Brief
		want  float64
	}{
		{"jobs.76 a code job with no limits in its brief gets the code limit in Settings", KindCode, Brief{}, 5},
		{"jobs.76 an explore job with no limits in its brief gets the explore limit in Settings", KindExplore, Brief{}, 2},
		{"jobs.76 a research job with no limits in its brief gets the research limit in Settings", KindResearch, Brief{}, 1},
		{"jobs.76 a brief with minutes only has no dollars of its own", KindCode, Brief{Limits: &Limits{Minutes: 3}}, 5},
		{"jobs.76 the brief's dollars win over Settings", KindCode, Brief{Limits: &Limits{USD: 0.5}}, 0.5},
		{"jobs.76 the brief's dollars win for a research job too", KindResearch, Brief{Limits: &Limits{USD: 3}}, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			j := store.Job{ID: "j000001", Kind: tt.kind, Repo: repo, Branch: "reef/j000001"}
			spec, err := r.spec(ctx, j, tt.brief, set.JobModel, defaultUSD(tt.kind, set), "go", "")
			if err != nil {
				t.Fatal(err)
			}
			if spec.MaxBudgetUSD != tt.want {
				t.Errorf("MaxBudgetUSD = %v, want %v", spec.MaxBudgetUSD, tt.want)
			}
		})
	}

	t.Run("jobs.76 each kind reads its own limit from Settings", func(t *testing.T) {
		got := api.CodingSettings{JobModel: "opus", VerifierModel: "haiku", CodeUSD: 7, ExploreUSD: 3, ResearchUSD: 1.5, VerifierUSD: 4}
		for kind, want := range map[string]float64{KindCode: 7, KindExplore: 3, KindResearch: 1.5} {
			if usd := defaultUSD(kind, got); usd != want {
				t.Errorf("%s limit = %v, want %v", kind, usd, want)
			}
		}
	})
}

// ownerRepo is a repo with one commit of r.txt and the owner's identity, and git in it.
func ownerRepo(t *testing.T) (repo, base string, must func(dir string, args ...string) string) {
	t.Helper()
	must = func(dir string, args ...string) string {
		t.Helper()
		out, err := git(t.Context(), dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out)
	}
	repo = t.TempDir()
	must(repo, "init", "-q", "-b", "main")
	must(repo, "config", "user.name", "Pat")
	must(repo, "config", "user.email", "pat@example.com")
	must(repo, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "r.txt"), []byte("r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	must(repo, "add", "r.txt")
	must(repo, "commit", "-qm", "init")
	return repo, must(repo, "rev-parse", "main"), must
}

// _engine is an engine with no claude: a job's session commits a.txt in its folder and reports success,
// and the verifier passes it.
const _engine = `#!/bin/sh
read -r run
case $run in
*"You verify another agent's work"*) reply='## Checks\nnone\n## Verdict\npass' ;;
*)
	dir=$(printf '%s' "$run" | sed -n 's/.*"cwd":"\([^"]*\)".*/\1/p')
	cd "${dir:?}" || exit 1
	echo hi >a.txt && git add a.txt && git commit -qm 'Add a.txt' || exit 1
	reply='## Status\nsuccess' ;;
esac
printf '{"id":1,"result":{"subtype":"success","result":"%s"}}\n' "$reply"
`

func TestWork_cutOffBeforeItsFirstMessage(t *testing.T) {
	// What a power cut leaves of the folder in dir, the branch left in the repo in both.
	cuts := map[string]func(must func(string, ...string) string, repo, dir, base string){
		"an older Reef's git worktree add, cut off in its checkout": func(must func(string, ...string) string, repo, dir, base string) {
			must(repo, "worktree", "add", "-q", "-b", "reef/j000001", dir, base)
			must(repo, "worktree", "lock", "--reason", "initializing", dir)
			must(dir, "rm", "-q", "r.txt")
		},
		"a clone cut off": func(must func(string, ...string) string, repo, dir, base string) {
			must(repo, "branch", "reef/j000001", base)
			must(repo, "init", "-q", "--bare", filepath.Join(dir, ".git"))
		},
	}
	t.Run("jobs.95 a code job cut off before its first message, its folder half made and a branch left, starts again from a whole clone and ends done", func(t *testing.T) {
		for name, cut := range cuts {
			t.Run(name, func(t *testing.T) {
				ctx := t.Context()
				repo, base, must := ownerRepo(t)
				home := t.TempDir()
				t.Cleanup(func() { _ = os.RemoveAll(home + "-worktrees") })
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
				engineFile := filepath.Join(t.TempDir(), "engine")
				if err := os.WriteFile(engineFile, []byte(_engine), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(home, "jobs"), 0o700); err != nil {
					t.Fatal(err)
				}
				r := New(st, engine.Config{Path: engineFile, Env: os.Environ(), Stderr: io.Discard}, home,
					artifacts.New(home), time.Minute, func(context.Context) string { return "" }, allowAll,
					slog.New(slog.DiscardHandler))
				r.ctx, r.abort, r.wake, r.update = ctx, func(error) {}, func(int64) {}, func(int64) {}
				if err := st.AddJob(ctx, store.NewJob{ID: "j000001", Key: "k", Bot: bot, Kind: KindCode,
					Brief: `{"goal":"Add a.txt"}`, Repo: repo, RepoName: "r", Branch: "reef/j000001", Base: base}); err != nil {
					t.Fatal(err)
				}
				if started, err := st.StartQueued(ctx, 1, 1); err != nil || len(started) != 1 {
					t.Fatalf("started %v, %v", started, err)
				}
				dir := r.worktree("j000001")
				cut(must, repo, dir, base)
				j, _, err := st.Job(ctx, bot, "j000001")
				if err != nil {
					t.Fatal(err)
				}

				r.work(ctx, j, &session{cancel: func(error) {}, started: time.Now()}, "Goal: Add a.txt", "")

				if j, _, err = st.Job(ctx, bot, "j000001"); err != nil || j.State != store.JobDone {
					t.Fatalf("the job is %s with the error %q (%v), want done", j.State, j.Error, err)
				}
				if got := must(repo, "log", "--format=%s", "reef/j000001"); got != "Add a.txt\ninit" {
					t.Errorf("the branch in the owner's repo holds %q, want the job's commit on init", got)
				}
				if got, err := os.ReadFile(filepath.Join(dir, "r.txt")); err != nil || string(got) != "r\n" {
					t.Errorf("r.txt in the job's folder = %q, %v, want the whole checkout", got, err)
				}
			})
		}
	})
}

// jobRepo is an owner repo and a clone of it for the job reef/j000001 with one commit, a.txt.
func jobRepo(t *testing.T) (repo, dir string, must func(dir string, args ...string) string) {
	t.Helper()
	repo, base, must := ownerRepo(t)
	dir = filepath.Join(t.TempDir(), "job")
	if err := clone(t.Context(), repo, dir, "reef/j000001", base); err != nil {
		t.Fatal(err)
	}
	commit(t, must, dir, "a.txt")
	return repo, dir, must
}

// commit commits a new file called name in dir.
func commit(t *testing.T, must func(string, ...string) string, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	must(dir, "add", name)
	must(dir, "commit", "-qm", "Add "+name)
}

func TestBring_fifoInTheJobsFolder(t *testing.T) {
	for name, fifo := range map[string]string{
		"the branch's ref":  "refs/heads/reef/j000001",
		"a loose object":    "objects/ab/" + strings.Repeat("a", 38),
		"a folder of loose": "objects/cd",
		"a pack":            "objects/pack/pack-" + strings.Repeat("a", 40) + ".pack",
		"the git folder":    "",
	} {
		t.Run(name, func(t *testing.T) {
			repo, dir, _ := jobRepo(t)
			path := filepath.Join(dir, ".git", fifo)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- bring(ctx, repo, dir, "reef/j000001") }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("bring took a folder with a FIFO in it as whole")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("bring is still waiting on the FIFO")
			}
		})
	}
}

func TestBring_plantedLinks(t *testing.T) {
	link := func(t *testing.T, to, at string) {
		t.Helper()
		if err := os.RemoveAll(at); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Each plants in gitDir what reaches into the secret repo's git folder, the job's ref naming its
	// commit; the link in place of the ref leads to a file that names the job's own.
	plants := map[string]func(t *testing.T, gitDir, secretGit, commit string){
		"alternates": func(t *testing.T, gitDir, secretGit, commit string) {
			write(t, filepath.Join(gitDir, "objects", "info", "alternates"), filepath.Join(secretGit, "objects")+"\n")
			write(t, filepath.Join(gitDir, "refs", "heads", "reef", "j000001"), commit+"\n")
		},
		"a link in place of objects": func(t *testing.T, gitDir, secretGit, commit string) {
			link(t, filepath.Join(secretGit, "objects"), filepath.Join(gitDir, "objects"))
			write(t, filepath.Join(gitDir, "refs", "heads", "reef", "j000001"), commit+"\n")
		},
		"a link in place of a pack": func(t *testing.T, gitDir, secretGit, commit string) {
			packs, err := filepath.Glob(filepath.Join(secretGit, "objects", "pack", "pack-*"))
			if err != nil || len(packs) == 0 {
				t.Fatalf("the secret repo's packs: %v, %v", packs, err)
			}
			for _, p := range packs {
				link(t, p, filepath.Join(gitDir, "objects", "pack", filepath.Base(p)))
			}
			write(t, filepath.Join(gitDir, "refs", "heads", "reef", "j000001"), commit+"\n")
		},
		"a link in place of the branch's ref": func(t *testing.T, gitDir, secretGit, _ string) {
			ref := filepath.Join(gitDir, "refs", "heads", "reef", "j000001")
			own, err := os.ReadFile(ref)
			if err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(secretGit, "outside")
			write(t, outside, string(own))
			link(t, outside, ref)
		},
	}
	t.Run("jobs.99 what a job plants in its clone's git folder reaches nothing outside its folder", func(t *testing.T) {
		for name, plant := range plants {
			t.Run(name, func(t *testing.T) {
				repo, dir, must := jobRepo(t)
				secret, _, _ := ownerRepo(t)
				commit(t, must, secret, "secret.txt")
				must(secret, "repack", "-adq")
				objects := []string{must(secret, "rev-parse", "HEAD"), must(secret, "rev-parse", "HEAD^{tree}"),
					must(secret, "rev-parse", "HEAD:secret.txt")}
				plant(t, filepath.Join(dir, ".git"), filepath.Join(secret, ".git"), objects[0])

				if err := bring(t.Context(), repo, dir, "reef/j000001"); err == nil {
					t.Error("bring took what the link or alternates reach")
				}
				for _, o := range objects {
					if _, err := git(t.Context(), repo, "cat-file", "-e", o); err == nil {
						t.Errorf("the owner's repo has the secret object %s", o)
					}
				}
			})
		}
	})
}

func TestBring_kindsOfRepo(t *testing.T) {
	// identity is what ownerRepo sets, for a repo made from another.
	identity := func(must func(string, ...string) string, repo string) string {
		must(repo, "config", "user.name", "Pat")
		must(repo, "config", "user.email", "pat@example.com")
		must(repo, "config", "commit.gpgsign", "false")
		return repo
	}
	owners := map[string]func(t *testing.T) (string, func(string, ...string) string){
		"an ordinary repo": func(t *testing.T) (string, func(string, ...string) string) {
			repo, _, must := ownerRepo(t)
			return repo, must
		},
		"a shallow repo": func(t *testing.T) (string, func(string, ...string) string) {
			from, _, must := ownerRepo(t)
			commit(t, must, from, "b.txt")
			repo := filepath.Join(t.TempDir(), "shallow")
			must(from, "clone", "-q", "--depth", "1", "file://"+from, repo)
			must(repo, "remote", "remove", "origin") // its ref would hold the job's base too
			return identity(must, repo), must
		},
		"a repo with alternates": func(t *testing.T) (string, func(string, ...string) string) {
			from, _, must := ownerRepo(t)
			repo := filepath.Join(t.TempDir(), "shared")
			must(from, "clone", "-q", "--shared", from, repo)
			return identity(must, repo), must
		},
		"a linked worktree": func(t *testing.T) (string, func(string, ...string) string) {
			from, _, must := ownerRepo(t)
			repo := filepath.Join(t.TempDir(), "linked")
			must(from, "worktree", "add", "-q", "--detach", repo)
			return repo, must
		},
		"a sha256 repo": func(t *testing.T) (string, func(string, ...string) string) {
			t.Setenv("GIT_DEFAULT_HASH", "sha256")
			repo, _, must := ownerRepo(t)
			if err := os.Unsetenv("GIT_DEFAULT_HASH"); err != nil {
				t.Fatal(err)
			}
			return repo, must
		},
		"an owner whose config asks for reftable and explicit bare repos": func(t *testing.T) (string, func(string, ...string) string) {
			config := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(config, []byte("[init]\n\tdefaultRefFormat = reftable\n"+
				"[safe]\n\tbareRepository = explicit\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", config)
			repo, _, must := ownerRepo(t)
			return repo, must
		},
	}
	t.Run("jobs.97 the branch comes into each kind of repo, packed, and again after an amend", func(t *testing.T) {
		for name, owner := range owners {
			t.Run(name, func(t *testing.T) {
				repo, must := owner(t)
				dir := filepath.Join(t.TempDir(), "job")
				if err := clone(t.Context(), repo, dir, "reef/j000001", must(repo, "rev-parse", "HEAD")); err != nil {
					t.Fatal(err)
				}
				// The job's base is then under no ref of the owner's: the fetch has to walk past it.
				must(repo, "commit", "-q", "--amend", "-m", "The owner's own")
				brought := func(when string) {
					t.Helper()
					if err := bring(t.Context(), repo, dir, "reef/j000001"); err != nil {
						t.Fatalf("bring %s: %v", when, err)
					}
					if got, want := must(repo, "rev-parse", "reef/j000001"), must(dir, "rev-parse", "HEAD"); got != want {
						t.Fatalf("the branch is at %s %s, want the job's %s", got, when, want)
					}
					must(repo, "rev-list", "--objects", "reef/j000001") // every object is there
				}
				commit(t, must, dir, "a.txt")
				must(dir, "gc", "-q")
				if _, err := os.Lstat(filepath.Join(dir, ".git", "refs", "heads", "reef", "j000001")); err == nil {
					t.Fatal("gc left the branch's ref loose, so packed-refs is not read")
				}
				brought("from packed-refs and packs")
				must(dir, "commit", "-q", "--amend", "-m", "Amended")
				brought("after an amend")
			})
		}
	})
}

func TestClone_missingFiles(t *testing.T) {
	t.Run("jobs.95 a clone that lacks files of the job's base is refused", func(t *testing.T) {
		repo, base, must := ownerRepo(t)
		blob := must(repo, "rev-parse", base+":r.txt")
		if err := os.Remove(filepath.Join(repo, ".git", "objects", blob[:2], blob[2:])); err != nil {
			t.Fatal(err)
		}
		if err := clone(t.Context(), repo, filepath.Join(t.TempDir(), "job"), "reef/j000001", base); err == nil {
			t.Error("a clone with no r.txt in its checkout was taken as whole")
		}
	})
}

// endedJob is a rig whose code job ended, its commit of a.txt in the owner's repo. night runs the
// next tidy and reports whether the job's folder is still there.
func endedJob(t *testing.T) (g *rig, dir string, night func() bool) {
	t.Helper()
	g = newRig(t, KindCode, "", `{"goal":"Add a.txt","kind":"code"}`)
	dir = g.r.worktree("j000001")
	if err := clone(t.Context(), g.repo, dir, "reef/j000001", g.must(g.repo, "rev-parse", "main")); err != nil {
		t.Fatal(err)
	}
	commit(t, g.must, dir, "a.txt")
	if err := bring(t.Context(), g.repo, dir, "reef/j000001"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.st.StartQueued(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if applied, err := g.st.EndJob(t.Context(), "j000001", store.JobEnd{State: store.JobFailed}, "ended"); err != nil || !applied {
		t.Fatal(applied, err)
	}
	night = func() bool {
		t.Helper()
		if err := g.r.Tidy(t.Context(), g.bot, time.Now().Add(_tidyAfter+time.Hour)); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(dir)
		return err == nil
	}
	return g, dir, night
}

func TestTidy_branchOpen(t *testing.T) {
	t.Run("jobs.122 the tidy keeps the folder of work that can't come in while the owner has the branch open, and brings it in once they don't", func(t *testing.T) {
		g, dir, night := endedJob(t)
		g.must(g.repo, "checkout", "-q", "reef/j000001")
		if err := bring(t.Context(), g.repo, dir, "reef/j000001"); err != nil {
			t.Errorf("bring with nothing new, the branch open: %v", err)
		}
		commit(t, g.must, dir, "b.txt")
		if !night() {
			t.Fatal("the folder is gone while the branch is open, and its work with it")
		}
		g.must(g.repo, "bisect", "start")
		g.must(g.repo, "checkout", "-q", "--detach")
		if !night() {
			t.Fatal("the folder is gone while a bisect holds the branch, and its work with it")
		}
		g.must(g.repo, "bisect", "reset", "main")
		if night() {
			t.Error("the folder is still there after its work came in")
		}
		if got := g.must(g.repo, "log", "--format=%s", "reef/j000001"); got != "Add b.txt\nAdd a.txt\ninit" {
			t.Errorf("the branch holds %q", got)
		}
	})
}

func TestTidy_branchChanged(t *testing.T) {
	t.Run("jobs.123 the tidy keeps the folder of commits the owner's repo never had while they changed the branch, and brings them in once it has another name", func(t *testing.T) {
		t.Run("new commits", func(t *testing.T) {
			g, dir, night := endedJob(t)
			g.must(g.repo, "checkout", "-q", "reef/j000001")
			commit(t, g.must, dir, "b.txt")
			commit(t, g.must, g.repo, "mine.txt")
			mine := g.must(g.repo, "rev-parse", "HEAD")
			if !night() {
				t.Fatal("the folder is gone while the changed branch is open, and its work with it")
			}
			g.must(g.repo, "checkout", "-q", "main")
			if !night() {
				t.Fatal("the folder is gone while the branch is changed, and its work with it")
			}
			g.must(g.repo, "reflog", "expire", "--expire=now", "--expire-unreachable=now", "refs/heads/reef/j000001")
			if !night() {
				t.Fatal("the folder is gone once the branch's reflog expired, and its work with it")
			}
			if got := g.must(g.repo, "rev-parse", "reef/j000001"); got != mine {
				t.Fatalf("the owner's branch is at %s once its reflog expired, want %s", got, mine)
			}
			g.must(g.repo, "branch", "-m", "reef/j000001", "mine")
			if night() {
				t.Error("the folder is still there after its work came in")
			}
			if got := g.must(g.repo, "log", "--format=%s", "reef/j000001"); got != "Add b.txt\nAdd a.txt\ninit" {
				t.Errorf("the branch holds %q", got)
			}
			if got := g.must(g.repo, "rev-parse", "mine"); got != mine {
				t.Errorf("the owner's branch is at %s, want %s", got, mine)
			}
		})

		t.Run("nothing new", func(t *testing.T) {
			g, dir, night := endedJob(t)
			g.must(g.repo, "checkout", "-q", "reef/j000001")
			commit(t, g.must, g.repo, "mine.txt")
			want := "reef/j000001 was changed in " + g.repo + " since Reef put the job's work there; the job has no " +
				"new commits for it. Give that branch another name, then ask again"
			if err := bring(t.Context(), g.repo, dir, "reef/j000001"); err == nil || err.Error() != want {
				t.Errorf("bring: %v, want %s", err, want)
			}
			if night() {
				t.Error("the folder is kept, though the owner's repo has all of the job's commits")
			}
		})
	})
}

func TestRemoveFolder_doneJobsBranchDeleted(t *testing.T) {
	for state, want := range map[string]string{store.JobDone: "", store.JobStopped: "reef/j000001"} {
		t.Run("jobs.39 a "+state+" job's branch missing from the repo as its folder is removed", func(t *testing.T) {
			repo, base, must := ownerRepo(t)
			home := t.TempDir()
			t.Cleanup(func() { _ = os.RemoveAll(home + "-worktrees") })
			r := New(nil, engine.Config{}, home, nil, time.Minute, func(context.Context) string { return "" },
				allowAll, slog.New(slog.DiscardHandler))
			if err := clone(t.Context(), repo, r.worktree("j000001"), "reef/j000001", base); err != nil {
				t.Fatal(err)
			}
			if err := r.removeFolder(t.Context(), store.Job{ID: "j000001", Repo: repo, Branch: "reef/j000001", State: state}, true); err != nil {
				t.Fatal(err)
			}
			if got := must(repo, "branch", "--list", "reef/*", "--format=%(refname:short)"); got != want {
				t.Errorf("the repo's reef branches are %q, want %q", got, want)
			}
		})
	}
}

// rig is a runner with one job j000001 of an owner repo, queued, whose engine is a script. The job's
// origin is a bare repo.
type rig struct {
	t                *testing.T
	r                *Runner
	st               *store.Store
	bot              int64
	home, repo, bare string
	must             func(dir string, args ...string) string
	blocked, barred  func() string // what blocked and allowed say; nil is ""
	updated          func()        // what update does; nil is nothing
}

func newRig(t *testing.T, kind, script, brief string) *rig {
	t.Helper()
	repo, base, must := ownerRepo(t)
	g := &rig{t: t, home: t.TempDir(), repo: repo, bare: t.TempDir(), must: must}
	t.Cleanup(func() { _ = os.RemoveAll(g.home + "-worktrees") })
	must(g.bare, "init", "-q", "--bare", "-b", "main")
	must(repo, "push", "-q", g.bare, "main")
	if err := os.Mkdir(filepath.Join(g.home, "jobs"), 0o700); err != nil {
		t.Fatal(err)
	}
	g.open(script)
	bots, err := g.st.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	g.bot = bots[0].ID
	if err := g.st.AddJob(t.Context(), store.NewJob{ID: "j000001", Key: "k", Bot: g.bot, Kind: kind, Brief: brief,
		Repo: repo, RepoName: "r", Branch: "reef/j000001", Base: base, Remote: g.bare}); err != nil {
		t.Fatal(err)
	}
	return g
}

// open starts a runner on the home, as a start of reefd does: a job left running is interrupted.
func (g *rig) open(script string) {
	g.t.Helper()
	engineFile := filepath.Join(g.t.TempDir(), "engine")
	if err := os.WriteFile(engineFile, []byte(script), 0o700); err != nil {
		g.t.Fatal(err)
	}
	st, err := store.Open(g.t.Context(), g.home)
	if err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { _ = st.Close() })
	say := func(f *func() string) string {
		if *f == nil {
			return ""
		}
		return (*f)()
	}
	r := New(st, engine.Config{Path: engineFile, Env: os.Environ(), Stderr: io.Discard}, g.home,
		artifacts.New(g.home), time.Minute, func(context.Context) string { return say(&g.blocked) },
		func(context.Context, int64, string) (string, error) { return say(&g.barred), nil },
		slog.New(slog.DiscardHandler))
	// The test's context ends before the pump that follows a session does.
	r.ctx, r.abort, r.wake = context.WithoutCancel(g.t.Context()), func(err error) { g.t.Error(err) }, func(int64) {}
	r.update = func(int64) {
		if g.updated != nil {
			g.updated()
		}
	}
	g.t.Cleanup(r.wg.Wait)
	g.st, g.r = st, r
}

func (g *rig) job() store.Job {
	g.t.Helper()
	j, ok, err := g.st.Job(context.Background(), g.bot, "j000001")
	if err != nil || !ok {
		g.t.Fatalf("Job = %v, %v", ok, err)
	}
	return j
}

// begin starts what is queued, and with restarted what a start of reefd resumes. The channel closes
// once the job's session is over.
func (g *rig) begin(restarted bool) <-chan struct{} {
	g.t.Helper()
	g.r.mu.Lock()
	defer g.r.mu.Unlock()
	if restarted {
		if err := g.r.recover(); err != nil {
			g.t.Fatal(err)
		}
	} else {
		g.r.start()
	}
	s := g.r.active["j000001"]
	if s == nil {
		g.t.Fatal("the job did not start")
	}
	return s.done
}

// run is begin, waited for.
func (g *rig) run(restarted bool) store.Job {
	g.t.Helper()
	<-g.begin(restarted)
	return g.job()
}

// past leaves the job as a reefd that stopped in phase left it: its commit on its branch, its report
// stored and, from pushing on, what the verifier found and the sha it passed.
func (g *rig) past(phase, script string) {
	g.t.Helper()
	if started, err := g.st.StartQueued(g.t.Context(), 1, 1); err != nil || len(started) != 1 {
		g.t.Fatalf("started %v, %v", started, err)
	}
	sha := g.must(g.repo, "commit-tree", "-p", "main", "-m", "Add a.txt", "main^{tree}")
	g.must(g.repo, "branch", "reef/j000001", sha)
	end, verified := store.JobEnd{State: store.JobDone, Report: _succeeded}, ""
	if phase == store.PhasePushing {
		end.Verdict, end.Checks, end.Verifier, verified = _pass, _checked, "## Verdict\npass", sha
	}
	if err := g.st.SetJobPhase(g.t.Context(), "j000001", phase, end, verified); err != nil {
		g.t.Fatal(err)
	}
	if err := g.st.Close(); err != nil {
		g.t.Fatal(err)
	}
	g.open(script)
}

// pushed is the job's branch in the bare repo, "" when it was never pushed.
func (g *rig) pushed() string {
	g.t.Helper()
	return g.must(g.bare, "branch", "--list", "reef/*", "--format=%(refname:short)")
}

const (
	_succeeded = "## Status\nsuccess"
	_checked   = `[{"command":"true","exit":0}]`
	_oldClaude = "Reef needs Claude Code 3.0.0 or newer. This Mac has 2.0.0: run `claude update`."
	_codingOff = "Coding is off for this bot"
	_notPushed = "not pushed: Coding is off for this bot; the work is on reef/j000001"
	_noPRLine  = "pushed, no PR (the remote isn't GitHub or Azure DevOps)"
)

// _hangs is _engine with a verifier that sends one message, says so on the FIFO at REEF_TEST_READY
// when there is one, and then waits for its interrupt.
var _hangs = strings.Replace(_engine, `reply='## Checks\nnone\n## Verdict\npass' ;;`,
	`printf '{"method":"sdk","params":{"message":{"type":"system"}}}\n'
	[ -z "$REEF_TEST_READY" ] || echo >"$REEF_TEST_READY"
	read -r _; exit 0 ;;`, 1)

func TestWork_cutWhileVerifying(t *testing.T) {
	cutOff := func(t *testing.T, j store.Job, state, why string) {
		t.Helper()
		if j.State != state || j.Report != _succeeded || j.Error != why {
			t.Errorf("the job is %s with the report %q and the error %q; want %s, %q and %q",
				j.State, j.Report, j.Error, state, _succeeded, why)
		}
		if j.Verdict != "" || j.Checks != "" || j.Verifier != "" {
			t.Errorf("verdict %q, checks %q, verifier %q of a check that was cut off, want none", j.Verdict, j.Checks, j.Verifier)
		}
	}
	t.Run("jobs.109 a job cut while its work is checked keeps its own report and says the check was cut off: stuck, limited and stopped", func(t *testing.T) {
		t.Run("stuck", func(t *testing.T) {
			g := newRig(t, KindCode, _hangs, `{"goal":"Add a.txt","check":["true"]}`)
			g.r.stuck = time.Second
			cutOff(t, g.run(false), store.JobStuck, "the check of its work was cut off (no message for 1s, so it was stopped)")
		})
		t.Run("limited", func(t *testing.T) {
			g := newRig(t, KindCode, _hangs, `{"goal":"Add a.txt","check":["true"],"limits":{"minutes":0.001}}`)
			cutOff(t, g.run(false), store.JobLimited, "the check of its work was cut off (its 0.001 minute limit passed)")
		})
		stopped := func(t *testing.T, why string) {
			ready := filepath.Join(t.TempDir(), "ready")
			if err := syscall.Mkfifo(ready, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("REEF_TEST_READY", ready)
			g := newRig(t, KindCode, _hangs, `{"goal":"Add a.txt","check":["true"]}`)
			done := g.begin(false)
			if _, err := os.ReadFile(ready); err != nil { // returns once the verifier has written
				t.Fatal(err)
			}
			if _, _, err := g.r.Stop(t.Context(), g.bot, "j000001", why); err != nil {
				t.Fatal(err)
			}
			<-done
			cutOff(t, g.job(), store.JobStopped, why+" while its work was being checked")
		}
		t.Run("stopped by the owner", func(t *testing.T) { stopped(t, "the owner stopped it") })
		t.Run("stopped by the bot", func(t *testing.T) { stopped(t, "the bot stopped it") })
	})
}

func TestWork_pastItsSession(t *testing.T) {
	kept := func(t *testing.T, j store.Job, state, why, verdict, checks string) {
		t.Helper()
		if j.State != state || j.Error != why || j.Report != _succeeded || j.Verdict != verdict || j.Checks != checks {
			t.Errorf("the job is %s with the error %q, the report %q, the verdict %q and the checks %q; "+
				"want %s, %q, %q, %q and %q", j.State, j.Error, j.Report, j.Verdict, j.Checks, state, why, _succeeded, verdict, checks)
		}
	}
	t.Run("jobs.110 past its session at a restart an old claude doesn't stop a push, and whatever ends the job its report and verdict stay", func(t *testing.T) {
		t.Run("an old claude, in the push", func(t *testing.T) {
			g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
			g.past(store.PhasePushing, _engine)
			g.blocked = func() string { return _oldClaude }
			j := g.run(true)
			kept(t, j, store.JobDone, "", _pass, _checked)
			if j.Push != _noPRLine || g.pushed() != "reef/j000001" {
				t.Errorf("push %q, the remote's reef branches %q; want it pushed", j.Push, g.pushed())
			}
		})
		t.Run("an old claude, in the check", func(t *testing.T) {
			g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
			g.past(store.PhaseVerifying, _engine)
			g.blocked = func() string { return _oldClaude }
			kept(t, g.run(true), store.JobFailed, _oldClaude+" The work is on reef/j000001, not checked.", "", "")
		})
		t.Run("an error before the push", func(t *testing.T) {
			g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
			g.past(store.PhasePushing, _engine)
			// A file where the job's files folder goes, so it can't be made.
			if err := os.MkdirAll(filepath.Dir(g.r.files("j000001")), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(g.r.files("j000001"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			why := "mkdir " + g.r.files("j000001") + ": not a directory. Its push was cut off; the work is on reef/j000001."
			kept(t, g.run(true), store.JobFailed, why, _pass, _checked)
		})
		t.Run("Stop, in the push", func(t *testing.T) {
			g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
			g.past(store.PhasePushing, _engine)
			if err := g.st.RunJob(t.Context(), "j000001"); err != nil {
				t.Fatal(err)
			}
			if _, _, err := g.r.Stop(t.Context(), g.bot, "j000001", "the owner stopped it"); err != nil {
				t.Fatal(err)
			}
			kept(t, g.job(), store.JobStopped, "the owner stopped it while its work was being pushed", _pass, _checked)
		})
	})
}

func TestWork_codingTurnedOff(t *testing.T) {
	notPushed := func(t *testing.T, g *rig, j store.Job, push string) {
		t.Helper()
		if j.State != store.JobDone || j.Report != _succeeded || j.Verdict != _pass || j.Error != "" {
			t.Errorf("the job is %s with the report %q, the verdict %q and the error %q; want done with both and no error",
				j.State, j.Report, j.Verdict, j.Error)
		}
		if j.Push != push || j.PR != "" || g.pushed() != "" {
			t.Errorf("push %q, PR %q, the remote's reef branches %q; want %q and nothing pushed", j.Push, j.PR, g.pushed(), push)
		}
	}
	t.Run("jobs.111 Coding turned off while a job's session or verifier works, or at a restart past them: it ends with its report, with no push and no PR, and says why and which branch", func(t *testing.T) {
		t.Run("while it works", func(t *testing.T) {
			g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
			asked := 0
			g.barred = func() string { // on as the job starts, off by the time its work is checked
				if asked++; asked == 1 {
					return ""
				}
				return _codingOff
			}
			notPushed(t, g, g.run(false), _notPushed)
		})
		for phase, push := range map[string]string{
			store.PhaseVerifying: _notPushed,
			// The branch may be on the remote already, so it doesn't say the work was not pushed.
			store.PhasePushing: "the push was cut off and not tried again: Coding is off for this bot; the work is on reef/j000001",
		} {
			t.Run("at a restart while "+phase, func(t *testing.T) {
				g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
				g.past(phase, _engine)
				g.barred = func() string { return _codingOff }
				notPushed(t, g, g.run(true), push)
			})
		}
	})
}

func TestWork_stepOfEachPhase(t *testing.T) {
	t.Run("jobs.115 an open page gets each phase as its step", func(t *testing.T) {
		g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
		var mu sync.Mutex
		var steps []string
		g.updated = func() {
			j, _, err := g.st.Job(context.Background(), g.bot, "j000001")
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			steps = append(steps, Row(j).Step)
		}
		g.run(false)
		mu.Lock()
		defer mu.Unlock()
		for _, want := range []string{"verifying", "pushing"} {
			if !slices.Contains(steps, want) {
				t.Errorf("the steps the page was sent are %q, want one %q", steps, want)
			}
		}
	})
}

func TestFinish_stoppedAsItsFilesWereKept(t *testing.T) {
	t.Run("jobs.114 a file kept as the owner pressed Stop has its notice", func(t *testing.T) {
		g := newRig(t, KindCode, _engine, `{"goal":"Add a.txt"}`)
		if err := g.st.AddMessage(t.Context(), g.bot, "m1", "do it"); err != nil {
			t.Fatal(err)
		}
		if started, err := g.st.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		j := g.job()
		leave(t, g.r, j.ID, map[string]string{"report.md": "x\n"})
		if _, _, err := g.r.Stop(t.Context(), g.bot, j.ID, "the owner stopped it"); err != nil {
			t.Fatal(err)
		}
		updates, wakes := 0, 0
		g.updated = func() { updates++ }
		g.r.wake = func(int64) { wakes++ }

		g.r.finish(t.Context(), j, store.JobEnd{State: store.JobDone, Report: _succeeded})

		chat, err := g.st.Chat(t.Context(), g.bot, 40)
		if err != nil {
			t.Fatal(err)
		}
		var notices []string
		for _, n := range chat.Notices {
			notices = append(notices, n.After+" "+n.Tool+" "+n.File)
		}
		if want := []string{"m1 job artifacts/report.md"}; !slices.Equal(notices, want) {
			t.Errorf("the chat's notices %q, want %q", notices, want)
		}
		if updates != 1 || wakes != 0 || g.job().State != store.JobStopped {
			t.Errorf("%d redraws, %d wakes, the job %s; want the chat redrawn once, no wake and it stopped",
				updates, wakes, g.job().State)
		}
	})
}

func TestReportRule_pages(t *testing.T) {
	t.Parallel()
	t.Run("art.47 a code or explore job is told the page format and the chart library", func(t *testing.T) {
		r := &Runner{home: t.TempDir()}
		for kind, told := range map[string]bool{KindCode: true, KindExplore: true, KindResearch: false} {
			rule := r.reportRule(store.Job{ID: "j1", Kind: kind})
			for _, part := range []string{"write <name>.view.json yourself", `each block {"type", "title"?}`,
				`<script src="/artifact-libs/chart.umd.js">`} {
				if strings.Contains(rule, part) != told {
					t.Errorf("a %s job's rule has %q: %v, want %v:\n%s", kind, part, !told, told, rule)
				}
			}
		}
	})
}
