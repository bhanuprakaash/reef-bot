package jobs

// verify.go is the done check of a job that reported success: no committed file under a forbidden
// path, then a fresh session on the verifier model in a checkout of the job's commit, with no edit
// tools and no writes to the repo's git. Our code reads each check's exit code from the verifier's
// tool results; the verifier's words give only the verdict.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"reefbot/engine"
	"reefbot/store"
)

// The verifier's verdicts.
const (
	_pass    = "pass"
	_fail    = "fail"
	_blocked = "blocked"
)

var (
	// _verdict finds the verifier's Verdict heading and the word after it.
	_verdict = regexp.MustCompile(`(?m)^## Verdict(?:\W+(\w+))?`)
	// _exit is how the result of a Bash call that exited non-zero starts.
	_exit = regexp.MustCompile(`^Exit code (\d+)`)
)

// check is one of the brief's checks; Exit is nil while no run of it has ended with an exit code.
type check struct {
	Command string `json:"command"`
	Exit    *int   `json:"exit"`
}

// result is how the check went: "exit N", or "never ran".
func (c check) result() string {
	if c.Exit == nil {
		return "never ran"
	}
	return fmt.Sprintf("exit %d", *c.Exit)
}

// readChecks is the checks the verifier stored, as JSON.
func readChecks(stored string) []check {
	var checks []check
	_ = json.Unmarshal([]byte(stored), &checks) // stored by verified
	return checks
}

// record takes the result of a Bash call that ran the check. A result that is no exit code (a
// timeout, a denial) leaves the check as it was, and a non-zero exit stays once seen.
func (c *check) record(out string, isError bool) {
	code := 0
	if isError {
		m := _exit.FindStringSubmatch(out)
		if m == nil {
			return
		}
		code, _ = strconv.Atoi(m[1])
	}
	if c.Exit == nil || *c.Exit == 0 {
		c.Exit = &code
	}
}

// verification is what the verifier found.
type verification struct {
	verdict string
	checks  []check
	summary string
	usd     float64
}

// verified is end, the end of a job that reported success, once it is judged: it is done only when
// the verifier passes it, else failed with why. The branch's tip is read once: the forbidden paths,
// the verifier and the push all take that sha, which a done job comes with.
func (r *Runner) verified(ctx context.Context, j store.Job, b Brief, model, verifier string, usd float64,
	alive *pulse, end store.JobEnd) (store.JobEnd, string) {
	sha, err := git(ctx, j.Repo, "rev-parse", "refs/heads/"+j.Branch)
	sha = strings.TrimSpace(sha)
	if err != nil {
		end.State, end.Error = store.JobFailed, "can't read the branch: "+err.Error()
		return end, ""
	}
	if sha == j.Base {
		end.State, end.Error = store.JobFailed, fmt.Sprintf("committed nothing: %s is still at its base %s",
			j.Branch, sha[:12])
		return end, ""
	}
	files, err := touched(ctx, j, sha, b.PathsForbidden)
	switch {
	case err != nil:
		end.State, end.Error = store.JobFailed, "can't check the forbidden paths: "+err.Error()
		return end, ""
	case len(files) > 0:
		end.State, end.Error = store.JobFailed, "changed forbidden paths: "+strings.Join(files, ", ")
		return end, ""
	}
	v := r.verify(ctx, j, b, model, verifier, usd, alive, sha)
	end.Verdict, end.Verifier, end.USD = v.verdict, v.summary, v.usd
	if len(v.checks) > 0 {
		raw, _ := json.Marshal(v.checks)
		end.Checks = string(raw)
	}
	if v.verdict == _pass {
		return end, sha
	}
	var why []string
	for _, c := range v.checks {
		switch {
		case c.Exit == nil:
			why = append(why, fmt.Sprintf(`check "%s" never ran`, c.Command))
		case *c.Exit != 0:
			why = append(why, fmt.Sprintf(`check "%s" exited %d`, c.Command, *c.Exit))
		}
	}
	end.State, end.Error = store.JobFailed, strings.Join(append(why, "verifier verdict "+v.verdict), "; ")
	return end, ""
}

// touched is the files the job committed up to sha since its base that are in or under a forbidden
// path. Our git reads the owner's repo only, never the job's worktree.
func touched(ctx context.Context, j store.Job, sha string, forbidden []string) ([]string, error) {
	if len(forbidden) == 0 {
		return nil, nil
	}
	args := []string{"diff", "--name-only", "--no-renames", "-z", j.Base + "..." + sha, "--"}
	out, err := git(ctx, j.Repo, append(args, forbidden...)...)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}

