package jobs

// git.go runs git, and gh and az for the draft PR, and moves a code job's work: clone makes the job's
// folder a clone of its own, and bring takes its branch back into the owner's repo. git runs in a
// job's folder only while clone makes it: after that the job controls what is there, and reefd has no
// sandbox, so bring reads the files itself and git reads copies of them.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const _gitLimit = 2 * time.Minute

var (
	_sha = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	// The object files git names, under objects/. info/, where alternates is, is not among them.
	_objectDir  = regexp.MustCompile(`^([0-9a-f]{2}|pack)$`)
	_objectFile = regexp.MustCompile(
		`^([0-9a-f]{2}/([0-9a-f]{38}|[0-9a-f]{62})|pack/pack-([0-9a-f]{40}|[0-9a-f]{64})\.(pack|idx))$`)
)

// git runs `git -C repo args` and returns its output.
func git(ctx context.Context, repo string, args ...string) (string, error) {
	return run(ctx, nil, "git", append([]string{"-C", repo}, args...)...)
}

// run runs the command with env added to ours and returns its output; an error carries its own
// message.
func run(ctx context.Context, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, _gitLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1"), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return string(out), nil
}

// gitDir is the folder that holds the repo's refs and objects, absolute and with
// symlinks resolved as the sandbox matches them. It is not <repo>/.git when that is a file, in a
// linked worktree or a submodule.
func gitDir(ctx context.Context, repo string) (string, error) {
	out, err := git(ctx, repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("find the repo's git folder: %w", err)
	}
	dir := strings.TrimSpace(out)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repo, dir)
	}
	return filepath.EvalSymlinks(dir)
}

// clone makes dir the folder of a code job: a clone of repo with branch checked out at base.
func clone(ctx context.Context, repo, dir, branch, base string) error {
	if err := os.RemoveAll(dir); err != nil { // what a power cut left
		return fmt.Errorf("remove the folder: %w", err)
	}
	// A cut-off `git worktree add -b` can leave the branch, at base, and a locked registration of dir:
	// bring would be refused by either. Each call fails when there is nothing to remove.
	_, _ = git(ctx, repo, "worktree", "remove", "--force", "--force", dir)
	_, _ = git(ctx, repo, "update-ref", "-d", "refs/heads/"+branch, base)
	// --mirror: every ref is there by its own name. No hard links: damage to a shared object file would
	// reach the owner's repo.
	args := []string{"clone", "-q", "--mirror", "--no-hardlinks"}
	// The owner's identity in this repo; an error is that it sets none.
	local, _ := git(ctx, repo, "config", "--local", "-z", "--get-regexp", `^(user\..*|commit\.gpgsign)$`)
	for entry := range strings.SplitSeq(local, "\x00") {
		if entry != "" {
			args = append(args, "-c", strings.Replace(entry, "\n", "=", 1))
		}
	}
	gitDir := filepath.Join(dir, ".git")
	// bring reads the branch from its files, which the owner's init.defaultRefFormat=reftable would not make.
	env := []string{"GIT_DEFAULT_REF_FORMAT=files"}
	if _, err := run(ctx, env, "git", append(args, "--", repo, gitDir)...); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"config", "core.bare", "false"},
		{"checkout", "-q", "-B", branch, base},
		{"config", "--remove-section", "remote.origin"}, // else a fetch in the job writes over its own branches
	} {
		if _, err := git(ctx, dir, args...); err != nil {
			return err
		}
	}
	// A repo that is itself a partial clone may lack files of base, and checkout ends well all the same.
	if missing, err := git(ctx, dir, "ls-files", "--deleted"); err != nil || missing != "" {
		return errors.Join(err, fmt.Errorf("files missing from the checkout of %s", base))
	}
	if url, err := git(ctx, repo, "remote", "get-url", "origin"); err == nil {
		if _, err := git(ctx, dir, "remote", "add", "origin", strings.TrimSpace(url)); err != nil {
			return err
		}
	}
	// git takes config and hooks from the folder this file names: written here, and kept from the job
	// by its sandbox, so it can't name another.
	return os.WriteFile(filepath.Join(gitDir, "commondir"), []byte(".\n"), 0o600)
}

