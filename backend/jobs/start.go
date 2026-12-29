package jobs

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// Job kinds.
const (
	KindCode     = "code"
	KindExplore  = "explore"
	KindResearch = "research"
)

// Access is what a bot may do with jobs: its Coding and whether its Web is on.
type Access struct {
	Coding string
	Web    bool
}

// Bar is the switch of a bot that keeps it from a job of some kind.
type Bar int

// The switches a Bar names: none, Web off for research, Coding off for explore and code, and Coding
// set to explore for code.
const (
	BarNone Bar = iota
	BarWeb
	BarCoding
	BarExploreOnly
)

// Barred is the switch that keeps a bot with this access from a job of this kind, BarNone when it
// may. Each place that refuses a job words it for its own reader.
func (a Access) Barred(kind string) Bar {
	switch {
	case kind == KindResearch:
		if !a.Web {
			return BarWeb
		}
	case a.Coding == api.CodingOff:
		return BarCoding
	case kind == KindCode && a.Coding != api.CodingCode:
		return BarExploreOnly
	}
	return BarNone
}

// Brief is what the bot hands a job, as the start tool's input.
type Brief struct {
	Goal           string   `json:"goal"`
	Repo           string   `json:"repo"` // a known repo's name, or a full path; none for research
	Kind           string   `json:"kind"`
	Ref            string   `json:"ref,omitempty"`
	PathsForbidden []string `json:"paths_forbidden,omitempty"`
	DoneWhen       []string `json:"done_when,omitempty"`
	Check          []string `json:"check,omitempty"`
	Limits         *Limits  `json:"limits,omitempty"`
}

// Limits stop a job after this many minutes or dollars; zero is no limit.
type Limits struct {
	Minutes float64 `json:"minutes,omitempty"`
	USD     float64 `json:"usd,omitempty"`
}

// ParseBrief reads the start tool's input. The error is in words for the model.
func ParseBrief(input json.RawMessage) (Brief, error) {
	var b Brief
	if err := json.Unmarshal(input, &b); err != nil {
		return b, fmt.Errorf("the input is not a brief: %w", err)
	}
	switch {
	case b.Kind == KindResearch && strings.TrimSpace(b.Goal) == "":
		return b, errors.New("goal is required")
	case b.Kind != KindResearch && (strings.TrimSpace(b.Goal) == "" || strings.TrimSpace(b.Repo) == ""):
		return b, errors.New("goal and repo are required")
	case b.Kind != KindCode && b.Kind != KindExplore && b.Kind != KindResearch:
		return b, fmt.Errorf("kind must be %s, %s or %s", KindCode, KindExplore, KindResearch)
	}
	return b, nil
}

// Start is the bot's start of a job. access is what the bot may do and owner the ids of the owner's
// messages the run holds. It returns the job's id at once, the job queued or running; a start the
// run made already returns that job. lands is told where a code job leaves its work.
func (r *Runner) Start(ctx context.Context, bot int64, access Access, owner []int64,
	b Brief, lands *Landings) protocol.CallToolResult {
	repo, why, err := r.check(ctx, access, owner, b)
	if err != nil || why != "" {
		return r.refused(why, err)
	}
	j, fresh, why, err := r.begin(ctx, bot, owner, b, repo)
	if err != nil || why != "" {
		return r.refused(why, err)
	}
	lands.add(j)
	if !fresh {
		return text(fmt.Sprintf("Job %s was already started from this message (%s); no new job.", j.ID, j.State))
	}
	waiting := ""
	if j.State == store.JobQueued {
		waiting = fmt.Sprintf(" (%s; it starts when one ends)", busy(j.Kind))
	}
	if j.Kind == KindResearch {
		return text(fmt.Sprintf("Job %s is %s%s. It searches and reads the web and changes nothing. "+
			"When it ends you are woken: read its report with jobs and answer the owner from it, "+
			"with its sources.", j.ID, j.State, waiting))
	}
	if j.Kind == KindExplore {
		return text(fmt.Sprintf("Job %s is %s in %s (%s)%s. It only reads the repo and changes nothing. "+
			"When it ends you are woken: read its report with jobs and answer the owner from it.",
			j.ID, j.State, repo.Name, repo.Path, waiting))
	}
	return text(fmt.Sprintf("Job %s is %s in %s (%s)%s. It works in its own branch and never pushes: "+
		"Reef pushes the branch and opens a draft pull request once the verifier passes it. "+
		"Read its progress with jobs.", j.ID, j.State, repo.Name, repo.Path, waiting))
}

