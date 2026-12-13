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
	"regexp"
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

// gitDir is the folder that holds the repo's refs and its worktrees' folders, absolute and with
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

// refsDenied is every path in the repo's git folder that the code job id, on branch, may not write:
// every ref but its branch, and its lock, as the repo has them now; the tags, remotes, notes, replace
// refs and stash; HEAD and packed-refs and their locks; every worktree's folder but its own; and, for
// each of the other jobs in the repo, its branch, the lock and its worktree's folder, though none
// exists yet. claude's sandbox lets a deny win over an allow inside it, so the job's branch can't be
// carved out of a deny of refs/. A ref or worktree made after this, by a job with no row yet, is not
// in it. The job's own folder is found by its name, never by what the job's worktree says: the job
// writes there.
func refsDenied(ctx context.Context, repo, id, branch string, others []string) ([]string, error) {
	common, err := gitDir(ctx, repo)
	if err != nil {
		return nil, err
	}
	out, err := git(ctx, repo, "for-each-ref", "--format=%(refname)")
	if err != nil {
		return nil, fmt.Errorf("list the repo's refs: %w", err)
	}
	worktrees, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil {
		return nil, fmt.Errorf("list the repo's worktrees: %w", err)
	}
	dirs := []string{"refs/tags", "refs/remotes", "refs/notes", "refs/replace", "refs/stash"}
	deny := append([]string{"HEAD", "HEAD.lock", "packed-refs", "packed-refs.lock", "refs/stash.lock"}, dirs...)
	for ref := range strings.Lines(out) {
		ref = strings.TrimSpace(ref)
		inDir := slices.ContainsFunc(dirs, func(d string) bool { return ref == d || strings.HasPrefix(ref, d+"/") })
		if ref != "refs/heads/"+branch && !inDir {
			deny = append(deny, ref, ref+".lock")
		}
	}
	for _, other := range others {
		if other != id {
			deny = append(deny, "refs/heads/reef/"+other, "refs/heads/reef/"+other+".lock", "worktrees/"+other)
		}
	}
	own := regexp.MustCompile("^" + regexp.QuoteMeta(id) + "[0-9]*$")
	for _, w := range worktrees {
		if !own.MatchString(w.Name()) {
			deny = append(deny, "worktrees/"+w.Name())
		}
	}
	slices.Sort(deny)
	deny = slices.Compact(deny)
	for i, p := range deny {
		deny[i] = filepath.Join(common, p)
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
