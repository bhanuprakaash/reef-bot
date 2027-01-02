package backup_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"reefbot/backup"
	"reefbot/store"
)

var _noon = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func open(t *testing.T) (string, *store.Store, *backup.Backups) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return home, st, backup.New(home, st, slog.New(slog.DiscardHandler))
}

func daily(t *testing.T, b *backup.Backups, now time.Time) {
	t.Helper()
	if err := b.Daily(t.Context(), now); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func mode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}

func database(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// during calls do each time the copy looks whether it may go on, which it does between the pieces of
// the files it copies.
type during struct {
	context.Context
	do func()
}

func (d during) Err() error {
	d.do()
	return d.Context.Err()
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=Reef",
		"-c", "user.email=reef@localhost"}, args...)...)
	// Fixed dates give fixed object names, so the new ones fall in the same folders each time.
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE=2026-12-10T12:00:00Z", "GIT_COMMITTER_DATE=2026-12-10T12:00:00Z")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %q: %v: %s", args, err, out)
	}
}

func TestBackups(t *testing.T) {
	t.Parallel()

	t.Run("backup.1 a day's copy holds the database and the home's files as they are", func(t *testing.T) {
		t.Parallel()
		home, st, b := open(t)
		bots, err := st.Bots(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err := st.AddMessage(t.Context(), bots[0].ID, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{
			"memory/me.md":                    "# Me\n",
			"bots/1/memory/loops.md":          "# Loops\n",
			"bots/1/skills/standup/SKILL.md":  "Say what moved.\n",
			"bots/1/artifacts/plan.md":        "# Plan\n",
			"added-later/deeper/settings.txt": "on\n",
		}
		for path, body := range files {
			write(t, filepath.Join(home, path), body)
		}
		plan := filepath.Join(home, "bots/1/artifacts/plan.md")
		if err := os.Chmod(plan, 0o444); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(home, "memory"), 0o755); err != nil {
			t.Fatal(err)
		}
		links := map[string]string{"bots/1/artifacts/latest.md": "plan.md", "top-link": "gone/nowhere"}
		for path, to := range links {
			if err := os.Symlink(to, filepath.Join(home, path)); err != nil {
				t.Fatal(err)
			}
		}
		if err := syscall.Mkfifo(filepath.Join(home, "bots/1/pipe"), 0o600); err != nil {
			t.Fatal(err)
		}

		daily(t, b, _noon)

		day := filepath.Join(home, "backups/daily/2026-12-10")
		for path, body := range files {
			if got := read(t, filepath.Join(day, path)); got != body {
				t.Errorf("%s holds %q, want %q", path, got, body)
			}
		}
		for path, to := range links {
			if got, err := os.Readlink(filepath.Join(day, path)); got != to {
				t.Errorf("%s links to %q (%v), want %q", path, got, err, to)
			}
		}
		for path, want := range map[string]fs.FileMode{
			".":                        fs.ModeDir | 0o700,
			"memory":                   fs.ModeDir | 0o700,
			"bots/1/artifacts/plan.md": 0o444,
			"memory/me.md":             0o600,
			"reef.db":                  0o600,
		} {
			if got := mode(t, filepath.Join(day, path)); got != want {
				t.Errorf("%s has mode %v, want %v", path, got, want)
			}
		}
		if _, err := os.Lstat(filepath.Join(day, "bots/1/pipe")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the pipe is in the copy: %v", err)
		}
		var text string
		err = database(t, filepath.Join(day, "reef.db")).
			QueryRow("SELECT json_extract(payload, '$.text') FROM events WHERE source_id = 'm1'").Scan(&text)
		if err != nil || text != "hello" {
			t.Errorf("the copied database has message %q (%v), want hello", text, err)
		}
	})

	t.Run("backup.2 what the home can do without is left out, at its top only", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		for _, path := range []string{"logs/reefd.log", "backups/other", "deleted/memory-1/me.md", "work/note.md",
			"bots/1/artifacts/logs", "bots/1/work"} {
			write(t, filepath.Join(home, path), "x")
		}

		daily(t, b, _noon)

		day := filepath.Join(home, "backups/daily/2026-12-10")
		if got, want := names(t, day), []string{"bots", "reef.db"}; !slices.Equal(got, want) {
			t.Errorf("the copy has %q, want %q", got, want)
		}
		read(t, filepath.Join(day, "bots/1/artifacts/logs"))
		read(t, filepath.Join(day, "bots/1/work"))
	})

	t.Run("backup.3 one copy a date, the next after midnight", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		me := filepath.Join(home, "memory/me.md")
		// East of UTC, so both sides of this midnight are the same date in UTC.
		zone := time.FixedZone("", 5*60*60)
		write(t, me, "first")
		daily(t, b, time.Date(2026, 12, 10, 0, 1, 0, 0, zone))
		write(t, me, "second")
		daily(t, b, time.Date(2026, 12, 10, 23, 59, 0, 0, zone))
		dir := filepath.Join(home, "backups/daily")
		if got := read(t, filepath.Join(dir, "2026-12-10/memory/me.md")); got != "first" {
			t.Errorf("a second try the same date left %q, want first", got)
		}

		daily(t, b, time.Date(2026, 12, 11, 0, 1, 0, 0, zone))

		if got, want := names(t, dir), []string{"2026-12-10", "2026-12-11"}; !slices.Equal(got, want) {
			t.Fatalf("copies %q, want %q", got, want)
		}
		if got := read(t, filepath.Join(dir, "2026-12-11/memory/me.md")); got != "second" {
			t.Errorf("the next date's copy holds %q, want second", got)
		}
	})

	t.Run("backup.4 the newest 7 are kept, and what isn't a daily copy stays", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		others := []string{"backups/reef-1700000000000-v1.db", "backups/upgrade/reef-1700000000001-v2.db",
			"backups/daily/mine/note"}
		for _, path := range others {
			write(t, filepath.Join(home, path), "x")
		}

		for i := range 9 {
			daily(t, b, _noon.AddDate(0, 0, i))
		}

		want := []string{"2026-12-12", "2026-12-13", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17",
			"2026-12-18", "mine"}
		if got := names(t, filepath.Join(home, "backups/daily")); !slices.Equal(got, want) {
			t.Errorf("copies %q, want %q", got, want)
		}
		for _, path := range others {
			read(t, filepath.Join(home, path))
		}
	})

	t.Run("backup.5 a copy a crash cut short is replaced", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		dir := filepath.Join(home, "backups/daily")
		write(t, filepath.Join(dir, "2026-12-09.tmp/half"), "x")
		write(t, filepath.Join(dir, "2026-12-10.tmp/half"), "x")

		daily(t, b, _noon)

		if got, want := names(t, dir), []string{"2026-12-10"}; !slices.Equal(got, want) {
			t.Fatalf("copies %q, want %q", got, want)
		}
		if got, want := names(t, filepath.Join(dir, "2026-12-10")), []string{"reef.db"}; !slices.Equal(got, want) {
			t.Errorf("the copy has %q, want %q", got, want)
		}
	})

	t.Run("backup.6 a failed copy removes no older one and leaves nothing half made", func(t *testing.T) {
		t.Parallel()
		home, st, b := open(t)
		dir := filepath.Join(home, "backups/daily")
		old := []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06",
			"2026-12-07", "2026-12-08"}
		for _, day := range old {
			write(t, filepath.Join(dir, day, "reef.db"), "x")
		}
		if err := st.Close(); err != nil { // the database can't be copied
			t.Fatal(err)
		}

		if err := b.Daily(t.Context(), _noon); err == nil {
			t.Fatal("the copy did not fail")
		}

		if got := names(t, dir); !slices.Equal(got, old) {
			t.Errorf("copies %q, want %q", got, old)
		}
	})

	t.Run("backup.7 a quit in the middle of a copy ends it there", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		big := filepath.Join(home, "big")
		write(t, big, "")
		if err := os.Truncate(big, 1<<30); err != nil { // sparse, and far more than is copied before the quit
			t.Fatal(err)
		}
		ctx, quit := context.WithCancel(t.Context())
		defer quit()
		done := make(chan error, 1)
		go func() { done <- b.Daily(ctx, _noon) }()
		copied := filepath.Join(home, "backups/daily/2026-12-10.tmp/big")
		for {
			if info, err := os.Stat(copied); err == nil && info.Size() > 0 {
				break
			}
			select {
			case err := <-done:
				t.Fatalf("the copy ended before the quit: %v", err)
			case <-time.After(time.Millisecond):
			}
		}

		quit()

		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("the copy ended with %v, want %v", err, context.Canceled)
		}
		if got := names(t, filepath.Join(home, "backups/daily")); len(got) != 0 {
			t.Errorf("left %q", got)
		}
	})

	t.Run("backup.8 a message is saved while a big database is copied", func(t *testing.T) {
		t.Parallel()
		home, st, _ := open(t)
		bots, err := st.Bots(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, err = database(t, filepath.Join(home, "reef.db")).Exec(`CREATE TABLE filler AS
			WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 128)
			SELECT zeroblob(1 << 20) AS b FROM n`)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "copy.db")
		done := make(chan error, 1)
		go func() { done <- st.CopyTo(t.Context(), path) }()
		for {
			if info, err := os.Stat(path); err == nil && info.Size() > 0 {
				break
			}
			select {
			case err := <-done:
				t.Fatalf("the copy ended before the send: %v", err)
			case <-time.After(time.Millisecond):
			}
		}

		if err := st.AddMessage(t.Context(), bots[0].ID, "m1", "hello"); err != nil {
			t.Fatal(err)
		}

		select {
		case err := <-done:
			t.Fatalf("the send waited for the copy to end (%v)", err)
		default:
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})

	t.Run("backup.10 a copy that would leave under 1 GB free is not made, and says what must be free", func(t *testing.T) {
		t.Parallel()
		for what, fill := range map[string]func(home string){
			"a 5 MB file": func(home string) { write(t, filepath.Join(home, "memory/big"), string(make([]byte, 5<<20))) },
			"a 5 MB database": func(home string) {
				_, err := database(t, filepath.Join(home, "reef.db")).Exec("CREATE TABLE filler AS SELECT zeroblob(5 << 20)")
				if err != nil {
					t.Fatal(err)
				}
			},
		} {
			home, _, b := open(t)
			fill(home)
			b.SetFree(1_004_000_000)

			err := b.Daily(t.Context(), _noon)

			want := "Not enough free disk space to copy your data: 1.1 GB must be free."
			if err == nil || err.Error() != want {
				t.Fatalf("%s: the copy ended with %v, want %q", what, err, want)
			}
			if got := names(t, filepath.Join(home, "backups/daily")); len(got) != 0 {
				t.Errorf("%s: left %q", what, got)
			}
			b.SetFree(1_100_000_000)
			daily(t, b, _noon)
		}
	})

	t.Run("backup.21 what can't be read is left out, and a copy that can't be written fails", func(t *testing.T) {
		t.Parallel()
		home, st, _ := open(t)
		var log bytes.Buffer
		b := backup.New(home, st, slog.New(slog.NewTextHandler(&log, nil)))
		notSaved := filepath.Join(home, "bots/1/not-saved")
		file, folder := filepath.Join(notSaved, "locked"), filepath.Join(notSaved, "shut")
		write(t, file, "x")
		write(t, filepath.Join(folder, "in"), "x")
		write(t, filepath.Join(home, "memory/me.md"), "# Me\n")
		for _, path := range []string{file, folder} {
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })

		var err error
		bound(t, func() { err = b.Daily(t.Context(), _noon) })

		if err != nil {
			t.Fatal(err)
		}
		day := filepath.Join(home, "backups/daily/2026-12-10")
		read(t, filepath.Join(day, "memory/me.md"))
		if got := names(t, filepath.Join(day, "bots/1/not-saved")); !slices.Equal(got, []string{"shut"}) {
			t.Errorf("not-saved has %q, want the folder alone", got)
		}
		if got := names(t, filepath.Join(day, "bots/1/not-saved/shut")); len(got) != 0 {
			t.Errorf("the shut folder has %q, want nothing", got)
		}
		for _, path := range []string{file, folder} {
			if !strings.Contains(log.String(), "path="+path) {
				t.Errorf("the log does not name %s: %s", path, log.String())
			}
		}

		// The folder of the next day's copy is shut while the first file goes into it.
		write(t, filepath.Join(home, "memory/you.md"), "# You\n")
		into := filepath.Join(home, "backups/daily/2026-12-11.tmp/memory")
		t.Cleanup(func() { _ = os.Chmod(into, 0o700) })
		ctx := during{t.Context(), func() {
			if _, err := os.Stat(filepath.Join(into, "me.md")); err == nil {
				_ = os.Chmod(into, 0o500)
			}
		}}
		bound(t, func() { err = b.Daily(ctx, _noon.AddDate(0, 0, 1)) })
		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("a copy that can't be written ended with %v, want %v", err, fs.ErrPermission)
		}
	})

	t.Run("backup.22 a file that goes while the copy is made is left out", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		write(t, filepath.Join(home, "memory/a"), "a")
		write(t, filepath.Join(home, "memory/b"), "b")
		copied := filepath.Join(home, "backups/daily/2026-12-10.tmp/memory")
		ctx := during{t.Context(), func() {
			// memory has been listed by the time its first file is copied.
			if _, err := os.Stat(filepath.Join(copied, "a")); err == nil {
				_ = os.Remove(filepath.Join(home, "memory/b"))
			}
		}}

		if err := b.Daily(ctx, _noon); err != nil {
			t.Fatal(err)
		}

		if got := names(t, filepath.Join(home, "backups/daily/2026-12-10/memory")); !slices.Equal(got, []string{"a"}) {
			t.Errorf("the copy's memory has %q, want a alone", got)
		}
	})

	t.Run("backup.23 a removal cut off leaves no part of a copy under its date", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		dir := filepath.Join(home, "backups/daily")
		for i := range 7 {
			daily(t, b, _noon.AddDate(0, 0, i-7))
		}
		b.SetRemove(func(path string) error {
			if err := os.Remove(filepath.Join(path, "reef.db")); err != nil {
				t.Error(err)
			}
			return errors.New("cut")
		})

		_ = b.Daily(t.Context(), _noon)

		want := []string{"2026-12-03.tmp", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07", "2026-12-08",
			"2026-12-09", "2026-12-10"}
		if got := names(t, dir); !slices.Equal(got, want) {
			t.Fatalf("copies %q, want %q", got, want)
		}
		b.SetRemove(os.RemoveAll)
		daily(t, b, _noon.AddDate(0, 0, 1))
		want = []string{"2026-12-05", "2026-12-06", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10",
			"2026-12-11"}
		if got := names(t, dir); !slices.Equal(got, want) {
			t.Errorf("copies %q, want %q", got, want)
		}
	})

	t.Run("backup.11 a commit made while the artifacts are copied leaves the copy whole", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		repo := filepath.Join(home, "bots/1/artifacts")
		write(t, filepath.Join(repo, "plan.md"), "# Plan\n")
		git(t, repo, "init", "-q")
		git(t, repo, "add", "plan.md")
		git(t, repo, "commit", "-qm", "plan")
		copied := filepath.Join(home, "backups/daily/2026-12-10.tmp/bots/1/artifacts")
		committed := false
		ctx := during{t.Context(), func() {
			// The first time the copy is in the middle of the repo's objects.
			if _, err := os.Stat(filepath.Join(copied, ".git/objects")); committed || err != nil {
				return
			}
			committed = true
			write(t, filepath.Join(repo, "plan.md"), "# Plan, again\n")
			git(t, repo, "commit", "-qam", "again")
		}}

		if err := b.Daily(ctx, _noon); err != nil {
			t.Fatal(err)
		}

		if !committed {
			t.Fatal("no commit was made while the copy ran")
		}
		git(t, filepath.Join(home, "backups/daily/2026-12-10/bots/1/artifacts"), "fsck")
	})
}
