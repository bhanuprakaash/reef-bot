package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"reefbot/store"
)

// Folders in backups. A restore is staged as restoring-<unix ms>, and what it replaces is then kept
// as before-restore-<unix ms>, both with the same time.
const (
	_restoring = "restoring-"
	_before    = "before-restore-"
	// _jobFolders holds, in a copy from before a restore, the folder of jobs' folders, which is beside
	// the home.
	_jobFolders = "job-folders"
	_keepBefore = 30 * 24 * time.Hour
)

var (
	// ErrNoCopy is returned by Restore for a name that is not in List.
	ErrNoCopy = errors.New("no such copy")
	errStaged = errors.New("a restore is already waiting for reefd to restart")
)

// Copy is one the owner can restore.
type Copy struct {
	Name          string
	Made          time.Time
	BeforeRestore bool // it holds what a restore replaced; else it is a daily copy
	path          string
}

// List is the copies there are, newest first.
func (b *Backups) List() ([]Copy, error) {
	var copies []Copy
	for _, dir := range []string{filepath.Join(b.home, "backups", "daily"), filepath.Join(b.home, "backups")} {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("list copies: %w", err)
		}
		for _, e := range entries {
			c := Copy{Name: e.Name(), path: filepath.Join(dir, e.Name())}
			db, err := os.Stat(filepath.Join(c.path, "reef.db"))
			if err != nil {
				continue
			}
			if at, ok := stamped(c.Name, _before); ok {
				c.Made, c.BeforeRestore = at, true
			} else if _, err := time.Parse(time.DateOnly, c.Name); err == nil {
				c.Made = db.ModTime()
			} else {
				continue
			}
			copies = append(copies, c)
		}
	}
	slices.SortFunc(copies, func(a, b Copy) int { return b.Made.Compare(a.Made) })
	return copies, nil
}

// stamped is the time in a folder's name, prefix and then unix ms.
func stamped(name, prefix string) (time.Time, bool) {
	s, ok := strings.CutPrefix(name, prefix)
	ms, err := strconv.ParseInt(s, 10, 64)
	return time.UnixMilli(ms), ok && err == nil
}

// Restore stages the copy of that name to replace the home's data when reefd next starts (Finish);
// the caller then stops reefd. What the copy had left to do is stopped in the staged one. A failure
// changes nothing.
func (b *Backups) Restore(ctx context.Context, name string) error {
	// The daily copy removes old copies, and a copy skips files that go as it reads them.
	b.mu.Lock()
	defer b.mu.Unlock()
	copies, err := b.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(copies, func(c Copy) bool { return c.Name == name })
	switch {
	case i < 0:
		return ErrNoCopy
	case b.staged:
		return errStaged
	}
	if err := b.room([]string{copies[i].path}); err != nil {
		return err
	}
	if err := sameDisk(b.home, b.home+"-worktrees"); err != nil {
		return err
	}
	staged := filepath.Join(b.home, "backups", _restoring+strconv.FormatInt(time.Now().UnixMilli(), 10))
	tmp := staged + ".tmp"
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := copyTree(ctx, b.log, copies[i].path, tmp); err != nil {
		return fmt.Errorf("stage the copy: %w", err)
	}
	if err := store.StopUnfinished(ctx, filepath.Join(tmp, "reef.db")); err != nil {
		return err
	}
	if err := os.Rename(tmp, staged); err != nil {
		return fmt.Errorf("stage the copy: %w", err)
	}
	b.staged = true
	return nil
}

// sameDisk fails when worktrees is there but on another disk than home, as when home is a link to one:
// it can't be renamed into home, and a restore that can't finish keeps reefd from starting.
func sameDisk(home, worktrees string) error {
	var h, w syscall.Stat_t
	err := syscall.Stat(worktrees, &w)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err = errors.Join(err, syscall.Stat(home, &h)); err != nil {
		return fmt.Errorf("find the disks: %w", err)
	}
	if h.Dev != w.Dev {
		return fmt.Errorf("%s is on another disk than %s", worktrees, home)
	}
	return nil
}

