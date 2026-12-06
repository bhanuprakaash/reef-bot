// Package claude checks the owner's Claude Code: where `claude` is, its version and its sign-in.
// Below Minimum, or with no `claude` at all, no run may start it.
package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"reefbot/api"
)

// Minimum is the oldest `claude` Reef runs: the engine's Agent SDK's claudeCodeVersion.
const Minimum = "2.1.332"

const (
	_install = "curl -fsSL https://claude.ai/install.sh | bash"
	_update  = "claude update"
	_login   = "claude auth login"
	_version = "claude --version"
	_timeout = 20 * time.Second
)

// Find is the `claude` to run, "" when there is none: the one on PATH, else the installer's own
// ~/.local/bin/claude, which first run may have just made and reefd's PATH doesn't name. The
// checks and every engine start use it, so they see the same binary.
func Find() string {
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	path, err := exec.LookPath(filepath.Join(home, ".local", "bin", "claude"))
	if err != nil {
		return ""
	}
	return path
}

// Checker keeps the last check, made on the first call and again on Refresh.
type Checker struct {
	env []string // what `claude` runs with: the same as the engines'

	mu   sync.Mutex
	last *api.Claude
}

// New returns a Checker whose checks run the `claude` Find gives, with env.
func New(env []string) *Checker {
	return &Checker{env: slices.Clone(env)}
}

// Status returns the last check, checking first when there is none.
func (c *Checker) Status(ctx context.Context) api.Claude {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last != nil {
		return *c.last
	}
	st, ok := check(ctx, c.env)
	if ok {
		c.last = &st
	}
	return st
}

// Refresh checks again and returns the new state.
func (c *Checker) Refresh(ctx context.Context) api.Claude {
	st, ok := check(ctx, c.env)
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.last = &st
	}
	return st
}

// Blocked is why no run may start `claude` now, "" when one may: the line the owner sees. A block
// is checked again first, so `claude update`, or an update of its own, lifts it with no Check
// again; a look that can't check keeps the block.
func (c *Checker) Blocked(ctx context.Context) string {
	st := c.Status(ctx)
	if st.Problem == api.ClaudeMissing || st.Problem == api.ClaudeOld {
		if again := c.Refresh(ctx); again.Problem != api.ClaudeUnchecked {
			st = again
		}
	}
	switch st.Problem {
	case api.ClaudeMissing:
		return "Reef can't find Claude Code on this Mac. Install it with `" + _install + "`."
	case api.ClaudeOld:
		return fmt.Sprintf("Reef needs Claude Code %s or newer. This Mac has %s: run `%s`.",
			Minimum, st.Version, _update)
	}
	return ""
}

// check looks at `claude` now. ok is false when it couldn't be checked (`claude --version` or the
// sign-in status failed, was cut off or timed out): that state, Problem unchecked, is not kept and
// blocks nothing, so one bad call can't stop every run.
// The caller's context is not the check's: a closed page or a Stop must not cut it short.
func check(ctx context.Context, env []string) (st api.Claude, ok bool) {
	ctx = context.WithoutCancel(ctx)
	st = api.Claude{Minimum: Minimum}
	path := Find()
	if path == "" {
		st.Problem, st.Fix = api.ClaudeMissing, _install
		return st, true
	}
	st.Path = path
	out, err := run(ctx, env, path, "--version")
	if err != nil {
		return unchecked(st, err), false
	}
	st.Version, _, _ = strings.Cut(strings.TrimSpace(out), " ")
	if !atLeast(st.Version, Minimum) {
		st.Problem, st.Fix = api.ClaudeOld, _update
		return st, true
	}
	out, err = run(ctx, env, path, "auth", "status", "--json") // signed out exits non-zero, with its JSON
	var auth struct {
		LoggedIn   bool   `json:"loggedIn"`
		AuthMethod string `json:"authMethod"`
	}
	if parseErr := json.Unmarshal([]byte(out), &auth); parseErr != nil {
		return unchecked(st, cmp.Or(err, parseErr)), false
	}
	if !auth.LoggedIn {
		st.Problem, st.Fix = api.ClaudeSignedOut, _login
		return st, true
	}
	st.SignedIn, st.Method = true, method(auth.AuthMethod)
	return st, true
}

// unchecked is st for a check that failed with err.
func unchecked(st api.Claude, err error) api.Claude {
	st.Problem, st.Fix, st.Error = api.ClaudeUnchecked, _version, err.Error()
	return st
}

func run(ctx context.Context, env []string, path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, _timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	out, err := cmd.Output()
	return string(out), err
}

// method is how `claude` is signed in, in the owner's words; "" for a way Reef doesn't know.
func method(authMethod string) string {
	switch authMethod {
	case "api_key":
		return "API key"
	case "claude.ai", "oauth_token":
		return "subscription"
	}
	return ""
}

// atLeast is whether version v ("2.1.336") is least or newer; a version it can't read is not.
func atLeast(v, least string) bool {
	a, ok := parts(v)
	b, _ := parts(least)
	if !ok {
		return false
	}
	for i := range b {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return true
}

func parts(v string) ([3]int, bool) {
	var p [3]int
	fields := strings.Split(v, ".")
	if len(fields) != 3 {
		return p, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return p, false
		}
		p[i] = n
	}
	return p, true
}
