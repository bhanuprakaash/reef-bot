// Package backup keeps a daily copy of the home, as plain files in backups/daily/<date>, and
// restores a copy.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"reefbot/store"
)

const (
	_keep = 7
	// _spare is what a copy leaves free: a full disk fails reefd's own writes, which ends it, and its
	// next start would copy again.
	_spare = 1e9
)

var (
	// _stays are the home's entries that are no part of its data: no copy has them, and a restore
	// leaves them where they are. Naming them, not the data, puts a folder added later in the copy.
	_stays = []string{"logs", "backups", "deleted", "work", "reef.lock"}
	// _leftOut are those and the database, which goes in a daily copy through the store.
	_leftOut = append(slices.Clip(_stays), "reef.db", "reef.db-wal", "reef.db-shm")
)

// Backups makes the daily copies of one home and restores them.
type Backups struct {
	home   string
	st     *store.Store
	log    *slog.Logger
	free   func(dir string) (uint64, error) // the bytes free on the disk dir is on
	remove func(path string) error          // removes a folder and what it holds

	mu     sync.Mutex // held while copies are made, staged or removed
	staged bool       // guarded by mu: a restore waits for reefd to restart

	failed atomic.Value // the string Failed answers with
}

// New is the daily copies of home, whose database st holds open.
func New(home string, st *store.Store, log *slog.Logger) *Backups {
	return &Backups{home: home, st: st, log: log, free: freeSpace, remove: removeAll}
}

// Run makes the day's copy now if there is none, then looks again every hour until ctx is done.
func (b *Backups) Run(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := b.Daily(ctx, time.Now()); err != nil && ctx.Err() == nil {
			b.log.Warn("daily copy of the home", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Failed is why the latest try at a daily copy failed, as the owner reads it; "" when it did not.
func (b *Backups) Failed() string {
	why, _ := b.failed.Load().(string)
	return why
}

// Said is err as the owner reads it: a copy there is no room for says what it needs, and any other
// failure is for the log, so the owner gets otherwise.
func Said(err error, otherwise string) string {
	if full, ok := errors.AsType[noRoomError](err); ok {
		return full.Error()
	}
	return otherwise
}

// Daily makes the copy for the date of now, when there is none yet, then removes all but the newest 7.
// It also removes the copies from before a restore that are 30 days old.
func (b *Backups) Daily(ctx context.Context, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removeExpired(now)
	err := b.copyDay(ctx, now)
	switch {
	case ctx.Err() != nil: // a quit is no failure
	case err != nil:
		b.failed.Store(Said(err, "Reef couldn't make today's copy. Its log says why."))
	default:
		b.failed.Store("")
	}
	return err
}

func (b *Backups) copyDay(ctx context.Context, now time.Time) error {
	dir := filepath.Join(b.home, "backups", "daily")
	day := filepath.Join(dir, now.Format(time.DateOnly))
	if _, err := os.Lstat(day); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create backup folder: %w", err)
	}
	// A crash leaves the .tmp of the day it was on.
	b.removeOld(dir, ".tmp", 0)
	tmp := day + ".tmp"
	// A failed copy goes at once: left on a full disk, it would fail reefd's own writes.
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := b.copyTo(ctx, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, day); err != nil {
		return fmt.Errorf("save copy: %w", err)
	}
	b.removeOld(dir, "", _keep)
	return nil
}

func (b *Backups) copyTo(ctx context.Context, dst string) error {
	entries, err := os.ReadDir(b.home)
	if err != nil {
		return fmt.Errorf("list home: %w", err)
	}
	var kept []string
	for _, e := range entries {
		if !slices.Contains(_leftOut, e.Name()) {
			kept = append(kept, e.Name())
		}
	}
	sized := []string{filepath.Join(b.home, "reef.db"), filepath.Join(b.home, "reef.db-wal")}
	for _, name := range kept {
		sized = append(sized, filepath.Join(b.home, name))
	}
	if err := b.room(sized); err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return fmt.Errorf("create copy: %w", err)
	}
	if err := b.st.CopyTo(ctx, filepath.Join(dst, "reef.db")); err != nil {
		return err
	}
	for _, name := range kept {
		if err := copyTree(ctx, b.log, filepath.Join(b.home, name), filepath.Join(dst, name)); err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
	}
	return nil
}

// noRoomError is the bytes that must be free for a copy there is no room for.
type noRoomError uint64

func (n noRoomError) Error() string {
	return fmt.Sprintf("Not enough free disk space to copy your data: %.1f GB must be free.",
		math.Ceil(float64(n)/1e8)/10)
}

// room fails unless the home's disk has space for the files at and under paths, and _spare more.
func (b *Backups) room(paths []string) error {
	need := uint64(_spare)
	for _, path := range paths {
		err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				var info fs.FileInfo
				if info, err = d.Info(); err == nil {
					need += uint64(info.Size())
				}
			}
			// What the copy leaves out needs no room.
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		})
		if err != nil {
			return fmt.Errorf("size of copy: %w", err)
		}
	}
	free, err := b.free(b.home)
	if err != nil {
		return fmt.Errorf("free space: %w", err)
	}
	if free < need {
		return noRoomError(need)
	}
	return nil
}

