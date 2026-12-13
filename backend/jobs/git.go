package jobs

// git.go runs git, and gh and az for the draft PR. git runs only in an owner repo, never in a job's
// worktree: a job can point its `.git` at a config of its own, and `core.fsmonitor` there would run
// outside the sandbox.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// refsDenied is every path in the repo's git folder that the job in worktree dir, on branch, may not
// write: each other branch and its lock, the tags, remotes, notes, replace refs and stash, HEAD,
// packed-refs and their locks, and the other worktrees' folders. claude's sandbox lets a deny win
// over an allow inside it, so the job's branch can't be carved out of a deny of refs/. A branch
// made after this is not in it.
func refsDenied(ctx context.Context, repo, dir, branch string) ([]string, error) {
	own, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return nil, fmt.Errorf("read the worktree's .git: %w", err)
	}
	out, err := git(ctx, repo, "for-each-ref", "--format=%(refname)", "refs/heads")
	if err != nil {
		return nil, fmt.Errorf("list the repo's branches: %w", err)
	}
	gitDir := filepath.Join(repo, ".git")
	worktrees, err := os.ReadDir(filepath.Join(gitDir, "worktrees"))
	if err != nil {
		return nil, fmt.Errorf("list the repo's worktrees: %w", err)
	}
	var deny []string
	for _, p := range []string{"HEAD", "HEAD.lock", "packed-refs", "packed-refs.lock", "refs/tags",
		"refs/remotes", "refs/notes", "refs/replace", "refs/stash", "refs/stash.lock"} {
		deny = append(deny, filepath.Join(gitDir, p))
	}
	for ref := range strings.Lines(out) {
		if ref = strings.TrimSpace(ref); ref != "refs/heads/"+branch {
			deny = append(deny, filepath.Join(gitDir, ref), filepath.Join(gitDir, ref+".lock"))
		}
	}
	for _, w := range worktrees {
		if w.Name() != filepath.Base(strings.TrimSpace(string(own))) {
			deny = append(deny, filepath.Join(gitDir, "worktrees", w.Name()))
		}
	}
	return deny, nil
}

// removeWorktree removes the job's worktree from its repo, branch kept. A repo that can't do it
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
