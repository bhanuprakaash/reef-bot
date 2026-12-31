// Package jobs runs the jobs a bot starts: each is Claude Code in an engine of its own. A code job
// works in a sandbox, in a clone of its own; an explore job reads the repo's folder; a research
// job has an empty folder and no sandbox. It runs inside reefd and outside the bots' run loop;
// a job's end is an event that wakes its bot. The tools the bot has are tools.go, a job's session
// is work.go, which makes a code job's clone as the job leaves the queue (git.go), the repo it
// names is start.go, and the files of a job that no artifact takes are notsaved.go.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/engine"
	"reefbot/protocol"
	"reefbot/store"
)

// _tidyAfter is how long a job's folder, and what it left in not-saved, stay once it has ended.
const _tidyAfter = 3 * 24 * time.Hour

var (
	_jobDir    = regexp.MustCompile(`^j[0-9a-f]{6}$`)
	_verifyDir = regexp.MustCompile(`^reef-verify-(j[0-9a-f]{6})-[0-9]+$`)
)

var (
	// The causes a job's session is cancelled for.
	errStopped = errors.New("stopped")
	errStuck   = errors.New("stuck")
	errNoStart = errors.New("no first message")
	errLimited = errors.New("limited")

	// ErrNoJob is returned for a job id that is not the bot's.
	ErrNoJob = errors.New("no such job")
)

// Runner runs jobs.
type Runner struct {
	st    *store.Store
	cfg   engine.Config
	home  string
	art   *artifacts.Artifacts
	stuck time.Duration // how long a job may send no message, after its first, before it is stopped
	// blocked is why no job may start claude now, "" when one may.
	blocked func(context.Context) string
	// allowed is why a job of this kind may not start or push for this bot, from the bot's switches now,
	// "" when it may; err is a failed read.
	allowed func(ctx context.Context, bot int64, kind string) (why string, err error)
	log     *slog.Logger
	leaving sync.Mutex // held over each move of a job's files to not-saved

	mu     sync.Mutex // guards the fields below; held across a store change and the launch it goes with
	ctx    context.Context
	abort  context.CancelCauseFunc
	wake   func(bot int64)
	update func(bot int64)
	active map[string]*session
	gone   map[int64]bool // bots being deleted: no job of theirs starts or resumes
	wg     sync.WaitGroup
}

// session is a job's run in progress.
type session struct {
	cancel  context.CancelCauseFunc
	started time.Time
	done    chan struct{} // closed once the engine and claude are gone
}

// New makes a runner for the jobs in home, whose engines start as cfg says, and whose files and
// reports become artifacts in art. A job that would start or resume while blocked says why ends
// failed with that line instead, but one with only its push left, which runs no claude. No job starts
// or resumes a session that allowed refuses: a card's click is refused, and a queued one, or one
// interrupted in its session, ends failed with why. One past its session finishes and is not pushed.
func New(st *store.Store, cfg engine.Config, home string, art *artifacts.Artifacts, stuck time.Duration,
	blocked func(context.Context) string,
	allowed func(ctx context.Context, bot int64, kind string) (why string, err error),
	log *slog.Logger) *Runner {
	return &Runner{st: st, cfg: cfg, home: home, art: art, stuck: stuck, blocked: blocked, allowed: allowed, log: log,
		update: func(int64) {},
		active: map[string]*session{}, gone: map[int64]bool{}}
}

// Run resumes the jobs a reefd that stopped left running, then starts queued jobs as slots free,
// until ctx is done; it then waits for every job's engine to be gone. Jobs it cut off this way stay
// running in the store, so the next start resumes them. wake tells a bot an event is waiting, and
// update that one of its jobs was made, started or stopped, or made a tool call (the live step). A store write that fails ends Run with
// that error, so reefd exits and the next start recovers.
func (r *Runner) Run(ctx context.Context, wake, update func(bot int64)) error {
	ctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	err := os.MkdirAll(filepath.Join(r.home, "jobs"), 0o700)
	if err != nil {
		return fmt.Errorf("create jobs folder: %w", err)
	}
	r.mu.Lock()
	r.ctx, r.abort, r.wake, r.update = ctx, abort, wake, update
	err = r.recover()
	r.mu.Unlock()
	if err != nil {
		abort(err)
	}
	r.pump()
	<-ctx.Done()
	r.mu.Lock() // a launch that began before ctx ended has added to wg by now; none begins after
	cause := context.Cause(ctx)
	r.mu.Unlock()
	r.wg.Wait()
	if !errors.Is(cause, context.Canceled) {
		return cause
	}
	return nil
}