func freeSpace(dir string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return s.Bavail * uint64(s.Bsize), nil
}

// copyTree copies src to dst. Links are copied as links; sockets and other odd files are left out, as
// is what leftOut passes over. A folder named objects goes last: a bot commits to its artifacts
// meanwhile, and git writes an object before what names it.
func copyTree(ctx context.Context, log *slog.Logger, src, dst string) error {
	var objects []string
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err == nil && path != src && d.IsDir() && d.Name() == "objects" {
			objects = append(objects, path)
			return fs.SkipDir
		}
		if err != nil {
			return leftOut(log, path, err)
		}
		return copyEntry(ctx, log, path, dst+strings.TrimPrefix(path, src), d.Type())
	})
	for _, path := range objects {
		if err == nil {
			err = copyTree(ctx, log, path, dst+strings.TrimPrefix(path, src))
		}
	}
	return err
}

// leftOut is nil for a source that is gone, as reefd is at work in the home, or that may not be read:
// the copy does without it. Only a failed read of the source comes here, so a copy that can't be
// written fails.
func leftOut(log *slog.Logger, path string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.Is(err, fs.ErrPermission):
		log.Warn("left out of the copy", "path", path, "err", err)
		return nil
	}
	return err
}

func copyEntry(ctx context.Context, log *slog.Logger, src, dst string, kind fs.FileMode) error {
	switch kind {
	case fs.ModeDir:
		return os.Mkdir(dst, 0o700)
	case fs.ModeSymlink:
		to, err := os.Readlink(src)
		if err != nil {
			return leftOut(log, src, err)
		}
		return os.Symlink(to, dst)
	case 0:
		return copyFile(ctx, log, src, dst)
	}
	return nil
}

func copyFile(ctx context.Context, log *slog.Logger, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return leftOut(log, src, err)
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// In pieces, so a quit ends it in the middle of a big file.
	for err == nil {
		if err = ctx.Err(); err == nil {
			_, err = io.CopyN(out, in, 1<<20)
		}
	}
	if errors.Is(err, io.EOF) {
		err = out.Chmod(info.Mode().Perm())
	}
	return errors.Join(err, out.Close())
}

// removeAll removes path and what it holds, also where a job made folders read-only.
func removeAll(path string) error {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700) // nothing is removed from a read-only folder
		}
		return nil
	})
	return os.RemoveAll(path)
}

// removeOld removes the folders in dir named <date><suffix>, but the newest keep. What it can't remove
// is only logged: the day's copy does not depend on it.
func (b *Backups) removeOld(dir, suffix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		b.log.Warn("old copies not removed", "err", err)
		return
	}
	var dated []string
	for _, e := range entries {
		date, ok := strings.CutSuffix(e.Name(), suffix)
		if _, err := time.Parse(time.DateOnly, date); ok && err == nil && e.IsDir() {
			dated = append(dated, e.Name())
		}
	}
	// ReadDir sorts by name, which for these names is oldest first.
	for _, name := range dated[:max(0, len(dated)-keep)] {
		path := filepath.Join(dir, name)
		if suffix == "" {
			// A removal cut off must not leave part of a copy that looks whole. Under .tmp, the next day's
			// copy finishes it.
			if err := os.Rename(path, path+".tmp"); err != nil {
				b.log.Warn("old copy not removed", "err", err)
				continue
			}
			path += ".tmp"
		}
		if err := b.remove(path); err != nil {
			b.log.Warn("old copy not removed", "err", err)
		}
	}
}