var (
	errKept  = errors.New("kept")
	_refused = regexp.MustCompile(`refusing to fetch into branch '[^']*' checked out at '(.+)'`)
)

// openIn is the folder that has the repo's branch checked out, "" for none.
func openIn(ctx context.Context, repo, branch string) string {
	at, _ := git(ctx, repo, "for-each-ref", "--format=%(worktreepath)", "refs/heads/"+branch)
	return strings.TrimSpace(at)
}

// bring brings the job's branch from its folder into the owner's repo. A branch that something but
// Reef moved since is left as it is: the owner can check it out and commit on it. One the owner has
// checked out can't move under their files. Commits that either keeps out of the repo are errKept:
// the job's folder has their only copy.
//
// A fetch from the folder would follow alternates and links the job left there to objects its sandbox
// may not read, also ones made after any check. So bring reads the branch and copies the object files
// through an os.Root, which no link leaves, into a bare repo of its own and fetches from that. The
// fetch hashes what it gets and fails when an object is missing.
func bring(ctx context.Context, repo, dir, branch string) error {
	ref := "refs/heads/" + branch
	owner, err := gitDir(ctx, repo)
	if err != nil {
		return err
	}
	format, err := git(ctx, repo, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	// A Root of its own: a link may not leave .git either. The "/." opens .git as a folder only, so a
	// FIFO there can't hold the open.
	job, err := root.OpenRoot(".git/.")
	if err != nil {
		return err
	}
	defer func() { _ = job.Close() }()
	sha, err := refSHA(job, ref)
	if err != nil {
		return fmt.Errorf("read %s in the job's folder: %w", ref, err)
	}
	if now, err := git(ctx, repo, "rev-parse", "--verify", "-q", ref); err == nil && strings.TrimSpace(now) == sha {
		return nil
	}
	// An error is that there is no branch yet. Each entry is a sha and a message, the newest first. One
	// with no message, as update-ref leaves, is not Reef's, and no entry at all, as a gc leaves after 90
	// days, can't say that the branch is.
	reflog, err := git(ctx, repo, "log", "-g", "--no-show-signature", "--format=%H %gs", ref, "--")
	_, last, _ := strings.Cut(reflog, " ")
	if err == nil && !strings.HasPrefix(last, "reef: ") {
		// A sha the branch has had is in the repo already: the folder need not be kept for it.
		if strings.Contains("\n"+reflog, "\n"+sha+" ") {
			return fmt.Errorf("%s was changed in %s since Reef put the job's work there; the job has no new "+
				"commits for it. Give that branch another name, then ask again", branch, repo)
		}
		return fmt.Errorf("%s was changed in %s since Reef put the job's work there; the job's own commits "+
			"are %w in %s. Give that branch another name, then ask again", branch, repo, errKept, dir)
	}
	tmp, err := os.MkdirTemp("", "reef-bring-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := run(ctx, nil, "git", "init", "-q", "--bare", "--template=",
		"--object-format="+strings.TrimSpace(format), tmp); err != nil {
		return err
	}
	if err := copyObjects(ctx, job, owner, tmp); err != nil {
		return fmt.Errorf("copy the job's objects: %w", err)
	}
	// --git-dir: the owner's safe.bareRepository=explicit refuses -C here.
	if _, err := run(ctx, nil, "git", "--git-dir="+tmp, "-c", "core.hooksPath=/dev/null",
		"update-ref", ref, sha); err != nil {
		return err
	}
	_, err = run(ctx, []string{"GIT_REFLOG_ACTION=reef", "LC_ALL=C"}, "git", "-C", repo, "-c", "core.logAllRefUpdates=true",
		"fetch", "-q", "--no-tags", "--no-write-fetch-head",
		"--no-prune", // the owner's fetch.prune would apply here too
		"--no-recurse-submodules", tmp, "+"+ref+":"+ref)
	// Git's own refusal, as it also knows a branch that a rebase or bisect holds, which openIn misses. LC_ALL
	// keeps it in English.
	if err != nil {
		if m := _refused.FindStringSubmatch(err.Error()); m != nil {
			return fmt.Errorf("%s is open in %s, so the job's new commits could not come in there; they are %w in %s. "+
				"Once %s is on another branch, ask again", branch, m[1], errKept, dir, m[1])
		}
	}
	return err
}

// refSHA is where ref is in the git folder job: its own file, else its line in packed-refs.
func refSHA(job *os.Root, ref string) (string, error) {
	var sha string
	f, err := openRegular(job, ref)
	switch {
	case err == nil:
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, 100))
		if err != nil {
			return "", err
		}
		sha = strings.TrimSpace(string(b))
	case errors.Is(err, fs.ErrNotExist):
		packed, err := openRegular(job, "packed-refs")
		if err != nil {
			return "", err
		}
		defer func() { _ = packed.Close() }()
		lines := bufio.NewScanner(packed)
		for lines.Scan() {
			if id, name, _ := strings.Cut(lines.Text(), " "); name == ref {
				sha = id
			}
		}
		if err := lines.Err(); err != nil {
			return "", err
		}
	default:
		return "", err
	}
	if !_sha.MatchString(sha) {
		return "", errors.New("no commit id there")
	}
	return sha, nil
}

