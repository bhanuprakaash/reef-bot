package jobs

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"reefbot/store"
)

// sparse makes files of these sizes, in MB, in the job's folder; they take no room on disk.
func sparse(t *testing.T, r *Runner, id string, files map[string]int64) {
	t.Helper()
	for name, mb := range files {
		path := filepath.Join(r.files(id), name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, mb<<20); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLeave_cap(t *testing.T) {
	t.Parallel()
	t.Run("jobs.105 a bot keeps 250 MB of files not saved: what would pass it is deleted and named", func(t *testing.T) {
		r, _ := keeper(t)
		job := func(id string, bot int64) store.Job { return store.Job{ID: id, Bot: bot, Kind: KindCode, RunNo: 1} }
		left := func(j store.Job, want ...string) {
			t.Helper()
			lines, err := r.leave(j, r.files(j.ID))
			if err != nil || !slices.Equal(lines, want) {
				t.Errorf("leave of %s = %q, %v; want %q", j.ID, lines, err, want)
			}
		}
		kept := func(files, run string) string {
			return "Not saved as artifacts: " + files + ". They were moved to " +
				filepath.Join(r.home, "bots", run) + ", where they stay for 3 days."
		}

		sparse(t, r, "j1", map[string]int64{"a.bin": 200})
		left(job("j1", 1), kept("a.bin", "1/not-saved/j1-run1"))

		// The same run again after a crash: its file is replaced, so it counts once.
		sparse(t, r, "j1", map[string]int64{"a.bin": 200})
		left(job("j1", 1), kept("a.bin", "1/not-saved/j1-run1"))

		// Another job of the bot: a folder that would pass the cap goes whole, a file that fits stays.
		sparse(t, r, "j2", map[string]int64{"big/inner.bin": 60, "fits.bin": 40})
		left(job("j2", 1), kept("fits.bin", "1/not-saved/j2-run1"), "Deleted, over the 250 MB kept for files not saved: big.")
		for _, path := range []string{
			filepath.Join(r.files("j2"), "big"),
			filepath.Join(r.home, "bots", "1", "not-saved", "j2-run1", "big"),
		} {
			if _, err := os.Lstat(path); err == nil {
				t.Errorf("%s is still there, past the cap", path)
			}
		}

		sparse(t, r, "j3", map[string]int64{"other.bin": 200})
		left(job("j3", 2), kept("other.bin", "2/not-saved/j3-run1"))
	})
}

func TestLeave_linkForFolder(t *testing.T) {
	t.Parallel()
	t.Run("jobs.102 a link where the job's folder was is not followed: what it leads to is neither moved nor made an artifact", func(t *testing.T) {
		r, art := keeper(t)
		j := store.Job{ID: "j1", Bot: 1, Kind: KindCode, RunNo: 1}
		theirs := t.TempDir()
		if err := os.WriteFile(filepath.Join(theirs, "mine.txt"), []byte("mine\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		from := r.files(j.ID)
		if err := os.MkdirAll(filepath.Dir(from), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(theirs, from); err != nil {
			t.Fatal(err)
		}

		if end := r.keep(j, store.JobEnd{State: store.JobDone, Report: "Done."}); end.Report != "Done." {
			t.Errorf("report %q, want no file named", end.Report)
		}
		if got := names(t, art); len(got) != 0 {
			t.Errorf("artifacts %v, want none", got)
		}
		if err := r.sweep(t.Context(), j, from, false); err != nil {
			t.Fatal(err)
		}
		if body, err := os.ReadFile(filepath.Join(theirs, "mine.txt")); err != nil || string(body) != "mine\n" {
			t.Errorf("the file the link leads to = %q, %v; want it where it was", body, err)
		}
		if _, err := os.Lstat(from); err == nil {
			t.Error("the link is still there")
		}
	})
}
