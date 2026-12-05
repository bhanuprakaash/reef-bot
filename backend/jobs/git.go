package jobs

// git.go runs git. It runs only in an owner repo, never in a job's worktree: a job can point its
// `.git` at a config of its own, and `core.fsmonitor` there would run outside the sandbox.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const _gitLimit = 2 * time.Minute

// git runs `git -C repo args` and returns its output; an error carries git's own message.
func git(ctx context.Context, repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, _gitLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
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
