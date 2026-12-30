package jobs

// notsaved.go is what becomes of the files in a job's folder that no artifact takes: they are moved
// to the bot's not-saved folder, a folder for each run, until the tidy removes them.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/store"
)

// _notSavedCap is the most bytes a bot's not-saved folder takes.
const _notSavedCap = 250 << 20

// jobFiles is the folder that holds what the job makes for the owner.
func (r *Runner) jobFiles(j store.Job) string {
	if j.Kind == KindResearch {
		return r.scratch(j.ID) // holds the report until it is copied
	}
	return r.files(j.ID)
}

// runFolder is where what that run of the job left is kept.
func (r *Runner) runFolder(j store.Job, run int) string {
	return filepath.Join(artifacts.NotSaved(r.home, j.Bot), fmt.Sprintf("%s-run%d", j.ID, run))
}

// notSavedRuns is what each run of the job left that is no artifact, newest run first, as the folders
// on disk have it; never nil.
func (r *Runner) notSavedRuns(j store.Job) []api.NotSaved {
	out := []api.NotSaved{}
	for run := j.RunNo; run > 0; run-- {
		if names := entryNames(r.runFolder(j, run)); len(names) > 0 {
			out = append(out, api.NotSaved{Run: run, Files: names})
		}
	}
	return out
}

// entryNames is the names in dir, in order; none when it can't be read.
func entryNames(dir string) []string {
	entries, _ := os.ReadDir(dir)
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

// entriesOf is what a job's folder holds, nothing when there is none. The job may have put a link where
// its folder was: what that leads to is not the job's to give, so it holds nothing either.
func entriesOf(folder string) ([]fs.DirEntry, error) {
	info, err := os.Lstat(folder)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	_ = os.Chmod(folder, info.Mode().Perm()|0o700) // nothing moves out of a read-only folder
	return os.ReadDir(folder)
}

// sweep moves what is left in the job's folder from to not-saved, then removes the folder; one that a
// move failed in stays. A stopped job ends with no keep to report what was moved, so its report
// gains the lines here. The error is the store's.
func (r *Runner) sweep(ctx context.Context, j store.Job, from string, stopped bool) error {
	lines, left := r.leave(j, from)
	if stopped && len(lines) > 0 {
		if err := r.st.AddJobReport(ctx, j.ID, "\n\n"+strings.Join(lines, "\n")); err != nil {
			return err
		}
	}
	if left == nil {
		_ = os.RemoveAll(from)
	}
	return nil
}

// leave moves what is in a job's folder from, but _kept and what holds no data (a pipe, a socket, a
// device, an empty folder), into its run's folder, a link as the link: nothing is followed or read. One that would take
// the bot's not-saved files past _notSavedCap is deleted. lines are for the job's report. An error
// means something is still in from, which must then stay.
func (r *Runner) leave(j store.Job, from string) (lines []string, err error) {
	r.leaving.Lock() // two jobs of a bot can end at once, each measuring before it moves
	defer r.leaving.Unlock()
	entries, err := entriesOf(from)
	var errs []error
	if err != nil {
		r.log.Warn("job folder not read", "job", j.ID, "err", err)
		errs = append(errs, err)
	}
	to := r.runFolder(j, j.RunNo)
	var deleted, failed []string
	for _, e := range entries {
		if e.Name() == _kept || e.Type()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice) != 0 {
			continue
		}
		over, err := r.moveAside(j.Bot, filepath.Join(from, e.Name()), to)
		switch {
		case err != nil:
			r.log.Warn("job file not moved", "job", j.ID, "file", e.Name(), "err", err)
			failed = append(failed, "Not saved: "+short(e.Name(), 100)+".")
			errs = append(errs, err)
		case over:
			deleted = append(deleted, short(e.Name(), 100))
		}
	}
	// From the disk, so those moved before a crash that came before the job's end was stored are named.
	if names := entryNames(to); len(names) > 0 {
		for i := range names {
			names[i] = short(names[i], 100)
		}
		// The job's own report names them where it left them, so this one says where they are now.
		lines = append(lines, "Not saved as artifacts: "+strings.Join(names, ", ")+". They were moved to "+to+
			", where they stay for 3 days.")
	}
	if len(deleted) > 0 {
		lines = append(lines, "Deleted, over the 250 MB kept for files not saved: "+strings.Join(deleted, ", ")+".")
	}
	return append(lines, failed...), errors.Join(errs...)
}

// moveAside moves the entry at path into the folder to, but a folder with no file in it, replacing one of its name there, which this
// run left before a crash. over says it was deleted instead, as the bot's not-saved files would pass
// _notSavedCap with it.
func (r *Runner) moveAside(bot int64, path, to string) (over bool, err error) {
	size, files, err := weigh(path)
	if err != nil || files == 0 { // claude leaves an empty .claude folder beside what it writes
		return false, err
	}
	dst := filepath.Join(to, filepath.Base(path))
	if err := os.RemoveAll(dst); err != nil {
		return false, err
	}
	used, _, err := weigh(artifacts.NotSaved(r.home, bot))
	if err != nil {
		return false, err
	}
	if used+size > _notSavedCap {
		return true, os.RemoveAll(path)
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return false, err
	}
	return false, os.Rename(path, dst)
}

// weigh is the bytes and the number of files of root and all in it, by Lstat, so no link is followed; 0 when there is no root.
// On the way each folder is made its owner's to read and write: a read-only one, such as in a Go
// module cache, can't be renamed or removed.
func weigh(root string) (size int64, files int, err error) {
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(path, info.Mode().Perm()|0o700)
		}
		size += info.Size()
		files++
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return size, files, err
}