// verify runs the verifier on the commit sha. It never fails: what it can't do is blocked. ctx
// ends the verifier's session; its checkout is removed whatever ends it.
func (r *Runner) verify(ctx context.Context, j store.Job, b Brief, model, verifier string, usd float64,
	alive *pulse, sha string) verification {
	write := context.WithoutCancel(ctx)
	v := verification{verdict: _blocked}
	for _, c := range b.Check {
		v.checks = append(v.checks, check{Command: strings.TrimSpace(c)})
	}
	if verifier == model {
		v.summary = fmt.Sprintf("Not verified: the verifier model is the same as the job model (%s); the "+
			"verifier must run on a different model.", model)
		return v
	}
	alive.wait()
	// Outside the home, which the sandbox makes unreadable.
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("reef-verify-%s-%d", j.ID, j.RunNo))
	err := removeWorktree(write, j.Repo, dir) // one a restart left
	if err == nil {
		_, err = git(write, j.Repo, "worktree", "add", "--detach", dir, sha)
	}
	if err != nil {
		v.summary = "The verifier could not run: " + err.Error()
		return v
	}
	defer func() {
		if err := removeWorktree(write, j.Repo, dir); err != nil {
			r.log.Warn("verifier checkout not removed", "job", j.ID, "err", err)
		}
	}()

	spec, err := r.spec(write, j, Brief{}, verifier, usd, verifierPrompt(b, j.FollowUps, sha), "", nil)
	if err == nil { // the repo's git folder holds the checkout's HEAD and the branches: commit and branch would write there
		var common string
		if common, err = gitDir(write, j.Repo); err == nil {
			spec.Sandbox, err = r.sandbox(common)
		}
	}
	if err != nil {
		v.summary = "The verifier could not run: " + err.Error()
		return v
	}
	spec.Dir, spec.Tools = dir, []string{"Bash", "Read", "Glob", "Grep"}
	// The checkout holds what the job committed, so its settings are not the verifier's to load.
	spec.SettingSources = []string{"user"}
	commands := map[string]string{} // the Bash calls made, by tool use id
	spec.Message = func(raw json.RawMessage) {
		alive.beat()
		if err := r.st.JobBeat(write, j.ID); err != nil {
			r.broke(err)
		}
		_, blocks, _ := parse(raw)
		for _, bl := range blocks {
			switch bl.Type {
			case "tool_use":
				r.logLine(j.ID, "verifier "+bl.Name+" "+short(argument(bl.Input), 100))
				var in struct {
					Command    string `json:"command"`
					Background bool   `json:"run_in_background"`
				}
				if bl.Name == "Bash" && json.Unmarshal(bl.Input, &in) == nil && !in.Background {
					commands[bl.ID] = strings.TrimSpace(in.Command)
				}
			case "tool_result":
				out := resultText(bl.Content)
				r.logLine(j.ID, "  verifier -> "+short(out, 200))
				cmd, ran := commands[bl.ToolUseID]
				for i := range v.checks {
					if ran && v.checks[i].Command == cmd {
						v.checks[i].record(out, bl.IsError)
					}
				}
			}
		}
	}

	res, err := engine.Run(ctx, r.cfg, spec, func(engine.Update) {})
	v.usd = res.CostUSD
	if ctx.Err() != nil {
		return v
	}
	if loc := _verdict.FindStringSubmatchIndex(res.Reply); loc != nil {
		v.summary = strings.TrimSpace(res.Reply[loc[0]:])
		if loc[2] >= 0 {
			switch word := strings.ToLower(res.Reply[loc[2]:loc[3]]); word {
			case _pass, _fail, _blocked:
				v.verdict = word
			}
		}
	} else {
		why := short(res.Reply, 200)
		if err != nil {
			why = err.Error()
		}
		v.summary = fmt.Sprintf("The verifier ended without a verdict (%s).", why)
	}
	var unrun []string
	for _, c := range v.checks {
		if c.Exit == nil {
			unrun = append(unrun, c.Command)
		}
	}
	if len(unrun) > 0 {
		v.verdict = _blocked
		v.summary += "\nCheck never ran: " + strings.Join(unrun, "; ")
	}
	if v.verdict == _pass && slices.ContainsFunc(v.checks, func(c check) bool { return *c.Exit != 0 }) {
		v.verdict = _fail
	}
	return v
}

// verifierPrompt is what the verifier is told: the checks first, then the lines to judge, then the
// owner's follow-ups, which win over them.
func verifierPrompt(b Brief, followUps []string, sha string) string {
	return paragraphs(
		"You verify another agent's work on this goal: "+b.Goal,
		fmt.Sprintf("You are in a checkout of its commit %s. Never edit a file and never commit.", sha[:min(12, len(sha))]),
		bullets("First run every one of these commands exactly as written, each in its own Bash call, before anything else:", b.Check),
		bullets("Then check that each of these lines is true:", b.DoneWhen),
		bullets("Then the owner sent the agent these follow-ups, oldest first. Where they differ from the goal or "+
			"the lines above, the later words win: work a follow-up asked for breaks no line above.", followUps),
		"End your final message with ## Verdict, then on its own line pass, fail or blocked (blocked when you "+
			"couldn't run or see what you needed), then what you ran and saw.",
	)
}
