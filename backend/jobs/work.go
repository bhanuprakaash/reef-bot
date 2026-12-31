package jobs

// work.go is a job's session: the engine's spec (the sandbox it runs in), what its messages say, the
// watch for stuck and limits, and how the session's end becomes the job's state.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/engine"
	"reefbot/protocol"
	"reefbot/store"
)

const (
	_reportRule = "Commit your work on the current branch; never push (Reef pushes your branch after the " +
		"verifier passes it). End your final message with a report under exactly these headings: ## Status " +
		"(one of: success, partial, blocked), ## What I did, ## Verification, ## Notes. If you need the " +
		"owner's answer to go on, set Status to blocked and put the question under Notes."
	_exploreRule = "You can't change anything: the folder is read only. Answer from what you read. End your " +
		"final message with a report under exactly these headings: ## Status (one of: success, partial, " +
		"blocked), ## Answer, ## Notes. If you need the owner's answer to go on, set Status to blocked and " +
		"put the question under Notes."
	_researchRule = "You can't change anything: you only search and read the web. Answer from what you found. " +
		"End your final message with a report under exactly these headings: ## Status (one of: success, " +
		"partial, blocked), ## Answer, ## Sources (a URL for each claim in the Answer), ## Not confirmed " +
		"(what you could not check), ## Notes. If you need the owner's answer to go on, set Status to " +
		"blocked and put the question under Notes."
)

// reportRule is what a job is told about its report and, for a code or explore job, where to leave
// files for the owner and how to make a page. A research job has no Write, so no folder.
func (r *Runner) reportRule(j store.Job) string {
	files := " Files for the owner (charts, pages, reports, spreadsheets) go in " + r.files(j.ID) +
		"; each becomes an artifact the owner can open. " +
		strings.ReplaceAll(artifacts.ViewText, "{owner}", "the owner") + " Prefer it to .html. An .html page " +
		"runs sealed with no network: put everything in the one file. For charts it may load Chart.js with " +
		`<script src="/artifact-libs/chart.umd.js">, which Reef ships.`
	switch j.Kind {
	case KindExplore:
		return _exploreRule + files
	case KindResearch:
		return _researchRule
	}
	return _reportRule + files
}

// followedUp is what a follow-up's session is told: the owner's last words and the report rule.
func (r *Runner) followedUp(j store.Job) string {
	return j.FollowUps[len(j.FollowUps)-1] + "\n\n" + r.reportRule(j)
}

// restarted is what a job is told when reefd restarted while it worked, unless recover sends a
// follow-up's words again.
func (r *Runner) restarted(j store.Job) string {
	return "The server restarted while you were working. Continue where you left off. " + r.reportRule(j)
}

// _status finds the report's Status heading and the word after it.
var _status = regexp.MustCompile(`(?m)^## Status(?:\s+(\w+))?`)

// prompt is what a job's first run is told: its brief and the report rule.
func (r *Runner) prompt(j store.Job) string {
	var b Brief
	_ = json.Unmarshal([]byte(j.Brief), &b) // stored by start
	var limits []string
	if b.Limits != nil && b.Limits.Minutes > 0 {
		limits = append(limits, fmt.Sprintf("%g minutes", b.Limits.Minutes))
	}
	if b.Limits != nil && b.Limits.USD > 0 {
		limits = append(limits, fmt.Sprintf("$%g", b.Limits.USD))
	}
	ref := b.Ref
	if ref == "" {
		ref = "HEAD"
	}
	head := "Goal: " + b.Goal
	where := fmt.Sprintf("You work in your own clone of %s on branch %s, started from %s (%s).", j.Repo, j.Branch,
		ref, j.Base[:min(12, len(j.Base))])
	switch j.Kind {
	case KindExplore:
		where = fmt.Sprintf("You read the repo folder %s as it is, uncommitted changes included. It is read only.",
			j.Repo)
	case KindResearch:
		head, where = "Question: "+b.Goal, ""
		b.PathsForbidden, b.Check = nil, nil
	}
	parts := []string{
		head,
		where,
		bullets("Do not change these paths:", b.PathsForbidden),
		bullets("Done when:", b.DoneWhen),
		bullets("Check your work with:", b.Check),
	}
	if len(limits) > 0 {
		parts = append(parts, "Limits: "+strings.Join(limits, ", ")+".")
	}
	return paragraphs(append(parts, r.reportRule(j))...)
}

