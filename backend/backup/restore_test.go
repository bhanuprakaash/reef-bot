package backup_test

import (
	"bytes"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/backup"
	"reefbot/store"
)

var _discard = slog.New(slog.DiscardHandler)

// holds checks that home and its job's folder hold now, and the newest copy from before a restore
// holds kept.
func holds(t *testing.T, when, home, now, kept string) {
	t.Helper()
	for dir, want := range map[string]map[string]string{
		home:                {"memory/me.md": now},
		home + "-worktrees": {"j1/work.txt": now},
		filepath.Join(home, "backups", newest(t, home)): {"memory/me.md": kept, "job-folders/j1/work.txt": kept},
	} {
		if got := tree(t, dir); !maps.Equal(got, want) {
			t.Errorf("%s: %s has %q, want %q", when, dir, got, want)
		}
	}
}

// staged is the folder of the restore that waits in home, "" when none does.
func staged(t *testing.T, home string) string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(home, "backups", "restoring-*"))
	if err != nil || len(got) > 1 {
		t.Fatalf("staged %q (%v)", got, err)
	}
	return strings.Join(got, "")
}

// tree is each file under root, at the top but for what a restore leaves where it is, with its text.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if slices.Contains([]string{"logs", "backups", "deleted", "work", "reef.lock"}, rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && !strings.HasPrefix(rel, "reef.db") {
			files[rel] = read(t, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func restore(t *testing.T, home, name string) {
	t.Helper()
	if err := backup.New(home, nil, slog.New(slog.DiscardHandler)).Restore(t.Context(), name); err != nil {
		t.Fatal(err)
	}
}

// newest is the newest copy from before a restore.
func newest(t *testing.T, home string) string {
	t.Helper()
	copies, err := backup.New(home, nil, slog.New(slog.DiscardHandler)).List()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(copies, func(c backup.Copy) bool { return c.BeforeRestore })
	if i < 0 {
		t.Fatalf("no copy from before a restore in %+v", copies)
	}
	return copies[i].Name
}

// twiceRestored is a home with "c" in its memory and in a job's folder, and a restore staged that
// brings back "b": what an earlier restore replaced, its job's folder with it.
func twiceRestored(t *testing.T) string {
	t.Helper()
	home, st, b := open(t)
	me, job := filepath.Join(home, "memory/me.md"), filepath.Join(home+"-worktrees", "j1/work.txt")
	write(t, me, "a")
	daily(t, b, _noon)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, me, "b")
	write(t, job, "b")
	write(t, filepath.Join(home, "logs/reefd.log"), "log")
	restore(t, home, "2026-12-10")
	if err := backup.Finish(home, _discard); err != nil {
		t.Fatal(err)
	}
	if got := read(t, me); got != "a" {
		t.Fatalf("restored memory %q, want a", got)
	}
	write(t, me, "c")
	write(t, job, "c")
	restore(t, home, newest(t, home))
	return home
}