// Finish puts a staged restore in place of the home's data, before the home is opened, and keeps
// what it replaces as a copy. A start cut off part way through is finished by the next. An error
// means the home can't be opened; a restore that fails while the data can still go back is logged.
func Finish(home string, log *slog.Logger) error { return finish(home, os.Rename, log) }

func finish(home string, rename func(from, to string) error, log *slog.Logger) error {
	lock, err := store.LockHome(home)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	dir := filepath.Join(home, "backups")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("find a restore: %w", err)
	}
	for _, e := range entries {
		name, half := strings.CutSuffix(e.Name(), ".tmp")
		at, ok := stamped(name, _restoring)
		switch {
		case !ok:
		case half: // it was cut off while it was staged, or dropped
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				log.Warn("half-staged restore not removed", "err", err)
			}
		default:
			staged := filepath.Join(dir, e.Name())
			before := filepath.Join(dir, _before+strconv.FormatInt(at.UnixMilli(), 10))
			err := swap(home, staged, before, rename)
			if err == nil {
				continue
			}
			// Once before has its name, only finishing the swap gives the home all its data again.
			if _, named := os.Lstat(before); !errors.Is(named, fs.ErrNotExist) {
				return fmt.Errorf("restore a backup: %w", err)
			}
			if back := undo(home, staged, before+".tmp", rename); back != nil {
				return fmt.Errorf("restore a backup: %w", errors.Join(err, back))
			}
			log.Warn("backup not restored, the data is as it was", "err", err)
		}
	}
	return nil
}

// undo moves back what a swap moved to aside before it failed, and drops the staged copy.
func undo(home, staged, aside string, rename func(from, to string) error) error {
	entries, err := os.ReadDir(aside)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if err := rename(filepath.Join(aside, e.Name()), inHome(home, e.Name())); err != nil {
			return err
		}
	}
	// Renamed first: a removal cut off must not leave part of a copy for the next start to swap in.
	if err := rename(staged, staged+".tmp"); err != nil {
		return err
	}
	_ = os.Remove(aside)
	_ = os.RemoveAll(staged + ".tmp") // the next start removes what is left
	return nil
}

// inHome is where the entry a copy names name goes back to.
func inHome(home, name string) string {
	if name == _jobFolders {
		return home + "-worktrees" // package jobs keeps the jobs' folders there
	}
	return filepath.Join(home, name)
}

// swap moves the home's data to before and the staged data into the home. Every move is a rename,
// and before is named only once all of the home's data is in it, so running it again finishes it.
func swap(home, staged, before string, rename func(from, to string) error) error {
	worktrees := inHome(home, _jobFolders)
	if _, err := os.Lstat(before); errors.Is(err, fs.ErrNotExist) {
		tmp := before + ".tmp"
		if err := os.MkdirAll(tmp, 0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(home)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !slices.Contains(_stays, e.Name()) {
				if err := rename(filepath.Join(home, e.Name()), filepath.Join(tmp, e.Name())); err != nil {
					return err
				}
			}
		}
		// A start removes a job's folder when no job of the database names it, so they go with it.
		if err := rename(worktrees, filepath.Join(tmp, _jobFolders)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := rename(tmp, before); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	entries, err := os.ReadDir(staged)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := rename(filepath.Join(staged, e.Name()), inHome(home, e.Name())); err != nil {
			return err
		}
	}
	return os.Remove(staged)
}

// removeExpired removes the copies from before a restore that are 30 days old, and logs what it can't.
func (b *Backups) removeExpired(now time.Time) {
	dir := filepath.Join(b.home, "backups")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		b.log.Warn("old copies not removed", "err", err)
	}
	for _, e := range entries {
		if at, ok := stamped(e.Name(), _before); ok && now.Sub(at) >= _keepBefore {
			path := filepath.Join(dir, e.Name())
			// First, as List has no copy without one: part of a copy must not be restored.
			err := os.Remove(filepath.Join(path, "reef.db"))
			if err == nil || errors.Is(err, fs.ErrNotExist) {
				err = b.remove(path)
			}
			if err != nil {
				b.log.Warn("old copy not removed", "err", err)
			}
		}
	}
}