// bullets is a title and a line for each item, "" when there are none.
func bullets(title string, items []string) string {
	if len(items) == 0 {
		return ""
	}
	return title + "\n- " + strings.Join(items, "\n- ")
}

// paragraphs joins the parts that aren't empty with a blank line between.
func paragraphs(parts ...string) string {
	return strings.Join(slices.DeleteFunc(slices.Clone(parts), func(p string) bool { return p == "" }), "\n\n")
}

// noReport is the report of a job that was cut off before or in its session, in our code's words. took
// is 0 for one stopped in the queue, which has no time.
func noReport(j store.Job, why string, took time.Duration) string {
	activity := j.LastActivity
	if activity == "" {
		activity = "none"
	}
	report := fmt.Sprintf("No report from the job (%s). Last activity: %s.", why, activity)
	if took > 0 {
		report += " This run took " + age(took) + "."
	}
	return report
}

func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Round(time.Minute).Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Round(time.Hour).Hours()))
	}
	return fmt.Sprintf("%dd", int((d+12*time.Hour).Hours()/24))
}

// sandbox is the sandbox every session of a job runs in: claude's own, denying reads of the home,
// the GitHub and Azure DevOps hosts and credentials, and writes to the paths in denyWrite. It also
// denies the folder where claude keeps its snapshot of the owner's shell: a command sources that
// first, and with it the owner's aliases.
func (r *Runner) sandbox(denyWrite ...string) (json.RawMessage, error) {
	owner, _ := os.UserHomeDir()
	config := filepath.Join(owner, ".claude")
	for _, kv := range r.cfg.Env {
		if v, ok := strings.CutPrefix(kv, "CLAUDE_CONFIG_DIR="); ok {
			config = v
		}
	}
	denyRead := []string{r.home, filepath.Join(config, "shell-snapshots")}
	if account, err := user.Current(); err == nil && runtime.GOOS == "darwin" {
		// A command can set HOME and still reach the login keychain, which holds gh's token, by its path.
		denyRead = append(denyRead, filepath.Join(account.HomeDir, "Library", "Keychains"))
	}
	files := map[string]any{"denyRead": denyRead}
	if len(denyWrite) > 0 {
		files["denyWrite"] = denyWrite
	}
	sandbox, err := json.Marshal(map[string]any{
		"enabled": true, "failIfUnavailable": true, "allowUnsandboxedCommands": false,
		"autoAllowBashIfSandboxed": true,
		"network": map[string]any{"deniedDomains": []string{
			"github.com", "*.github.com", "api.github.com", "*.githubusercontent.com", "ghcr.io",
			"dev.azure.com", "*.dev.azure.com", "ssh.dev.azure.com", "*.visualstudio.com"}},
		"filesystem": files,
		"credentials": map[string]any{
			"files": []map[string]string{
				{"path": owner + "/.ssh", "mode": "deny"},
				{"path": owner + "/.config/gh", "mode": "deny"},
				{"path": owner + "/.git-credentials", "mode": "deny"},
				{"path": owner + "/.azure", "mode": "deny"},
			},
			"envVars": []map[string]string{
				{"name": "GH_TOKEN", "mode": "deny"}, {"name": "GITHUB_TOKEN", "mode": "deny"},
				{"name": "GH_ENTERPRISE_TOKEN", "mode": "deny"},
				{"name": "GITHUB_PERSONAL_ACCESS_TOKEN", "mode": "deny"},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode sandbox: %w", err)
	}
	return sandbox, nil
}

// spec is the engine's spec for the job's session: its folder as the working folder, the sandbox and
// the deny rules that keep it out of reefd's home, off GitHub, out of the owner's git folder and off
// the config and hooks of its clone, and none of the bot's tools or servers; its files folder is the
// one place besides its folder it may write. A research job has no sandbox: it has no Bash.
func (r *Runner) spec(ctx context.Context, j store.Job, b Brief, model string, usd float64, words,
	resume string) (engine.Spec, error) {
	if j.Kind == KindResearch {
		return r.researchSpec(j, b, model, usd, words, resume), nil
	}
	common, err := gitDir(ctx, j.Repo)
	if err != nil {
		return engine.Spec{}, err
	}
	dir, tools := r.worktree(j.ID), []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep"}
	// The owner's git folder is denied by name too, against an allow rule of their own.
	readOnly := []string{common}
	if j.Kind == KindExplore {
		dir, tools = j.Repo, []string{"Bash", "Read", "Glob", "Grep"}
		readOnly = append(readOnly, j.Repo) // all of "/" breaks claude's own cwd file
	}
	// A rule's path is absolute only with a second slash in front.
	deny := []string{"Read(/" + r.home + "/**)"}
	if j.Kind == KindCode { // claude and git load these from the job's folder outside its sandbox
		hooks := filepath.Join(dir, ".git", "hooks")
		for _, f := range []string{filepath.Join(dir, ".git", "config"), filepath.Join(dir, ".git", "commondir"), hooks,
			filepath.Join(dir, ".claude", "settings.json"), filepath.Join(dir, ".claude", "settings.local.json")} {
			readOnly = append(readOnly, f)
			deny = append(deny, "Edit(/"+f+")")
		}
		deny = append(deny, "Edit(/"+hooks+"/**)")
	}
	sandbox, err := r.sandbox(readOnly...)
	if err != nil {
		return engine.Spec{}, err
	}
	settings, err := json.Marshal(map[string]any{
		"disableAllHooks": true, "autoMemoryEnabled": false,
		// An added directory is writable by the Write tool and, in the sandbox, by a command.
		"permissions": map[string]any{"deny": deny, "additionalDirectories": []string{r.files(j.ID)}},
	})
	if err != nil {
		return engine.Spec{}, fmt.Errorf("encode settings: %w", err)
	}
	spec := engine.Spec{
		Prompt: words, Model: model, Resume: resume, Dir: dir,
		Tools:          tools,
		SettingSources: []string{"user", "project", "local"},
		PermissionMode: "auto", PermissionPrompts: "none", Sandbox: sandbox, Settings: settings,
		Hooks: []protocol.HookMatcher{{Event: "PreToolUse", Matcher: "^(Write|Edit)$"}},
		Hook:  onlyIn(dir, r.files(j.ID)),
	}
	spec.MaxBudgetUSD = budget(b, usd)
	return spec, nil
}

// onlyIn denies a Write or Edit that lands outside dir and files, whatever the owner's own permission
// rules allow: claude runs this hook though disableAllHooks is set.
func onlyIn(dir, files string) func(protocol.HookParams) protocol.HookResult {
	deny := protocol.HookResult{HookSpecificOutput: &protocol.HookOutput{HookEventName: "PreToolUse",
		PermissionDecision: "deny", PermissionDecisionReason: "Only in your folder " + dir + " or " + files + "."}}
	return func(p protocol.HookParams) protocol.HookResult {
		var in struct {
			Input struct {
				Path string `json:"file_path"`
			} `json:"tool_input"`
		}
		if json.Unmarshal(p.Input, &in) != nil {
			return deny
		}
		path := in.Input.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		at, err := artifacts.Resolve(filepath.Clean(path))
		if err != nil {
			return deny
		}
		for _, folder := range []string{dir, files} {
			if root, err := artifacts.Resolve(folder); err == nil && strings.HasPrefix(at, root+string(filepath.Separator)) {
				return protocol.HookResult{}
			}
		}
		return deny
	}
}

// budget is the dollars a session may cost: the brief's, else usd, the Settings default for its kind.
func budget(b Brief, usd float64) float64 {
	if b.Limits == nil {
		return usd
	}
	return cmp.Or(b.Limits.USD, usd)
}

// defaultUSD is the cost limit in Settings for a session of this kind of job.
func defaultUSD(kind string, set api.CodingSettings) float64 {
	switch kind {
	case KindExplore:
		return set.ExploreUSD
	case KindResearch:
		return set.ResearchUSD
	}
	return set.CodeUSD
}

// researchSpec is the spec of a research job: only WebSearch and WebFetch, allowed by rule so nothing
// asks, no settings files, in its empty folder.
func (r *Runner) researchSpec(j store.Job, b Brief, model string, usd float64, words, resume string) engine.Spec {
	spec := engine.Spec{
		Prompt: words, Model: model, Resume: resume, Dir: r.scratch(j.ID),
		Tools:          []string{"WebSearch", "WebFetch"},
		PermissionMode: "default", PermissionPrompts: "none",
		Settings: json.RawMessage(`{"disableAllHooks":true,"autoMemoryEnabled":false,` +
			`"permissions":{"allow":["WebSearch","WebFetch"]}}`),
	}
	spec.MaxBudgetUSD = budget(b, usd)
	return spec
}

// work runs a run of the job and ends the job as it ended, unless it was stopped (Stop wrote
// that) or reefd is quitting (the job stays running for the next start to resume). A job its bot's
// switches no longer allow before its session ends failed with why, running nothing; after it, the
// job is verified as usual and not pushed. A code job gets its clone as it leaves the queue, and its
// branch comes into the owner's repo however its session ends, short of a quit. Commits kept back
// from an earlier run come in before a follow-up's session, or it would find them missing. One that was past its
// session when reefd stopped runs only the rest: the verifier, or the push.
func (r *Runner) work(ctx context.Context, j store.Job, s *session, words, resume string) {
	write := context.WithoutCancel(ctx)
	folder := r.jobFiles(j) // made for each session, emptied and removed at its end
	defer func() {
		stopped := errors.Is(context.Cause(ctx), errStopped)
		if r.ctx.Err() != nil && !stopped { // a quit leaves the files for the session that resumes
			return
		}
		if err := r.sweep(write, j, folder, stopped); err != nil {
			r.broke(err)
		}
	}()
	end, sha := kept(j)
	// fail ends a job that can't go on. Past its session it keeps what the run has and says where the
	// work is.
	fail := func(why string) {
		r.logLine(j.ID, why)
		if j.Phase == "" {
			r.finish(write, j, store.JobEnd{State: store.JobFailed, Error: why, Report: why})
			return
		}
		where := "The work is on " + j.Branch + ", not checked."
		if j.Phase == store.PhasePushing {
			where = "Its push was cut off; the work is on " + j.Branch + "."
		}
		end.State, end.Error = store.JobFailed, strings.TrimSuffix(why, ".")+". "+where
		r.finish(write, j, end)
	}
	if j.Phase != store.PhasePushing { // a push runs no claude
		if why := r.blocked(write); why != "" { // claude is too old or missing: no engine starts
			fail(why)
			return
		}
	}
	// The bot's switches may have changed since the job was queued or since reefd stopped. Past its
	// session they stop only the push, which asks again.
	if j.Phase == "" {
		if why, err := r.allowed(write, j.Bot, j.Kind); err != nil {
			r.broke(err)
			return
		} else if why != "" {
			fail(why)
			return
		}
	}
	var b Brief
	_ = json.Unmarshal([]byte(j.Brief), &b) // stored by start
	set, err := r.st.CodingSettings(write)
	if err != nil {
		r.broke(err)
		return
	}
	if j.Phase == "" { // past its session the job did its work already, on the model it has
		if err := r.st.SetJobModel(write, j.ID, set.JobModel); err != nil {
			r.broke(err)
			return
		}
	}
	if j.Kind == KindCode && j.Phase == "" { // past its session the job needs no folder
		why := ""
		if j.Session == "" {
			if err := clone(write, j.Repo, r.worktree(j.ID), j.Branch, j.Base); err != nil {
				why = fmt.Sprintf("can't make a copy of %s: %v", j.Repo, err)
			}
		} else if fi, err := os.Lstat(filepath.Join(r.worktree(j.ID), ".git")); err != nil || !fi.IsDir() {
			// A folder an older Reef made, or one the job broke.
			why = "the job's folder has no repo of its own, so it can't go on. Start a new job."
		} else if j.RunNo > 1 {
			if err := bring(write, j.Repo, r.worktree(j.ID), j.Branch); err != nil {
				r.logLine(j.ID, err.Error()) // the bring after the session decides
			}
		}
		if why != "" {
			fail(why)
			return
		}
	}
	spec, err := r.spec(write, j, b, set.JobModel, defaultUSD(j.Kind, set), words, resume)
	if err != nil {
		fail(err.Error())
		return
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		fail(err.Error())
		return
	}

	var alive pulse
	alive.wait()
	var subtype string
	spec.Message = func(raw json.RawMessage) {
		alive.beat()
		if err := r.st.JobBeat(write, j.ID); err != nil {
			r.broke(err)
		}
		if st := r.read(write, j.Bot, j.ID, raw); st != "" {
			subtype = st
		}
	}
	watched, stopWatch := context.WithCancel(ctx)
	watching := make(chan struct{})
	go func() {
		r.watch(watched, s, b, &alive)
		close(watching)
	}()
	defer func() {
		stopWatch()
		<-watching
	}()

	if j.Phase == "" {
		res, err := engine.Run(ctx, r.cfg, spec, func(engine.Update) {})
		if r.ctx.Err() != nil {
			return
		}
		var lost error // why the job's commits did not reach the owner's repo
		if j.Kind == KindCode {
			if lost = bring(write, j.Repo, r.worktree(j.ID), j.Branch); lost != nil {
				r.logLine(j.ID, lost.Error())
			}
		}
		if errors.Is(err, errStopped) {
			return
		}
		end = r.end(write, j, s, b, res, err, subtype)
		if lost != nil && end.State == store.JobDone {
			end.State, end.Error = store.JobFailed, lost.Error()
		}
	}
	if end.State == store.JobDone && j.Kind == KindCode {
		if sha == "" {
			if err := r.st.SetJobPhase(write, j.ID, store.PhaseVerifying, end, ""); err != nil {
				r.broke(err)
				return
			}
			r.update(j.Bot)
			end, sha = r.verified(ctx, j, b, set.JobModel, set.VerifierModel, set.VerifierUSD, &alive, end)
		}
		if end.State == store.JobDone { // the work is verified: neither stuck time nor a limit cuts the push
			stopWatch()
			<-watching
		}
		if cause := context.Cause(ctx); ctx.Err() != nil {
			if errors.Is(cause, errStopped) || r.ctx.Err() != nil {
				return
			}
			// Stuck or limited while verifying: the session's report stands, the check's findings don't.
			state, why := r.cut(b, cause, "")
			end = store.JobEnd{State: state, Report: end.Report,
				Error: "the check of its work was cut off (" + why + ")", USD: end.USD}
		} else if end.State == store.JobDone {
			if err := r.st.SetJobPhase(write, j.ID, store.PhasePushing, end, sha); err != nil {
				r.broke(err)
				return
			}
			r.update(j.Bot)
			end.USD = 0 // the phase kept it
			why, err := r.allowed(write, j.Bot, j.Kind)
			switch {
			case err != nil:
				r.broke(err)
				return
			case why != "": // such as Coding turned off since the job started
				how := "not pushed"
				if j.Phase == store.PhasePushing { // reefd may have died after git pushed or the PR opened
					how = "the push was cut off and not tried again"
				}
				end.Push = fmt.Sprintf("%s: %s; the work is on %s", how, why, j.Branch)
			default:
				end.Push, end.PR = r.push(ctx, j, b, end, sha)
				if errors.Is(context.Cause(ctx), errStopped) || r.ctx.Err() != nil {
					return
				}
			}
		}
	}
	if end.State == "" { // end could not read the job, and Run is ending for it
		return
	}
	r.finish(write, j, end)
}

// kept is the end a run reached before reefd stopped, and the sha the verifier passed, as the job's
// phase left them in the store: the session's report from verifying on, the verifier's findings and
// sha from pushing on. Both are zero in the session.
func kept(j store.Job) (end store.JobEnd, sha string) {
	switch j.Phase {
	case store.PhaseVerifying:
		return store.JobEnd{State: store.JobDone, Report: j.Report}, ""
	case store.PhasePushing:
		return store.JobEnd{State: store.JobDone, Report: j.Report, Verdict: j.Verdict, Checks: j.Checks,
			Verifier: j.Verifier}, j.VerifiedSHA
	}
	return store.JobEnd{}, ""
}

// answered is whether a job's end holds the report it wrote: done, or failed on its own word
// (partial), not on an error, a missing report or a limit.
func answered(end store.JobEnd) bool {
	return end.State == store.JobDone || end.State == store.JobFailed && end.Error == ""
}

// _kept is the file in a job's folder that lists, a name a line, the artifacts already made from it.
const _kept = ".kept"

// keep makes artifacts of what the job made for the owner, moving each regular file directly in
// its folder (a dotfile is skipped), a research job's report being one that it writes there first
// when the job answered (see answered). A name the bot already has is updated in place, a new version
// in its History; files stop at the bot's artifact budget. The names added or updated are
// end.Artifacts, those of a session that was cut off before it ended included, and the names whose
// commit failed are end.Uncommitted. What is left is moved to not-saved (see leave). The report gains
// a line for the artifacts, for each file left out and for what was moved, which is what the bot
// tells the owner from.
func (r *Runner) keep(j store.Job, end store.JobEnd) store.JobEnd {
	from, left := r.jobFiles(j), []string(nil)
	if b, err := os.ReadFile(filepath.Join(from, _kept)); err == nil {
		end.Artifacts = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
	if name := reportName(Goal(j)); j.Kind == KindResearch && answered(end) && len(end.Artifacts) == 0 {
		err := os.MkdirAll(from, 0o700)
		if err == nil {
			err = os.WriteFile(filepath.Join(from, name), []byte(end.Report), 0o600)
		}
		if err != nil {
			r.log.Warn("job report not kept", "job", j.ID, "err", err)
			left = append(left, "Not saved: "+name+".")
		}
	}
	entries, _ := entriesOf(from) // leave reports an error
	var budget int64
	have := map[string]int64{} // each artifact's size, by lowercase name: the volume treats case-only names as one file
	if len(entries) > 0 {
		var err error
		budget, err = r.st.ArtifactBudget(context.Background())
		if err != nil {
			r.log.Warn("artifact budget not read", "job", j.ID, "err", err)
			budget = store.DefaultArtifactBudget
		}
		list, err := r.art.List(j.Bot)
		if err != nil {
			r.log.Warn("artifacts not listed", "job", j.ID, "err", err)
		}
		for _, a := range list {
			have[strings.ToLower(a.Name)] = a.Size
		}
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		added, note, uncommitted := r.move(j, filepath.Join(from, e.Name()), have, budget)
		if added != "" && !slices.Contains(end.Artifacts, added) { // a crash after .kept left it listed
			end.Artifacts = append(end.Artifacts, added)
		}
		if uncommitted != "" {
			end.Uncommitted = append(end.Uncommitted, uncommitted)
		}
		if note != "" {
			left = append(left, note)
		}
	}
	lines := left
	if len(end.Artifacts) > 0 {
		lines = append([]string{"Artifacts added or updated: " + strings.Join(end.Artifacts, ", ") + "."}, left...)
	}
	moved, _ := r.leave(j, from) // the session's sweep tries a failed move again, and keeps the folder
	end.Report = paragraphs(end.Report, strings.Join(append(lines, moved...), "\n"))
	return end
}

// move makes the file at path an artifact, or updates the one of its name, and, once it is committed,
// removes it and lists it in _kept, so a session that ends again after a crash adds nothing twice (the
// same bytes make no commit). added is the artifact's name; note says why the file was left or isn't in
// History; uncommitted is the artifact's name when git failed after the file was copied: the copy stays
// and the job's file is removed, as it is not in _kept. The file is skipped when the bot's artifacts,
// by size in have, would pass budget. It is opened without following a link or
// waiting on a pipe and must be a regular file with no other link: the folder is the job's to write, so a
// link in it could carry in a file from outside.
func (r *Runner) move(j store.Job, path string, have map[string]int64, budget int64) (added, note, uncommitted string) {
	name := filepath.Base(path)
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", "Not saved: " + name + ".", ""
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", "Not saved: " + name + ".", ""
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || uint64(st.Nlink) != 1 {
		return "", "Not saved: " + name + ".", ""
	}
	if info.Size() > artifacts.MaxFile {
		return "", "Skipped " + name + ": over 25 MB.", ""
	}
	used := info.Size() - have[strings.ToLower(artifacts.SafeName(name))] // an update counts only what it adds
	for _, size := range have {
		used += size
	}
	if used > budget {
		return "", "Skipped " + name + ": artifacts full.", ""
	}
	added, err = r.art.Add(j.Bot, j.ID, name, f)
	switch {
	case errors.Is(err, artifacts.ErrTooBig):
		return "", "Skipped " + name + ": over 25 MB.", ""
	case errors.Is(err, artifacts.ErrNotCommitted):
		r.log.Warn("job file not committed", "job", j.ID, "file", name, "err", err)
		have[strings.ToLower(added)] = info.Size()
		_ = os.Remove(path)
		return "", "Not in History: " + added + " is in artifacts, but its commit failed.", added
	case err != nil:
		r.log.Warn("job file not kept", "job", j.ID, "file", name, "err", err)
		return "", "Not saved: " + name + ".", ""
	}
	have[strings.ToLower(added)] = info.Size()
	if k, err := os.OpenFile(filepath.Join(filepath.Dir(path), _kept), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		_, _ = k.WriteString(added + "\n")
		_ = k.Close()
	}
	_ = os.Remove(path)
	return added, "", ""
}

// reportName is the file name of a research report: its question's words, lowercase, joined by
// dashes, cut to 60 characters.
func reportName(question string) string {
	words := strings.FieldsFunc(strings.ToLower(question), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	name := []rune(strings.Join(words, "-"))
	return cmp.Or(strings.TrimSuffix(string(name[:min(60, len(name))]), "-"), "report") + ".md"
}

// finish stores how the job ended and wakes its bot.
func (r *Runner) finish(write context.Context, j store.Job, end store.JobEnd) {
	owner, err := r.st.OwnerName(write)
	if err != nil {
		r.broke(err)
		return
	}
	end = r.keep(j, end)
	applied, err := r.st.EndJob(write, j.ID, end, wakeLine(owner, j.ID, end.State))
	switch {
	case err != nil:
		r.broke(err)
	case applied:
		r.wake(j.Bot)
	case len(end.Artifacts) > 0 || len(end.Uncommitted) > 0: // stopped meanwhile: only the chat has news
		r.update(j.Bot)
	}
}

// pulse is a session's sign of life. Both clocks count from a message: the stuck time from the
// latest one, the minutes limit from the first, so claude's cold start uses up neither.
type pulse struct {
	first atomic.Int64 // when the first message came, unix nanoseconds; 0 before it
	last  atomic.Int64 // when the latest message came, or when the wait for one began
	heard atomic.Bool  // whether a message has come since the wait began
}

// wait starts the wait for a message: the session, or the verifier's, is starting.
func (p *pulse) wait() {
	p.last.Store(time.Now().UnixNano())
	p.heard.Store(false)
}

func (p *pulse) beat() {
	now := time.Now().UnixNano()
	p.first.CompareAndSwap(0, now)
	p.last.Store(now)
	p.heard.Store(true)
}

// overdue is why the session must stop at now, nil when it needn't: no message for the stuck time,
// none in engine.StartLimit since the wait began, or the minutes limit passed since the first.
func (r *Runner) overdue(p *pulse, b Brief, now time.Time) error {
	since := now.Sub(time.Unix(0, p.last.Load()))
	switch {
	case !p.heard.Load() && since > engine.StartLimit:
		return errNoStart
	case p.heard.Load() && since > r.stuck:
		return errStuck
	case b.Limits != nil && b.Limits.Minutes > 0 && p.first.Load() != 0 &&
		now.Sub(time.Unix(0, p.first.Load())) > time.Duration(b.Limits.Minutes*float64(time.Minute)):
		return errLimited
	}
	return nil
}

// watch stops the session when overdue says so.
func (r *Runner) watch(ctx context.Context, s *session, b Brief, p *pulse) {
	t := time.NewTicker(max(10*time.Millisecond, min(time.Second, r.stuck/4)))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.overdue(p, b, time.Now()); err != nil {
				s.cancel(err)
			}
		}
	}
}

// message is the part of an SDK message the runner reads.
type message struct {
	Type      string   `json:"type"`
	Subtype   string   `json:"subtype"`
	SessionID string   `json:"session_id"`
	Model     string   `json:"model"`
	Mode      string   `json:"permissionMode"`
	Tools     []string `json:"tools"`
	USD       float64  `json:"total_cost_usd"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is a content block of a message: a tool call, or the result of one.
type block struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// parse reads an SDK message and its content blocks; ok is false when it isn't a message.
func parse(raw json.RawMessage) (m message, blocks []block, ok bool) {
	if json.Unmarshal(raw, &m) != nil {
		return m, nil, false
	}
	_ = json.Unmarshal(m.Message.Content, &blocks) // a user message's content may be a string
	return m, blocks, true
}

// read records what an SDK message of the session says: its id, the tool calls and their results in
// the log, the latest call as the job's last activity, and the cost. It returns the subtype of a
// result message, "" for any other.
func (r *Runner) read(ctx context.Context, bot int64, id string, raw json.RawMessage) (subtype string) {
	m, blocks, ok := parse(raw)
	if !ok {
		return ""
	}
	stored := func(err error) {
		if err != nil {
			r.broke(err)
		}
	}
	switch {
	case m.Type == "system" && m.Subtype == "init":
		r.logLine(id, fmt.Sprintf("init model=%s mode=%s tools=%s", m.Model, m.Mode, strings.Join(m.Tools, ",")))
	case m.Type == "assistant":
		// Not from init: claude writes a session it can resume only a moment after it.
		stored(r.st.SetJobSession(ctx, id, m.SessionID))
		for _, b := range blocks {
			if b.Type == "tool_use" {
				arg := short(argument(b.Input), 100)
				line := b.Name + " " + arg
				activity := line
				switch b.Name {
				case "WebSearch":
					activity = `Searching the web for "` + arg + `"…`
				case "WebFetch":
					activity = "Reading " + arg
				}
				stored(r.st.SetJobActivity(ctx, id, activity))
				r.update(bot)
				r.logLine(id, line)
			}
		}
	case m.Type == "user":
		for _, b := range blocks {
			if b.Type == "tool_result" {
				r.logLine(id, "  -> "+short(resultText(b.Content), 200))
			}
		}
	case m.Type == "result":
		stored(r.st.SetJobUSD(ctx, id, m.USD))
		return m.Subtype
	}
	return ""
}

// argument is what a tool call acted on: its command, file, pattern, path, query or URL, else its input.
func argument(input json.RawMessage) string {
	var in struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		Pattern  string `json:"pattern"`
		Path     string `json:"path"`
		Query    string `json:"query"`
		URL      string `json:"url"`
	}
	_ = json.Unmarshal(input, &in)
	for _, s := range []string{in.Command, in.FilePath, in.Pattern, in.Path, in.Query, in.URL} {
		if s != "" {
			return s
		}
	}
	return string(input)
}

// resultText is a tool result's text, whether the SDK gave it as a string or as blocks.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &blocks)
	var b strings.Builder
	for _, x := range blocks {
		b.WriteString(x.Text)
	}
	return b.String()
}

// short is s on one line, cut to n characters.
func short(s string, n int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	return string(runes[:min(n, len(runes))])
}

// end is how the session ended, as the job's state and report.
func (r *Runner) end(ctx context.Context, j store.Job, s *session, b Brief, res engine.Result, err error,
	subtype string) store.JobEnd {
	now, ok, e := r.st.Job(ctx, j.Bot, j.ID)
	if e != nil || !ok {
		r.broke(errors.Join(e, errors.New("job not found")))
		return store.JobEnd{}
	}
	none := func(why string) string { return noReport(now, why, time.Since(s.started)) }
	if state, why := r.cut(b, err, subtype); state != "" {
		return store.JobEnd{State: state, Report: none(why)}
	}
	if err != nil {
		return store.JobEnd{State: store.JobFailed, Error: err.Error(), Report: none(err.Error())}
	}
	loc := _status.FindStringSubmatchIndex(res.Reply)
	if loc == nil {
		return store.JobEnd{State: store.JobFailed, Error: "no report",
			Report: none("it ended without the report headings")}
	}
	report := strings.TrimSpace(res.Reply[loc[0]:])
	word := ""
	if loc[2] >= 0 {
		word = strings.ToLower(res.Reply[loc[2]:loc[3]])
	}
	switch word {
	case "success":
		return store.JobEnd{State: store.JobDone, Report: report}
	case "blocked":
		return store.JobEnd{State: store.JobNeedsInput, Report: report}
	}
	return store.JobEnd{State: store.JobFailed, Report: report}
}

// cut is the state and the reason of a session that its time, its cost or a rate limit cut off, both
// "" for one that ended any other way.
func (r *Runner) cut(b Brief, err error, subtype string) (state, why string) {
	var apiErr *engine.APIError
	switch {
	case errors.Is(err, errStuck):
		return store.JobStuck, fmt.Sprintf("no message for %s, so it was stopped", age(r.stuck))
	case errors.Is(err, errNoStart):
		return store.JobStuck, fmt.Sprintf("it sent no message in %s, so it was stopped", age(engine.StartLimit))
	case errors.Is(err, errLimited):
		return store.JobLimited, fmt.Sprintf("its %g minute limit passed", b.Limits.Minutes)
	case subtype == "error_max_budget_usd":
		return store.JobLimited, "its cost limit was reached"
	case errors.As(err, &apiErr) && apiErr.Kind == "rate_limit":
		return store.JobLimited, "the rate limit was reached"
	}
	return "", ""
}

// wakeLine is what the bot is told of an ended job.
func wakeLine(owner, id, state string) string {
	if state == store.JobNeedsInput {
		return fmt.Sprintf("[Job %s is waiting for %s's answer. Read it with jobs before telling %s.]", id, owner, owner)
	}
	return fmt.Sprintf("[Job %s ended: %s. Read it with jobs before telling %s.]", id, state, owner)
}

// logLine adds a line to the job's log, jobs/<id>.log in the home.
func (r *Runner) logLine(id, line string) {
	f, err := os.OpenFile(filepath.Join(r.home, "jobs", id+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		r.log.Warn("job log not written", "job", id, "err", err)
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05"), line)
}