func TestRestore(t *testing.T) {
	t.Parallel()

	t.Run("backup.15 a job's folders are set aside with the data and come back with it", func(t *testing.T) {
		t.Parallel()
		home := twiceRestored(t)
		before := newest(t, home) // it holds b
		// As a reefd that crashed leaves it; SQLite would read it into the restored database.
		write(t, filepath.Join(home, "reef.db-wal"), "crashed")

		if err := backup.Finish(home, _discard); err != nil {
			t.Fatal(err)
		}

		job := filepath.Join(home+"-worktrees", "j1/work.txt")
		if got := read(t, job); got != "b" {
			t.Errorf("the job's folder holds %q, want b", got)
		}
		after := newest(t, home)
		if after == before {
			t.Fatalf("no new copy from before the restore: %s", after)
		}
		if got := read(t, filepath.Join(home, "backups", after, "job-folders/j1/work.txt")); got != "c" {
			t.Errorf("the job's folder set aside holds %q, want c", got)
		}
		if got := read(t, filepath.Join(home, "backups", after, "reef.db-wal")); got != "crashed" {
			t.Errorf("the log set aside holds %q", got)
		}
		if _, err := os.Lstat(filepath.Join(home, "reef.db-wal")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the crash's log is still in the home: %v", err)
		}
		// A daily copy has no job's folder, so restoring one leaves none.
		restore(t, home, "2026-12-10")
		if err := backup.Finish(home, _discard); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(job); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the job's folder is still beside the home: %v", err)
		}
	})

	t.Run("backup.16 a restore cut off after any step is finished by the next start", func(t *testing.T) {
		t.Parallel()
		errCut := errors.New("cut")
		steps := 0
		for n := 0; ; n++ {
			home := twiceRestored(t)
			done := 0
			// Nothing is moved after the cut, as by a process that is gone.
			err := backup.FinishWith(home, func(from, to string) error {
				if done == n {
					return errCut
				}
				err := os.Rename(from, to)
				if done++; done == n {
					return errCut
				}
				return err
			}, _discard)
			if err != nil && !errors.Is(err, errCut) {
				t.Fatalf("cut after %d: %v", n, err)
			}
			cut := err != nil
			for range 2 { // the next start, and the one after changes nothing
				if err := backup.Finish(home, _discard); err != nil {
					t.Fatalf("cut after %d: %v", n, err)
				}
			}
			holds(t, "cut after "+strconv.Itoa(n), home, "b", "c")
			if got := staged(t, home); got != "" {
				t.Errorf("cut after %d: %s is left", n, got)
			}
			if got := read(t, filepath.Join(home, "logs/reefd.log")); got != "log" {
				t.Errorf("cut after %d: the log holds %q", n, got)
			}
			if !cut {
				break
			}
			steps = n
		}
		// memory, the database, the jobs' folders and the copy's name out; the same in.
		if steps < 7 {
			t.Errorf("cut after %d steps at most, want each of 7 or more", steps)
		}
	})

	t.Run("backup.16 a cut while what was moved goes back leaves the home whole", func(t *testing.T) {
		t.Parallel()
		errStuck, errCut := errors.New("stuck"), errors.New("cut")
		// The k-th move fails, and m of those that undo the swap are made before the cut.
		for k := 1; k <= 4; k++ {
			for m := 0; ; m++ {
				when := "move " + strconv.Itoa(k) + " failed, cut after " + strconv.Itoa(m)
				home := twiceRestored(t)
				moves, cut := 0, false
				err := backup.FinishWith(home, func(from, to string) error {
					switch moves++; {
					case moves == k:
						return errStuck
					case moves > k+m:
						cut = true
						return errCut
					}
					return os.Rename(from, to)
				}, _discard)
				if cut != (err != nil) {
					t.Fatalf("%s: %v", when, err)
				}
				for range 2 {
					if err := backup.Finish(home, _discard); err != nil {
						t.Fatalf("%s: %v", when, err)
					}
				}
				// Restored whole by the next start, or as it was before the restore.
				now, kept := "c", "b"
				if cut && read(t, filepath.Join(home, "memory/me.md")) == "b" {
					now, kept = "b", "c"
				}
				holds(t, when, home, now, kept)
				if got := staged(t, home); got != "" {
					t.Errorf("%s: %s is left", when, got)
				}
				if !cut {
					break
				}
			}
		}
	})

	t.Run("backup.26 a move that fails before all is set aside is undone, and the start goes on", func(t *testing.T) {
		t.Parallel()
		errStuck := errors.New("stuck")
		// memory, the database and the jobs' folders out, then the copy's name.
		for k := 1; k <= 4; k++ {
			when := "move " + strconv.Itoa(k) + " failed"
			home := twiceRestored(t)
			var log bytes.Buffer
			moves := 0
			err := backup.FinishWith(home, func(from, to string) error {
				if moves++; moves == k {
					return errStuck
				}
				return os.Rename(from, to)
			}, slog.New(slog.NewTextHandler(&log, nil)))
			if err != nil {
				t.Fatalf("%s: %v", when, err)
			}
			holds(t, when, home, "c", "b")
			left, err := filepath.Glob(filepath.Join(home, "backups", "*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(left) != 2 { // daily, and the copy from before the earlier restore
				t.Errorf("%s: backups has %q", when, left)
			}
			if !strings.Contains(log.String(), "err=stuck") {
				t.Errorf("%s: the log says %q", when, log.String())
			}
		}
		// A move back that fails too, and a move that fails once all is set aside.
		for when, fails := range map[string]func(move int) bool{
			"nothing moves from the 3rd move on": func(move int) bool { return move >= 3 },
			"the 5th move failed":                func(move int) bool { return move == 5 },
		} {
			home := twiceRestored(t)
			moves := 0
			err := backup.FinishWith(home, func(from, to string) error {
				if moves++; fails(moves) {
					return errStuck
				}
				return os.Rename(from, to)
			}, _discard)
			if !errors.Is(err, errStuck) {
				t.Errorf("%s: Finish ended with %v, want %v", when, err, errStuck)
			}
			if err := backup.Finish(home, _discard); err != nil {
				t.Fatalf("%s: %v", when, err)
			}
			holds(t, when, home, "b", "c")
		}
	})

	t.Run("backup.27 a half-staged restore that can't be removed is passed over", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		shut := filepath.Join(home, "backups/restoring-1700000000000.tmp/shut")
		write(t, filepath.Join(shut, "in"), "x")
		if err := os.Chmod(shut, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
		var log bytes.Buffer

		var err error
		bound(t, func() { err = backup.Finish(home, slog.New(slog.NewTextHandler(&log, nil))) })

		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(log.String(), filepath.Join(shut, "in")) {
			t.Errorf("the log does not name what stayed: %q", log.String())
		}
	})

	t.Run("backup.16 a locked home is refused, and a half-staged restore is dropped", func(t *testing.T) {
		t.Parallel()
		home, st, _ := open(t)
		half := filepath.Join(home, "backups/restoring-1700000000000.tmp")
		write(t, filepath.Join(half, "memory/me.md"), "half")

		if err := backup.Finish(home, _discard); !errors.Is(err, store.ErrLocked) {
			t.Fatalf("Finish on a locked home: %v", err)
		}
		read(t, filepath.Join(half, "memory/me.md"))

		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
		if err := backup.Finish(home, _discard); err != nil {
			t.Fatal(err)
		}
		if got := names(t, filepath.Join(home, "backups")); len(got) != 0 {
			t.Errorf("left %q", got)
		}
		if _, err := os.Lstat(filepath.Join(home, "memory")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the half-staged memory is in the home: %v", err)
		}
	})

	t.Run("backup.14 what the copy had left to do is stopped in the staged one alone", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		db := database(t, filepath.Join(home, "reef.db"))
		for _, q := range []string{
			`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, phase, branch, base, created_at,
				updated_at, last_event_at)
			SELECT column1, 1, column1, 'code', '{}', '/r', column2, column3, '', '', 0, 0, 0 FROM (VALUES
				('queued', 'queued', NULL), ('running', 'running', NULL), ('pushing', 'running', 'pushing'),
				('interrupted', 'interrupted', NULL), ('asking', 'needs_input', NULL), ('done', 'done', NULL))`,
			`INSERT INTO runs (id, bot_id, started_at, ended_at, kind, session_id) VALUES
				(1, 1, 0, NULL, 'chat', 'open'), (2, 1, 0, NULL, 'timer', NULL), (3, 1, 0, 5, 'chat', 'ended')`,
			`INSERT INTO events (bot_id, source, source_id, payload, run_id, attempts, created_at) VALUES
				(1, 'chat', 'running', '{}', 1, 1, 0), (1, 'card', 'card taken', '{}', 1, 1, 0),
				(1, 'job', 'job taken', '{}', 1, 1, 0), (1, 'timer', 'fire taken', '{}', 2, 1, 0),
				(1, 'chat', 'waiting', '{}', NULL, 0, 0), (1, 'job', 'job waiting', '{}', NULL, 0, 0),
				(1, 'start', 'start waiting', '{}', NULL, 0, 0), (1, 'timer', 'fire waiting', '{}', NULL, 0, 0)`,
		} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		daily(t, b, _noon)

		if err := b.Restore(t.Context(), "2026-12-10"); err != nil {
			t.Fatal(err)
		}

		rows := func(path, query string) []string {
			t.Helper()
			res, err := database(t, path).Query(query)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Close() }()
			var out []string
			for res.Next() {
				var s sql.NullString
				if err := res.Scan(&s); err != nil {
					t.Fatal(err)
				}
				out = append(out, s.String)
			}
			return out
		}
		path := filepath.Join(staged(t, home), "reef.db")
		got := rows(path, `SELECT concat_ws(' ', id, state, phase) FROM jobs ORDER BY rowid`)
		want := []string{"queued stopped", "running stopped", "pushing stopped", "interrupted stopped",
			"asking needs_input", "done done"}
		if !slices.Equal(got, want) {
			t.Errorf("jobs %q, want %q", got, want)
		}
		got = rows(path, `SELECT concat_ws(' ', source_id, iif(run_id IS NULL, 'waits', error),
			iif(payload->>'held', 'held', NULL)) FROM events LEFT JOIN runs ON runs.id = run_id ORDER BY events.id`)
		want = []string{"running stopped", "card taken waits", "job taken waits held", "fire taken stopped",
			"waiting stopped", "job waiting waits held", "start waiting waits held", "fire waiting waits"}
		if !slices.Equal(got, want) {
			t.Errorf("events %q, want %q", got, want)
		}
		if got := rows(path, `SELECT id FROM runs WHERE ended_at IS NULL`); len(got) != 0 {
			t.Errorf("runs %q are open", got)
		}
		// What is said after the copy is in claude's record of its sessions, so none may be resumed.
		got = rows(path, `SELECT concat_ws(' ', id, session_id, error) FROM runs WHERE id = 3 OR session_id IS NOT NULL`)
		if !slices.Equal(got, []string{"3"}) {
			t.Errorf("runs with a session, and the ended one: %q, want only 3, as it ended", got)
		}
		day := filepath.Join(home, "backups/daily/2026-12-10/reef.db")
		got = rows(day, `SELECT state FROM jobs WHERE id = 'running'`)
		if !slices.Equal(got, []string{"running"}) {
			t.Errorf("the daily copy's job is %q, want it as it was", got)
		}
	})

	t.Run("backup.17 a restore that can't be made changes nothing and says why", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		daily(t, b, _noon)
		dir := filepath.Join(home, "backups/daily")
		write(t, filepath.Join(dir, "2026-12-08/reef.db"), "no database")
		daily(t, b, _noon.AddDate(0, 0, 1))
		if _, err := database(t, filepath.Join(dir, "2026-12-11/reef.db")).Exec("PRAGMA user_version = 999"); err != nil {
			t.Fatal(err)
		}
		before := names(t, filepath.Join(home, "backups"))

		for _, name := range []string{"", "daily", "../daily/2026-12-10", "2026-12-09"} {
			if err := b.Restore(t.Context(), name); !errors.Is(err, backup.ErrNoCopy) {
				t.Errorf("restore %q: %v, want %v", name, err, backup.ErrNoCopy)
			}
		}
		for _, name := range []string{"2026-12-08", "2026-12-11"} { // no database, and a newer Reef's
			if err := b.Restore(t.Context(), name); err == nil || backup.Said(err, "otherwise") != "otherwise" {
				t.Errorf("restore %s: %v", name, err)
			}
		}
		// A copy whose database went while it was staged must not get an empty one.
		gone := filepath.Join(t.TempDir(), "reef.db")
		if err := store.StopUnfinished(t.Context(), gone); err == nil {
			t.Error("a missing database was readied")
		}
		if _, err := os.Lstat(gone); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a database was made: %v", err)
		}
		b.SetFree(0)
		err := b.Restore(t.Context(), "2026-12-10")
		want := "Not enough free disk space to copy your data: 1.1 GB must be free."
		if got := backup.Said(err, "otherwise"); got != want {
			t.Errorf("restore with no room: %q, want %q", got, want)
		}
		if got := names(t, filepath.Join(home, "backups")); !slices.Equal(got, before) {
			t.Errorf("backups has %q, want %q", got, before)
		}

		b.SetFree(1 << 40)
		// The jobs' folders on another disk can't be moved into the home.
		if err := os.Symlink("/dev", home+"-worktrees"); err != nil {
			t.Fatal(err)
		}
		if err := b.Restore(t.Context(), "2026-12-10"); err == nil {
			t.Error("a restore was staged that no start could finish")
		}
		if err := os.Remove(home + "-worktrees"); err != nil {
			t.Fatal(err)
		}
		if err := b.Restore(t.Context(), "2026-12-10"); err != nil {
			t.Fatal(err)
		}
		first := staged(t, home)
		if err := b.Restore(t.Context(), "2026-12-10"); err == nil {
			t.Error("a second restore was staged")
		}
		if got := staged(t, home); got != first {
			t.Errorf("staged %s, want %s", got, first)
		}
	})

	t.Run("backup.18 the copies are listed newest first, each with when it was made", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		dir := filepath.Join(home, "backups")
		at := func(path string, made time.Time) {
			write(t, filepath.Join(dir, path, "reef.db"), "x")
			if err := os.Chtimes(filepath.Join(dir, path, "reef.db"), made, made); err != nil {
				t.Fatal(err)
			}
		}
		before := "before-restore-" + strconv.FormatInt(_noon.Add(-36*time.Hour).UnixMilli(), 10)
		at("daily/2026-12-08", _noon.Add(-48*time.Hour))
		at("daily/2026-12-10", _noon)
		at(before, _noon)
		for _, path := range []string{"daily/2026-12-11.tmp", "daily/mine", "upgrade", "restoring-1700000000000",
			"before-restore-1700000000000.tmp"} {
			at(path, _noon)
		}
		write(t, filepath.Join(dir, "daily/2026-12-07/half"), "x")

		copies, err := b.List()
		if err != nil {
			t.Fatal(err)
		}

		var got []string
		for _, c := range copies {
			got = append(got, c.Name+" "+c.Made.UTC().Format("01-02 15:04")+" "+strconv.FormatBool(c.BeforeRestore))
		}
		want := []string{"2026-12-10 12-10 12:00 false", before + " 12-09 00:00 true", "2026-12-08 12-08 12:00 false"}
		if !slices.Equal(got, want) {
			t.Errorf("copies %q, want %q", got, want)
		}
	})

	t.Run("backup.19 copies from before a restore aren't among the 7 and go after 30 days", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		dir := filepath.Join(home, "backups")
		now := _noon.AddDate(0, 0, 8)
		made := func(daysAgo int) string {
			return "before-restore-" + strconv.FormatInt(now.AddDate(0, 0, -daysAgo).UnixMilli(), 10)
		}
		for _, name := range []string{made(30), made(29), made(31) + ".tmp"} {
			write(t, filepath.Join(dir, name, "reef.db"), "x")
		}

		for i := range 9 {
			daily(t, b, _noon.AddDate(0, 0, i))
		}

		want := []string{made(31) + ".tmp", made(29), "daily"}
		if got := names(t, dir); !slices.Equal(got, want) {
			t.Errorf("backups has %q, want %q", got, want)
		}
		if got := names(t, filepath.Join(dir, "daily")); len(got) != 7 {
			t.Errorf("daily copies %q, want 7", got)
		}
	})

	t.Run("backup.24 old copies with folders a job made read-only are removed", func(t *testing.T) {
		t.Parallel()
		home, _, b := open(t)
		dir := filepath.Join(home, "backups")
		before := "before-restore-" + strconv.FormatInt(_noon.AddDate(0, 0, -31).UnixMilli(), 10)
		for _, path := range []string{"daily/2026-12-01", before + "/job-folders/j1"} {
			shut := filepath.Join(dir, path, "shut")
			write(t, filepath.Join(shut, "in"), "x")
			if err := os.Chmod(shut, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
		}
		for i := 2; i <= 7; i++ {
			write(t, filepath.Join(dir, "daily/2026-12-0"+strconv.Itoa(i), "reef.db"), "x")
		}

		var err error
		bound(t, func() { err = b.Daily(t.Context(), _noon) })

		if err != nil {
			t.Fatal(err)
		}
		if got := names(t, dir); !slices.Equal(got, []string{"daily"}) {
			t.Errorf("backups has %q, want daily alone", got)
		}
		want := []string{"2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07",
			"2026-12-10"}
		if got := names(t, filepath.Join(dir, "daily")); !slices.Equal(got, want) {
			t.Errorf("daily copies %q, want %q", got, want)
		}
	})

	t.Run("backup.25 a copy that can't be removed is logged, not told as a failed copy", func(t *testing.T) {
		t.Parallel()
		home, st, _ := open(t)
		var log bytes.Buffer
		b := backup.New(home, st, slog.New(slog.NewTextHandler(&log, nil)))
		dir := filepath.Join(home, "backups")
		before := filepath.Join(dir, "before-restore-"+strconv.FormatInt(_noon.AddDate(0, 0, -31).UnixMilli(), 10))
		write(t, filepath.Join(before, "reef.db"), "x")
		for i := 1; i <= 7; i++ {
			write(t, filepath.Join(dir, "daily/2026-12-0"+strconv.Itoa(i), "reef.db"), "x")
		}
		b.SetRemove(func(string) error { return errors.New("stuck") })

		// The second day starts with what the first could not remove.
		for i := range 2 {
			if err := b.Daily(t.Context(), _noon.AddDate(0, 0, i)); err != nil {
				t.Fatal(err)
			}
			if got := b.Failed(); got != "" {
				t.Errorf("failed %q, want none", got)
			}
		}

		read(t, filepath.Join(dir, "daily/2026-12-11/reef.db"))
		read(t, filepath.Join(dir, "daily/2026-12-01.tmp/reef.db"))
		copies, err := b.List()
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(copies, func(c backup.Copy) bool { return c.BeforeRestore }) {
			t.Errorf("a copy whose removal was cut off is listed: %+v", copies)
		}
		if got := strings.Count(log.String(), `msg="old copy not removed" err=stuck`); got < 4 {
			t.Errorf("%d removals logged, want each: %s", got, log.String())
		}
	})

	t.Run("backup.20 a failed daily copy is told as a sentence until one succeeds", func(t *testing.T) {
		t.Parallel()
		home, st, b := open(t)
		b.SetFree(0)
		_ = b.Daily(t.Context(), _noon)
		want := "Not enough free disk space to copy your data: 1.1 GB must be free."
		if got := b.Failed(); got != want {
			t.Errorf("failed %q, want %q", got, want)
		}
		b.SetFree(1 << 40)
		daily(t, b, _noon)
		if got := b.Failed(); got != "" {
			t.Errorf("failed %q after a copy, want none", got)
		}
		if err := st.Close(); err != nil { // the database can't be copied
			t.Fatal(err)
		}
		_ = b.Daily(t.Context(), _noon.AddDate(0, 0, 1))
		want = "Reef couldn't make today's copy. Its log says why."
		if got := b.Failed(); got != want {
			t.Errorf("failed %q, want %q", got, want)
		}
		if got := names(t, filepath.Join(home, "backups/daily")); len(got) != 1 {
			t.Errorf("copies %q, want the first alone", got)
		}
	})
}
