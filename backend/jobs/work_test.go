package jobs

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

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
	return New(nil, engine.Config{}, home, art, 0, func(context.Context) string { return "" },
		slog.New(slog.DiscardHandler)), art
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
	t.Run("art.4 a link, a hard link, a pipe and a dotfile are not saved; each file is moved once", func(t *testing.T) {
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
		if want := "Done.\n\nArtifacts added: chart.csv.\nNot saved: hard.csv."; end.Report != want {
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
	t.Run("art.4 a file of exactly 25 MB is saved; one byte more is skipped", func(t *testing.T) {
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
		if want := "Done.\n\nArtifacts added: fits.bin.\nSkipped over.bin: over 25 MB."; end.Report != want {
			t.Errorf("report %q, want %q", end.Report, want)
		}
		if got, want := names(t, art), []string{"fits.bin"}; !slices.Equal(got, want) {
			t.Errorf("the bot's artifacts %v, want %v", got, want)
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
