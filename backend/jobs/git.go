package jobs

// git.go runs git, and gh and az for the draft PR, and moves a code job's work: clone makes the job's
// folder a clone of its own, and bring takes its branch back into the owner's repo. git runs in an
// owner repo, and in a job's folder only while clone makes it: after that the job has written there,
// and a command could run what it left outside the sandbox.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const _gitLimit = 2 * time.Minute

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
	// The whole group is killed: a fetch starts upload-pack in the job's folder, and a FIFO the job left
	// there would hold it, and our wait on stderr, for good.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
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
	if _, err := run(ctx, nil, "git", append(args, "--", repo, gitDir)...); err != nil {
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

// bring brings the job's branch from its folder into the owner's repo. A branch that something but
// Reef moved since is left as it is: the owner can check it out and commit on it.
//
// git reads here a folder the job wrote: git's docs say upload-pack, which the fetch runs in it, is
// safe on an untrusted repo. They say that of no other command, so none runs there after clone.
func bring(ctx context.Context, repo, dir, branch string) error {
	ref := "refs/heads/" + branch
	// An error is that there is no branch yet. An entry with no message, as update-ref leaves, is a
	// bare newline.
	last, err := git(ctx, repo, "log", "-g", "-1", "--no-show-signature", "--format=%gs", ref, "--")
	if err == nil && last != "" && !strings.HasPrefix(last, "reef: ") {
		return fmt.Errorf("%s was changed in %s since Reef put the job's work there; the job's own commits "+
			"are in %s until that folder is removed, 3 days after the job ends", branch, repo, dir)
	}
	_, err = run(ctx, []string{"GIT_REFLOG_ACTION=reef"}, "git", "-C", repo, "-c", "core.logAllRefUpdates=true",
		"fetch", "-q", "--no-tags", "--no-write-fetch-head",
		"--no-prune", // the owner's fetch.prune would apply here too
		"--no-recurse-submodules", dir, "+"+ref+":"+ref)
	return err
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