// Click is the owner's click on a job card: it starts the job the bot proposed, from the owner's
// messages the run held, in the repo at path (none for a research job). result says how it went; ok
// is false when no job came of it, as when the bot's switches now forbid its kind. Two clicks on one
// card make one job.
func (r *Runner) Click(ctx context.Context, bot int64, owner []int64, brief json.RawMessage,
	path string) (result string, ok bool) {
	said := func(why string, err error) (string, bool) {
		if err != nil {
			r.log.Warn("job not started", "bot", bot, "err", err)
			why = "the job could not be started"
		}
		return why, false
	}
	b, err := ParseBrief(brief)
	if err != nil {
		return said(err.Error(), nil)
	}
	if why, err := r.allowed(ctx, bot, b.Kind); err != nil || why != "" {
		return said(why, err)
	}
	var repo store.Repo
	if b.Kind != KindResearch {
		var why string
		if repo, why, err = r.resolve(ctx, path); err != nil || why != "" {
			return said(why, err)
		}
	}
	j, _, why, err := r.begin(ctx, bot, owner, b, repo)
	if err != nil || why != "" {
		return said(why, err)
	}
	in := ""
	if repo.Name != "" {
		in = " in " + repo.Name
	}
	return fmt.Sprintf("job %s is %s%s", j.ID, j.State, in), true
}

// StartedID is the id of the job a Click's result names, "" for any other text.
func StartedID(result string) string {
	var id string
	if _, err := fmt.Sscanf(result, "job %s is", &id); err != nil {
		return ""
	}
	return id
}

func (r *Runner) refused(why string, err error) protocol.CallToolResult {
	if err != nil {
		return r.failed("start the job", err)
	}
	return fail(why)
}

// begin makes the job of this brief in repo, a code job for a worktree of its own that it gets when
// it starts, an explore job in the folder itself and a research job in none (repo is empty), and
// starts it when a slot is free. A research brief with no minutes gets 15 and with no dollars the
// research limit in Settings. fresh is false when the owner's messages, kind, repo and goal made a
// job already: that is returned and nothing starts. why says what the model is told when it can't
// be made.
func (r *Runner) begin(ctx context.Context, bot int64, owner []int64, b Brief, repo store.Repo) (j store.Job,
	fresh bool, why string, err error) {
	key := startKey(owner, b.Kind, repo.Path, b.Goal)
	if j, found, err := r.st.JobByKey(ctx, key); found || err != nil {
		return j, false, "", err
	}
	base := ""
	if b.Kind != KindResearch {
		ref := b.Ref
		if ref == "" || b.Kind == KindExplore {
			ref = "HEAD"
		}
		if strings.HasPrefix(ref, "-") {
			return j, false, fmt.Sprintf("can't use ref %s in %s: not a ref", ref, repo.Path), nil
		}
		base, err = git(ctx, repo.Path, "rev-parse", "--verify", ref+"^{commit}")
		if ctx.Err() != nil {
			return j, false, "", ctx.Err()
		}
		if err != nil {
			return j, false, fmt.Sprintf("can't use ref %s in %s: %v", ref, repo.Path, err), nil
		}
	}
	if b.Kind == KindCode {
		// A job's commit rewrites the repo's one reftable list, so no sandbox rule can keep it off the other branches.
		if format, _ := git(ctx, repo.Path, "rev-parse", "--show-ref-format"); strings.TrimSpace(format) == "reftable" {
			return j, false, fmt.Sprintf("can't start a code job in %s: its refs are in reftable format, "+
				"which a job's sandbox can't keep safe from the job", repo.Path), nil
		}
	}
	if b.Kind == KindResearch {
		set, err := r.st.CodingSettings(ctx)
		if err != nil {
			return j, false, "", err
		}
		limits := cmp.Or(b.Limits, &Limits{})
		b.Limits = &Limits{Minutes: cmp.Or(limits.Minutes, 15), USD: cmp.Or(limits.USD, set.ResearchUSD)}
	}
	id, err := newID()
	if err != nil {
		return j, false, "", err
	}
	branch := "" // an explore or research job has no branch; a code job's is made with its worktree, when it starts
	if b.Kind == KindCode {
		branch = "reef/" + id
	}
	// Taken now, so nothing the job writes to git's config can redirect the push. A repo with no origin gives "".
	remote := ""
	if b.Kind == KindCode {
		remote, _ = git(ctx, repo.Path, "remote", "get-url", "--push", "origin")
	}
	brief, err := json.Marshal(b)
	r.mu.Lock()
	gone := r.gone[bot]
	if err == nil && !gone {
		err = r.st.AddJob(ctx, store.NewJob{ID: id, Key: key, Bot: bot, Kind: b.Kind, Brief: string(brief),
			Repo: repo.Path, RepoName: repo.Name, Branch: branch, Base: strings.TrimSpace(base),
			Remote: strings.TrimSpace(remote)})
	}
	r.mu.Unlock()
	if err != nil || gone {
		if gone {
			return j, false, "This bot is being deleted.", nil
		}
		return j, false, "", err
	}
	r.pump()
	r.mu.Lock()
	r.update(bot)
	r.mu.Unlock()
	j, _, err = r.st.Job(ctx, bot, id)
	return j, true, "", err
}

// Check says why the bot's start can't go, "" when it can, and which repo it names. It saves
// nothing: a repo named by its path is saved when the job starts.
func (r *Runner) Check(ctx context.Context, access Access, owner []int64, b Brief) (repo store.Repo,
	why string, err error) {
	return r.check(ctx, access, owner, b)
}

