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
	"slices"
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

// refs is every ref of the repo and the sha it points at, but for the job branches under
// refs/heads/reef/, which jobs of one repo move each their own.
func refs(ctx context.Context, repo string) (map[string]string, error) {
	out, err := git(ctx, repo, "for-each-ref", "--format=%(refname) %(objectname)")
	if err != nil {
		return nil, err
	}
	found := map[string]string{}
	for line := range strings.Lines(out) {
		name, sha, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !strings.HasPrefix(name, "refs/heads/reef/") {
			found[name] = sha
		}
	}
	return found, nil
}

// movedRefs says which of the refs in before are gone or elsewhere now, "" when none are.
func movedRefs(ctx context.Context, repo string, before map[string]string) (string, error) {
	after, err := refs(ctx, repo)
	if err != nil {
		return "", err
	}
	var moved []string
	for name, sha := range before {
		switch now, ok := after[name]; {
		case !ok:
			moved = append(moved, name+" (deleted)")
		case now != sha:
			moved = append(moved, fmt.Sprintf("%s (%s -> %s)", name, sha[:12], now[:12]))
		}
	}
	slices.Sort(moved)
	return strings.Join(moved, ", "), nil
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