// copyObjects lets the bare repo tmp serve the job's commits: it borrows the objects of owner, the
// owner's git folder, has its shallow boundary, and gets the object files of the git folder job that
// owner has none of by name.
func copyObjects(ctx context.Context, job *os.Root, owner, tmp string) error {
	ctx, cancel := context.WithTimeout(ctx, _gitLimit)
	defer cancel()
	objects := filepath.Join(owner, "objects")
	alternates := filepath.Join(tmp, "objects", "info", "alternates")
	if err := os.WriteFile(alternates, []byte(objects+"\n"), 0o600); err != nil {
		return err
	}
	shallow, err := os.ReadFile(filepath.Join(owner, "shallow"))
	if err == nil {
		err = os.WriteFile(filepath.Join(tmp, "shallow"), shallow, 0o600)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dirs, err := readNames(job, "objects")
	if err != nil {
		return err
	}
	// pack/ sorts last: a gc writes its pack before it removes the loose objects that went into it.
	slices.Sort(dirs)
	for _, d := range dirs {
		if !_objectDir.MatchString(d) {
			continue
		}
		// What a gc in the folder removes meanwhile is skipped: the fetch finds what is missing.
		names, err := readNames(job, "objects/"+d)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(filepath.Join(tmp, "objects", d), 0o700); err != nil {
			return err
		}
		for _, n := range names {
			name := d + "/" + n
			if !_objectFile.MatchString(name) {
				continue
			}
			if _, err := os.Lstat(filepath.Join(objects, name)); err == nil {
				continue
			}
			err := copyFile(ctx, job, "objects/"+name, filepath.Join(tmp, "objects", name))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// readNames is the names in the folder dir of root. O_NONBLOCK: a FIFO there must not hold the open.
func readNames(root *os.Root, dir string) ([]string, error) {
	f, err := root.OpenFile(dir, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
}

// openRegular opens a regular file of root. O_NONBLOCK: a FIFO there must not hold the open.
func openRegular(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a regular file", name)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// copyFile copies the regular file name of root to path, until ctx ends.
func copyFile(ctx context.Context, root *os.Root, name, path string) error {
	in, err := openRegular(root, name)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	// A chunk at a time, so a huge file the job made can't outlast ctx.
	for err == nil {
		if err = ctx.Err(); err == nil {
			_, err = io.CopyN(out, in, 1<<20)
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return errors.Join(err, out.Close())
}

// removeWorktree removes the verifier's checkout, a worktree of its repo. A repo that can't do it
// (it is gone, or moved) leaves the folder to be deleted.
func removeWorktree(ctx context.Context, repo, dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	if _, err := git(ctx, repo, "worktree", "remove", "--force", dir); err != nil {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("remove worktree: %w", err)
		}
	}
	_, _ = git(ctx, repo, "worktree", "prune")
	return nil
}