func (r *Runner) check(ctx context.Context, access Access, owner []int64, b Brief) (store.Repo, string,
	error) {
	if len(owner) == 0 {
		return store.Repo{}, "Can't start a job: this run has no message from the owner. Propose it in " +
			"your message; if the owner says yes, that message starts the next run and you can do it then.", nil
	}
	switch access.Barred(b.Kind) {
	case BarWeb:
		return store.Repo{}, "This bot can't start research jobs: its Web switch is off. Tell the owner " +
			"they can turn Web on in its Profile.", nil
	case BarCoding:
		return store.Repo{}, "This bot can start research jobs only. Tell the owner it can start explore " +
			"or code jobs once its Coding is set in its Profile.", nil
	case BarExploreOnly:
		return store.Repo{}, "This bot can start explore jobs only, not code jobs. Tell the owner it can " +
			"start code jobs once its Coding is set to Code and explore in its Profile.", nil
	}
	if b.Kind == KindResearch {
		return store.Repo{}, "", nil
	}
	return r.resolve(ctx, b.Repo)
}

// resolve finds the repo a brief names: a known repo by its folder's name, or a full path to a git
// repo. why is what the model is told when it can't be used.
func (r *Runner) resolve(ctx context.Context, name string) (repo store.Repo, why string, err error) {
	name = strings.TrimSpace(name)
	known, err := r.st.Repos(ctx)
	if err != nil {
		return store.Repo{}, "", err
	}
	if !filepath.IsAbs(name) {
		repo, why = named(known, name)
		return repo, why, nil
	}
	path, err := filepath.EvalSymlinks(name)
	if err != nil {
		return store.Repo{}, fmt.Sprintf("%s is not a folder on this Mac. Ask the owner for the repo's "+
			"full path.", name), nil
	}
	top, err := git(ctx, path, "rev-parse", "--show-toplevel")
	if ctx.Err() != nil {
		return store.Repo{}, "", ctx.Err()
	}
	if err == nil {
		top, err = filepath.EvalSymlinks(strings.TrimSpace(top))
	}
	if err != nil || top != path {
		return store.Repo{}, fmt.Sprintf("%s is not the top folder of a git repository. Ask the owner "+
			"for the repo's full path.", path), nil
	}
	return store.Repo{Name: filepath.Base(path), Path: path}, "", nil
}

// named picks the one repo called name among known, or says why not.
func named(known []store.Repo, name string) (repo store.Repo, why string) {
	same := slices.DeleteFunc(slices.Clone(known), func(k store.Repo) bool { return k.Name != name })
	switch {
	case len(same) == 1:
		return same[0], ""
	case len(same) > 1:
		paths := make([]string, len(same))
		for i, s := range same {
			paths[i] = s.Path
		}
		return store.Repo{}, fmt.Sprintf("Two repos are named %s (%s). Use the full path of the one you "+
			"mean.", name, strings.Join(paths, ", "))
	case len(known) == 0:
		return store.Repo{}, fmt.Sprintf("There is no repo named %s: none is known yet. Ask the owner for "+
			"the repo's full path; don't use another repo.", name)
	}
	return store.Repo{}, fmt.Sprintf("There is no repo named %s. Known repos: %s. Ask the owner which one, "+
		"or for the full path of a new one; don't use another repo.", name,
		repoNames(known))
}

// repoNames is the names of repos in one line, sorted, each once.
func repoNames(repos []store.Repo) string {
	names := make([]string, len(repos))
	for i, k := range repos {
		names[i] = k.Name
	}
	slices.Sort(names)
	return strings.Join(slices.Compact(names), ", ")
}

// startKey is what a retried run makes again: the owner's messages it held, the kind, the repo and the
// goal, its spaces aside.
func startKey(owner []int64, kind, repo, goal string) string {
	ids := slices.Clone(owner)
	slices.Sort(ids)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, ",") + "\n" + kind + "\n" + repo + "\n" +
		strings.Join(strings.Fields(goal), " ")))
	return hex.EncodeToString(sum[:])
}

// newID is "j" and six hex digits.
func newID() (string, error) {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make job id: %w", err)
	}
	return "j" + hex.EncodeToString(b), nil
}

// worktree is the folder of the job's worktree: beside the home, not in it, as the sandbox makes the
// home unreadable.
func (r *Runner) worktree(id string) string { return filepath.Join(r.home+"-worktrees", id) }

// files is the folder a code or explore job leaves its files for the owner in: beside the worktrees,
// so it is outside the home, which the sandbox makes unreadable, and outside the repo, so a file in
// it is never committed with the branch.
func (r *Runner) files(id string) string { return filepath.Join(r.home+"-worktrees", id+"-artifacts") }

// scratch is the empty folder a research job works in, in the home's jobs folder.
func (r *Runner) scratch(id string) string { return filepath.Join(r.home, "jobs", id) }

// holdsWorktree is true while the job's worktree folder is there.
func (r *Runner) holdsWorktree(id string) bool {
	_, err := os.Stat(r.worktree(id))
	return err == nil
}