// RemoveStrays removes, before any job runs, each job and artifacts folder beside the home that
// no job row names; and each verifier checkout in the temp folder of a job this home
// has, one cut off in its verifier too. The temp folder is shared with other reefds, so a checkout
// of a job this home doesn't have is not ours to remove. A stopped job's files folder still there,
// reefd having been killed before it was swept, is swept first. Each job log no row names goes too.
func (r *Runner) RemoveStrays(ctx context.Context) error {
	dirs, err := os.ReadDir(r.home + "-worktrees")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("list worktrees: %w", err)
	}
	ids, err := r.st.JobIDs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range dirs {
		id, _ := strings.CutSuffix(d.Name(), "-artifacts")
		if !d.IsDir() || !_jobDir.MatchString(id) || slices.Contains(ids, id) {
			continue
		}
		if err := os.RemoveAll(r.worktree(d.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	logs, err := os.ReadDir(filepath.Join(r.home, "jobs"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("list job logs: %w", err))
	}
	for _, f := range logs {
		id, isLog := strings.CutSuffix(f.Name(), ".log")
		if !isLog || f.IsDir() || !_jobDir.MatchString(id) || slices.Contains(ids, id) {
			continue
		}
		if err := os.Remove(filepath.Join(r.home, "jobs", f.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	stopped, err := r.st.StoppedJobs(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, j := range stopped {
		if _, err := os.Lstat(r.jobFiles(j)); err != nil {
			continue
		}
		if err := r.sweep(ctx, j, r.jobFiles(j), true); err != nil {
			errs = append(errs, err)
		}
	}
	tmp, err := os.ReadDir(os.TempDir())
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("list temp folder: %w", err))...)
	}
	repoOf, err := r.st.RepoByJob(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, d := range tmp {
		match := _verifyDir.FindStringSubmatch(d.Name())
		if match == nil || !d.IsDir() || repoOf[match[1]] == "" {
			continue
		}
		if err := removeWorktree(ctx, repoOf[match[1]], filepath.Join(os.TempDir(), d.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// recover resumes the interrupted jobs, each in its own session, or from its prompt when it never
// got one; one that was past its session resumes at its phase, not in the session. A follow-up whose
// run made no tool call gets the owner's words again, as the session may not have saved them. mu is
// held.
func (r *Runner) recover() error {
	js, err := r.st.InterruptedJobs(r.ctx)
	if err != nil {
		return err
	}
	for _, j := range js {
		if err := r.st.RunJob(r.ctx, j.ID); err != nil {
			return err
		}
		words, resume := r.prompt(j), ""
		if j.Session != "" {
			words, resume = r.restarted(j), j.Session
			if len(j.FollowUps) > 0 && j.LastActivity == "" {
				words = r.followedUp(j)
			}
		}
		if j.Phase != "" {
			r.logLine(j.ID, "reefd restarted: interrupted while "+j.Phase)
		} else {
			r.logLine(j.ID, fmt.Sprintf("reefd restarted: interrupted, resuming %q", resume))
		}
		r.launch(j, words, resume)
	}
	return nil
}

// busy is what a queued job of this kind waits on.
func busy(kind string) string {
	if kind == KindCode {
		return fmt.Sprintf("%d code jobs are already running", api.CodeJobSlots)
	}
	return fmt.Sprintf("%d explore and research jobs are already running", api.OtherJobSlots)
}

// pump starts the queued jobs while their pool has a free slot.
func (r *Runner) pump() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.start()
}

// start is pump with mu held. A follow-up that waited resumes its session with the owner's last
// words; a new job gets its prompt.
func (r *Runner) start() {
	if r.ctx == nil || r.ctx.Err() != nil {
		return
	}
	js, err := r.st.StartQueued(r.ctx, api.CodeJobSlots, api.OtherJobSlots)
	if err != nil {
		r.broke(err)
		return
	}
	for _, j := range js {
		// reefd may have died between storing the last run's end and removing its folder: this run's end
		// would name the artifacts listed there again.
		_ = os.Remove(filepath.Join(r.jobFiles(j), _kept))
		words, resume := r.prompt(j), ""
		if j.Session != "" {
			words, resume = r.followedUp(j), j.Session
		}
		r.launch(j, words, resume)
		r.update(j.Bot)
	}
	if len(js) > 0 {
		r.moved()
	}
}

// moved redraws every bot that has a queued job, each one's place in the queue having changed. mu
// is held.
func (r *Runner) moved() {
	bots, err := r.st.QueuedBots(r.ctx)
	if err != nil {
		r.log.Warn("bots with queued jobs not listed", "err", err)
		return
	}
	for _, bot := range bots {
		r.update(bot)
	}
}

// launch starts the job's session; the store already says it is running. mu is held.
func (r *Runner) launch(j store.Job, words, resume string) {
	ctx, cancel := context.WithCancelCause(r.ctx)
	s := &session{cancel: cancel, started: time.Now(), done: make(chan struct{})}
	r.active[j.ID] = s
	r.wg.Go(func() {
		r.work(ctx, j, s, words, resume)
		cancel(nil)
		r.mu.Lock()
		delete(r.active, j.ID)
		r.mu.Unlock()
		close(s.done)
		r.pump()
	})
}

// broke ends Run for a store write that failed.
func (r *Runner) broke(err error) {
	r.log.Error("jobs: store write failed", "err", err)
	r.abort(err)
}

// FollowUp continues a job that isn't running with the owner's words, in its own session; when its
// pool is full the job waits in the queue and starts by itself. access is what the bot may do and
// owner the ids of the owner's messages the run holds; the same ids again start nothing, so a
// retried run doesn't run the job twice.
func (r *Runner) FollowUp(ctx context.Context, bot int64, access Access, owner []int64, id,
	words string) protocol.CallToolResult {
	if len(owner) == 0 {
		return fail("Can't send this to the job: this run has no message from the owner. Propose it in " +
			"your message; if the owner says yes, that message starts the next run and you can do it then.")
	}
	var open string
	if j, ok, err := r.st.Job(ctx, bot, id); err == nil && ok && j.Kind == KindCode {
		open = openIn(ctx, j.Repo, j.Branch) // before mu is held, as Stop never waits for git
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok, err := r.st.Job(ctx, bot, id)
	bar := access.Barred(j.Kind)
	switch {
	case err != nil:
		return r.failed("follow up", err)
	case !ok:
		return fail("no job " + id)
	}
	ids := slices.Sorted(slices.Values(owner))
	ran := slices.IndexFunc(j.Answered, func(answered []int64) bool { return slices.Equal(answered, ids) })
	switch {
	case ran >= 0: // a retried run asking again; each later follow-up added one to run_no
		return text(fmt.Sprintf("Job %s already ran with this message (run %d).", id,
			j.RunNo-(len(j.Answered)-1-ran)))
	case j.State == store.JobRunning:
		return fail(fmt.Sprintf("Job %s is running. Wait for it to end, or stop it first.", id))
	case j.State == store.JobQueued && j.Session != "":
		return fail(fmt.Sprintf("Job %s is waiting for a slot with the owner's last message; send more once it runs.", id))
	case j.State == store.JobQueued:
		return fail(fmt.Sprintf("Job %s hasn't started yet (queued).", id))
	case r.active[id] != nil:
		return fail(fmt.Sprintf("Job %s's last session is still ending; try again in a moment.", id))
	case bar == BarWeb:
		return fail("This bot can't work on research jobs: its Web switch is off.")
	case bar == BarCoding:
		return fail("This bot can't work on explore or code jobs: its Coding is off.")
	case bar == BarExploreOnly:
		return fail("This bot can't work on code jobs: its Coding is not set to Code.")
	case j.Session == "":
		return fail(fmt.Sprintf("Job %s has no session to continue.", id))
	case j.Kind == KindCode && !r.holdsWorktree(id):
		return fail(fmt.Sprintf("Job %s's worktree is gone (removed after its job ended), so it can't "+
			"continue. Start a new job.", id))
	case open != "":
		return fail(fmt.Sprintf("Job %s's branch %s is open in %s, so its new commits could not come in there. "+
			"Once that folder is on another branch, ask again.", id, j.Branch, open))
	case r.gone[bot]:
		return fail("This bot is being deleted.")
	case r.ctx == nil || r.ctx.Err() != nil:
		return fail("Reef is quitting; try again in a moment.")
	}
	j, err = r.st.QueueFollowUp(ctx, bot, id, words, ids)
	if err != nil {
		return r.failed("follow up", err)
	}
	r.start()
	r.update(bot)
	if r.active[id] == nil { // it waits ahead of the new jobs, so their places moved
		r.moved()
		return text(fmt.Sprintf("Job %s is queued (run %d) with your message: %s; it starts by itself when one ends.",
			id, j.RunNo, busy(j.Kind)))
	}
	return text(fmt.Sprintf("Job %s is running again (run %d) with your message.", id, j.RunNo))
}

// Stop stops a running or queued job; why says who stopped it, in the report our code gives the
// job. It stores no event and wakes nothing, and nothing later overwrites the state. j is the job as
// it was and was its state before, "" when it was neither queued nor running, which Stop leaves
// alone. ErrNoJob when the bot has none by this id.
func (r *Runner) Stop(ctx context.Context, bot int64, id, why string) (j store.Job, was string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok, err := r.st.Job(ctx, bot, id)
	switch {
	case err != nil:
		return j, "", err
	case !ok:
		return j, "", ErrNoJob
	}
	was, err = r.stop(ctx, j, why)
	if err == nil && was != "" {
		r.update(bot)
	}
	if was == store.JobQueued {
		r.moved()
	}
	return j, was, err
}

// stop stops the job if it is queued or running, giving its session the cause errStopped. was is
// its state before, "" when it was neither. mu is held.
func (r *Runner) stop(ctx context.Context, j store.Job, why string) (was string, err error) {
	s := r.active[j.ID]
	var took time.Duration
	if s != nil {
		took = time.Since(s.started)
	}
	if was, err = r.st.StopJob(ctx, j.Bot, j.ID, noReport(j, why, took), why); err == nil && s != nil && was != "" {
		s.cancel(errStopped)
	}
	return was, err
}

// StopBot stops the bot's jobs, waits for their engines to be gone and returns them, for
// RemoveFiles once the bot is deleted. Its job rows are the store's to delete with the bot.
func (r *Runner) StopBot(ctx context.Context, bot int64) ([]store.Job, error) {
	var ending []*session
	var queued bool
	r.mu.Lock()
	r.gone[bot] = true
	js, err := r.st.BotJobs(ctx, bot)
	for _, j := range js {
		s := r.active[j.ID]
		var was string
		if was, err = r.stop(ctx, j, "the bot was deleted"); err != nil {
			break
		}
		queued = queued || was == store.JobQueued
		if s != nil {
			ending = append(ending, s)
		}
	}
	if queued {
		r.moved()
	}
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, s := range ending {
		select {
		case <-s.done:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	return js, nil
}

// RemoveFiles removes the folders of the jobs StopBot returned, branches kept, and their logs.
func (r *Runner) RemoveFiles(ctx context.Context, js []store.Job) error {
	var errs []error
	for _, j := range js {
		if err := r.removeFolder(ctx, j, false); err != nil {
			errs = append(errs, err)
		}
		if err := os.Remove(filepath.Join(r.home, "jobs", j.ID+".log")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Released ends StopBot's hold on the bot, once it is deleted or its delete failed: a bot that
// stays may start jobs again.
func (r *Runner) Released(bot int64) {
	r.mu.Lock()
	delete(r.gone, bot)
	r.mu.Unlock()
}

// removeFolder removes the job's folder, its branch brought into the owner's repo first. A done job's
// is there already, and the owner may have deleted it since. keep leaves a folder whose work can't
// come in because the owner has the branch checked out or has changed it; a deleted bot has no later
// night to bring it in.
func (r *Runner) removeFolder(ctx context.Context, j store.Job, keep bool) error {
	dir := r.worktree(j.ID)
	if fi, err := os.Lstat(filepath.Join(dir, ".git")); err == nil && fi.IsDir() && j.State != store.JobDone {
		// The repo may be gone: the folder goes all the same.
		if err := bring(ctx, j.Repo, dir, j.Branch); err != nil {
			r.log.Warn("job branch not brought into its repo", "job", j.ID, "err", err)
			if keep && errors.Is(err, errKept) {
				return nil
			}
		}
	}
	return os.RemoveAll(dir)
}

// Tidy removes the folders of the bot's jobs that ended more than three days before now, and what
// they left in not-saved, branches kept. It holds mu only to choose them: each is marked active with
// one placeholder session until its removal ends, so FollowUp refuses it and StopBot waits for it,
// while Stop and starts don't wait for git.
func (r *Runner) Tidy(ctx context.Context, bot int64, now time.Time) error {
	held := &session{cancel: func(error) {}, started: now, done: make(chan struct{})}
	r.mu.Lock()
	js, err := r.st.EndedJobs(ctx, bot, now.Add(-_tidyAfter))
	if err != nil {
		r.mu.Unlock()
		return err
	}
	js = slices.DeleteFunc(js, func(j store.Job) bool {
		return r.active[j.ID] != nil || !r.holdsWorktree(j.ID) && len(r.notSavedRuns(j)) == 0
	})
	for _, j := range js {
		r.active[j.ID] = held
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		for _, j := range js {
			if r.active[j.ID] == held {
				delete(r.active, j.ID)
			}
		}
		r.mu.Unlock()
		close(held.done)
	}()
	for _, j := range js {
		for _, n := range r.notSavedRuns(j) {
			if err := os.RemoveAll(r.runFolder(j, n.Run)); err != nil {
				return err
			}
		}
		if err := r.removeFolder(ctx, j, true); err != nil {
			return err
		}
	}
	return nil
}

// failed is a store error the model is told only that the call failed for.
func (r *Runner) failed(what string, err error) protocol.CallToolResult {
	r.log.Warn("job tool failed", "tool", what, "err", err)
	return fail("Could not " + what + ": reefd could not read or write its jobs. Tell the owner.")
}
