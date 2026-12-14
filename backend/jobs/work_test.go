package jobs

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
		if want := "Done.\n\nArtifacts added or updated: chart.csv.\nNot saved: hard.csv."; end.Report != want {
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
		if want := "Done.\n\nArtifacts added or updated: fits.bin.\nSkipped over.bin: over 25 MB."; end.Report != want {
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
		if want := "Done.\n\nArtifacts added or updated: a.txt, c.txt, keep.txt.\nSkipped b.txt: artifacts full."; end.Report != want {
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
	repo, err := filepath.EvalSymlinks(repo) // git writes the real path into a worktree's .git file
	if err != nil {
		t.Fatal(err)
	}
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
	must(repo, "worktree", "add", "-q", "-b", "reef/j000001", r.worktree("j000001"), "main")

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
			spec, err := r.spec(ctx, j, tt.brief, set.JobModel, defaultUSD(tt.kind, set), "go", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if spec.MaxBudgetUSD != tt.want {
				t.Errorf("MaxBudgetUSD = %v, want %v", spec.MaxBudgetUSD, tt.want)
			}
		})
	}

	t.Run("jobs.77 the verifier's spec carries the verifier limit in Settings", func(t *testing.T) {
		j := store.Job{ID: "j000001", Kind: KindCode, Repo: repo, Branch: "reef/j000001"}
		spec, err := r.spec(ctx, j, Brief{}, set.VerifierModel, set.VerifierUSD, "go", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if spec.MaxBudgetUSD != 2 {
			t.Errorf("MaxBudgetUSD = %v, want 2", spec.MaxBudgetUSD)
		}
	})

	t.Run("jobs.76 each kind reads its own limit from Settings", func(t *testing.T) {
		got := api.CodingSettings{JobModel: "opus", VerifierModel: "haiku", CodeUSD: 7, ExploreUSD: 3, ResearchUSD: 1.5, VerifierUSD: 4}
		for kind, want := range map[string]float64{KindCode: 7, KindExplore: 3, KindResearch: 1.5} {
			if usd := defaultUSD(kind, got); usd != want {
				t.Errorf("%s limit = %v, want %v", kind, usd, want)
			}
		}
	})
}

func TestRefsDenied(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	t.Cleanup(func() { _ = os.RemoveAll(home + "-worktrees") })
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	must := func(args ...string) {
		t.Helper()
		if _, err := git(ctx, repo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	must("init", "-q", "-b", "main")
	must("-c", "user.name=Pat", "-c", "user.email=pat@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	r := New(nil, engine.Config{}, home, nil, time.Minute, func(context.Context) string { return "" },
		allowAll, slog.New(slog.DiscardHandler))
	for _, id := range []string{"j000001", "j000002"} {
		must("worktree", "add", "-q", "-b", "reef/"+id, r.worktree(id), "main")
	}
	own, other := filepath.Join(repo, ".git", "worktrees", "j000001"), filepath.Join(repo, ".git", "worktrees", "j000002")

	for name, replace := range map[string]func(t *testing.T, dotGit string){
		"a FIFO": func(t *testing.T, dotGit string) {
			if err := syscall.Mkfifo(dotGit, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a forged gitdir": func(t *testing.T, dotGit string) {
			if err := os.WriteFile(dotGit, []byte("gitdir: "+other+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run("jobs.67 a job that replaced its worktree's .git with "+name+" neither hangs the next spec nor unlocks another job's folder", func(t *testing.T) {
			dotGit := filepath.Join(r.worktree("j000001"), ".git")
			if err := os.Remove(dotGit); err != nil {
				t.Fatal(err)
			}
			replace(t, dotGit)
			type result struct {
				deny []string
				err  error
			}
			done := make(chan result, 1)
			go func() {
				deny, err := refsDenied(ctx, repo, "j000001", "reef/j000001", []string{"j000001", "j000002"})
				done <- result{deny, err}
			}()
			select {
			case got := <-done:
				if got.err != nil {
					t.Fatal(got.err)
				}
				if !slices.Contains(got.deny, other) {
					t.Errorf("another job's git folder %s is not denied: %v", other, got.deny)
				}
				if slices.Contains(got.deny, own) {
					t.Errorf("the job's own git folder %s is denied: %v", own, got.deny)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("refsDenied is still waiting on the worktree's .git after 5s")
			}
		})
	}
}
