// Package run keeps each bot live and turns its pending events into runs. It owns the live bots
// (one goroutine each, started on create and stopped on delete; inside it chat runs and timer runs
// each go one at a time, side by side), the run loop (an engine slot, claim, engine, then
// commit, fail, or defer with a retry wait), Stop, the live state (chat run in progress, status
// sentence, versions) and the streams that read it. compose.go is the one file that knows the
// features: a run's tools, the gate on each tool call and its dispatch to the package that owns the
// tool. Other packages reach a bot by storing an event and waking it, not by adding code here: HTTP
// is server's, prompt text and sessions are prompt's, and tools are their own packages. The store is
// the record; this package holds only what is live.
package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/cards"
	"reefbot/claude"
	"reefbot/connections"
	"reefbot/engine"
	"reefbot/jobs"
	"reefbot/memory"
	"reefbot/prompt"
	"reefbot/skills"
	"reefbot/store"
	"reefbot/timers"
)

var (
	// ErrInvalid is returned for a request that can't be done as asked; the error says why.
	ErrInvalid = errors.New("invalid request")
	// ErrNoBot is returned for a bot id that doesn't exist.
	ErrNoBot = store.ErrNoBot
	// ErrNoCard is returned for a card id that is not the bot's.
	ErrNoCard = store.ErrNoCard
	// ErrNoTimer is returned for a timer id that is not the bot's.
	ErrNoTimer = store.ErrNoTimer
	// ErrFollowupOver is returned by a cancel of a follow-up whose run ended, or that was cancelled.
	ErrFollowupOver = store.ErrFollowupOver
	// ErrNoSkill is returned for a skill name that is not the bot's.
	ErrNoSkill = skills.ErrNoSkill
	// ErrNoRepo is returned for a repo id that doesn't exist.
	ErrNoRepo = store.ErrNoRepo
	// ErrNoJob is returned for a job id that is not the bot's.
	ErrNoJob = jobs.ErrNoJob
	// ErrNoArtifact is returned for an artifact, or a version of one, that the bot doesn't have.
	ErrNoArtifact = artifacts.ErrNoArtifact
	// ErrOwnerSet is returned by FirstRun once the owner's name is set.
	ErrOwnerSet = store.ErrOwnerSet

	// errStopped is the cause of a run the owner stopped; its text is the events' error.
	errStopped = errors.New("stopped")
	// errTooLong is the cause of a run that went past its time limit; its text is the error's.
	errTooLong = errors.New("took too long")
	// errDeleted is the cause of a bot's goroutine and run cancelled by its deletion.
	errDeleted = errors.New("deleted")

	_models  = []string{"sonnet", "opus", "haiku"}
	_efforts = []string{"low", "medium", "high"}
	_codings = []string{api.CodingOff, api.CodingExplore, api.CodingCode}

	_serverErrors = []string{"server_error", "overloaded"}
	// _noInternet is in claude's text for an API it never reached. A dropped connection or a timeout
	// may be the servers' own fault, so neither is here.
	_noInternet = regexp.MustCompile(
		`\((ENOTFOUND|EAI_AGAIN|ECONNREFUSED|ENETUNREACH|ENETDOWN|EHOSTUNREACH|EHOSTDOWN|FailedToOpenSocket)\)$|` +
			`^API Error: Unable to connect to API\. Check your internet connection$`)
)

const (
	_rateLimit = "rate_limit"
	// _poll is how often every bot's due timers are fired, and the longest a run's loop waits for an
	// event that waits before it looks at the clock again.
	_poll = 10 * time.Second
	// _longWait is how long a message may wait for its run before the run is told when it was sent.
	_longWait = 5 * time.Minute
	// _resetFallback is the wait for a rate limit with no reset time in the future.
	_resetFallback = 60 * time.Second
	// _spread is how long after a rate limit resets that the waiting timer runs start, at random, so
	// they don't all hit the limit again together.
	_spread      = 5 * time.Second
	_outageLine  = "Claude's servers kept failing; try again later."
	_chatLimit   = 10 * time.Minute
	_offlineLine = "there was no internet; it runs again at its next time."
	// _lostAsleep is claude's text for a connection that the Mac's sleep dropped. Only a follow-up
	// waits for the internet on it: a routine that woke late would give up, though the internet is
	// fine.
	_lostAsleep = "Connection lost while your computer was asleep"
)

// Worker runs every bot's events.
type Worker struct {
	store  *store.Store
	engine engine.Config
	waits  []time.Duration
	limit  time.Duration // how long a timer run may work; a chat or Send run gets at most _chatLimit
	memory *memory.Memory
	skills *skills.Skills
	art    *artifacts.Artifacts
	jobs   *jobs.Runner
	conn   *connections.Connections
	claude *claude.Checker
	log    *slog.Logger
	pool   pool // every run, and every Send, holds one of its engine slots while its engine lives
	limits limits

	mu   sync.Mutex // guards bots, ctx and worked
	bots map[int64]*bot
	// worked are the connections a run has seen working since a reply last said that their sign-in was
	// lost. It is not stored: a sign-in lost while Reef was off is only in <known>.
	worked map[string]bool
	ctx    context.Context // Run's, nil until it starts and again once it is done
	abort  context.CancelCauseFunc
	wg     sync.WaitGroup // every bot's goroutine

	listMu      sync.Mutex // guards listVersion and listSubs
	listVersion int64      // bumped after every change in any bot, and in the set of bots
	listSubs    map[chan struct{}]struct{}
}

// bot is one bot's live state. mu guards every field below it.
type bot struct {
	id        int64
	wk        *Worker
	chatWake  chan struct{} // cap 1: an owner message may be waiting
	timerWake chan struct{} // cap 1: a timer event may be waiting
	gone      chan struct{} // closed when the bot is deleted, which ends its watchers

	sends sync.WaitGroup // Send clicks in progress; added to under Worker.mu while the bot is live

	// Set when its goroutine starts, under Worker.mu.
	ctx    context.Context // the goroutine's; a Send click runs in it
	cancel context.CancelCauseFunc
	done   chan struct{} // closed when the goroutine has returned

	mu      sync.Mutex
	runID   int64                             // the chat run in progress, 0 when none
	stops   map[int64]context.CancelCauseFunc // cancels each open run, a timer run too
	status  string                            // the chat run's status sentence: the latest tool call's
	queued  bool                              // the chat loop waits for an engine slot
	version int64                             // bumped after every store change; watchers re-read
	subs    map[chan struct{}]struct{}
}

// New loads the bots. The store has already recovered runs a previous reefd left open; New ends the
// cards it left answered as unsure. A run that ends in a server error runs again after each of
// waits, then fails; see end for a timer run with no internet. A run still working limit (a chat run
// at most _chatLimit) after the engine's first message, or with no message in engine.StartLimit, is
// ended; the wait for an engine slot is no part of that. home is where GitHub's sign-in is kept. ck
// says whether a run may start claude at all.
func New(ctx context.Context, st *store.Store, eng engine.Config, waits []time.Duration,
	limit time.Duration, home string, mem *memory.Memory, sk *skills.Skills, art *artifacts.Artifacts,
	jr *jobs.Runner, ck *claude.Checker, log *slog.Logger) (*Worker, error) {
	if err := cards.Recover(ctx, st); err != nil {
		return nil, err
	}
	bots, err := st.Bots(ctx)
	if err != nil {
		return nil, err
	}
	wk := &Worker{
		store: st, engine: eng, waits: waits, limit: limit, memory: mem, skills: sk, art: art, jobs: jr,
		conn: connections.New(home, log), claude: ck, log: log,
		bots:     make(map[int64]*bot, len(bots)),
		worked:   map[string]bool{},
		listSubs: map[chan struct{}]struct{}{},
	}
	for _, b := range bots {
		if err := wk.ensureTidy(ctx, b.ID); err != nil {
			wk.log.Warn("tidy timer not added", "bot", b.ID, "err", err)
		}
		wk.bots[b.ID] = newBot(wk, b.ID)
	}
	wk.retireGone(home, bots)
	wk.removeStaleLocks(home)
	// Before any bot or job runs: no verifier is working yet, so a checkout of one, even of a job
	// interrupted in its verifier, is a leftover.
	if err := jr.RemoveStrays(ctx); err != nil {
		wk.log.Warn("folders of gone jobs not removed", "err", err)
	}
	return wk, nil
}

// Run works every bot's events, those made while it runs too, and its jobs, until ctx is
// done, then waits for runs and jobs in progress to stop. A run or job cut off this way stays open
// in the store, so the next start runs it again. A store write that fails ends Run with that error:
// reefd exits and the next Open recovers the run, instead of the bot sitting behind a run that never
// ends.
func (wk *Worker) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// Before a bot can claim a fire put back by the restart: a slot that passed meanwhile takes its place.
	if err := wk.fireAll(ctx); err != nil {
		cancel(err)
	}
	wk.mu.Lock()
	wk.ctx, wk.abort = ctx, cancel
	for _, b := range wk.bots {
		wk.start(b)
	}
	wk.wg.Go(func() {
		if err := wk.jobs.Run(ctx, wk.wakeBot, wk.jobsChanged); err != nil {
			cancel(fmt.Errorf("jobs: %w", err))
		}
	})
	wk.wg.Go(func() { wk.fireDue(ctx, cancel) })
	wk.mu.Unlock()

	<-ctx.Done()
	// From here no bot's goroutine is added, so Wait doesn't race an Add.
	wk.mu.Lock()
	wk.ctx = nil
	wk.mu.Unlock()
	wk.wg.Wait()
	wk.conn.Close()
	if err := context.Cause(ctx); !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// fireAll fires every live bot's due timers.
func (wk *Worker) fireAll(ctx context.Context) error {
	wk.mu.Lock()
	bots := slices.Collect(maps.Values(wk.bots))
	wk.mu.Unlock()
	for _, b := range bots {
		if err := wk.fire(ctx, b); err != nil {
			return fmt.Errorf("fire timers of bot %d: %w", b.id, err)
		}
	}
	return nil
}

// fireDue fires every live bot's due timers at once and then every _poll, by the wall clock, so a
// clock that jumped fires what is due. It is no part of a bot's loops: a run in progress or waiting
// for an engine slot never delays it. A store write that fails ends Run.
func (wk *Worker) fireDue(ctx context.Context, abort context.CancelCauseFunc) {
	tick := time.NewTicker(_poll)
	defer tick.Stop()
	for {
		if err := wk.fireAll(ctx); err != nil {
			if ctx.Err() == nil {
				abort(err)
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// SignInGitHub starts GitHub's device sign-in and returns the connection as signing-in.
func (wk *Worker) SignInGitHub(ctx context.Context) (api.Connection, error) {
	return wk.conn.SignInGitHub(ctx)
}

// SignOutGitHub deletes GitHub's token; bots keep their switch.
func (wk *Worker) SignOutGitHub() error { return wk.conn.SignOutGitHub() }

// SignInSlack starts Slack's browser sign-in, which comes back to host, reefd's own address, with
// the owner's Slack app (connections.Connections.SignInSlack).
func (wk *Worker) SignInSlack(host, clientID string) (api.Connection, error) {
	return wk.conn.SignInSlack(host, clientID)
}

// CompleteSlack finishes the sign-in Slack sent the browser back for.
func (wk *Worker) CompleteSlack(ctx context.Context, state, code, denied string) error {
	return wk.conn.CompleteSlack(ctx, state, code, denied)
}

// SignOutSlack deletes Slack's token.
func (wk *Worker) SignOutSlack() error { return wk.conn.SignOutSlack() }

// wakeBot wakes the bot's runs: a job of it ended and left an event, or its model changed.
func (wk *Worker) wakeBot(id int64) {
	if b, err := wk.bot(id); err == nil {
		b.nudge()
	}
}

// jobsChanged tells the bot's watchers that one of its jobs was made, started or stopped.
func (wk *Worker) jobsChanged(id int64) {
	if b, err := wk.bot(id); err == nil {
		b.changed()
	}
}

// CreateBot validates and stores a new bot and starts working it. ErrInvalid when the name is
// blank or the model or effort is not in the lists.
func (wk *Worker) CreateBot(ctx context.Context, req api.CreateBot) (store.Bot, error) {
	req = withDefaults(req)
	var noTimezone *string // a new bot gets this Mac's
	if err := validate(&req.Name, &req.Model, &req.Effort, noTimezone); err != nil {
		return store.Bot{}, err
	}
	greeting := ""
	if strings.TrimSpace(req.Persona) == "" {
		greeting = Greeting(req.Name)
	}
	b, err := wk.store.CreateBot(ctx, store.NewBot(req), greeting)
	if err != nil {
		return store.Bot{}, botNameError(err)
	}
	if err := wk.ensureTidy(ctx, b.ID); err != nil {
		wk.log.Warn("tidy timer not added", "bot", b.ID, "err", err)
	}
	nb := newBot(wk, b.ID)
	wk.mu.Lock()
	defer wk.mu.Unlock()
	wk.bots[b.ID] = nb
	if wk.ctx != nil {
		wk.start(nb)
	}
	wk.listChanged()
	return b, nil
}

// withDefaults fills what a new bot starts with when the request leaves it empty.
func withDefaults(req api.CreateBot) api.CreateBot {
	if req.Model == "" {
		req.Model = "sonnet"
	}
	if req.Effort == "" {
		req.Effort = "medium"
	}
	if req.Look == "" {
		req.Look = "jellyfish"
	}
	if req.Colour == "" {
		req.Colour = "orange"
	}
	return req
}

// UpdateBot validates and applies the patch. ErrInvalid as for CreateBot, also for a connection
// Reef doesn't know; ErrNoBot for no such bot. A run in progress keeps the settings it started
// with; the next one uses the new ones.
func (wk *Worker) UpdateBot(ctx context.Context, id int64, req api.UpdateBot) (store.Bot, error) {
	if err := validate(req.Name, req.Model, req.Effort, req.Timezone); err != nil {
		return store.Bot{}, err
	}
	if req.Coding != nil && !slices.Contains(_codings, *req.Coding) {
		return store.Bot{}, fmt.Errorf("%w: coding %q is not one of %v", ErrInvalid, *req.Coding, _codings)
	}
	if req.Connections != nil {
		names, err := validConnections(*req.Connections)
		if err != nil {
			return store.Bot{}, err
		}
		req.Connections = &names
	}
	b, err := wk.store.UpdateBot(ctx, id, store.BotPatch(req), time.Now(), timers.Reslot)
	if err == nil {
		wk.listChanged()
		if req.Model != nil {
			wk.wakeBot(id) // the limit that held its runs may be the old model's
		}
	}
	if errors.Is(err, store.ErrPinned) {
		return b, ownerError(fmt.Sprintf("You can pin up to %d bots. Unpin one first.", api.MostPinned))
	}
	return b, botNameError(err)
}

func botNameError(err error) error {
	if errors.Is(err, store.ErrBotName) {
		return ownerError("Another bot has that name. Choose another name.")
	}
	return err
}

// DeleteBot stops and removes the bot. A delete that fails leaves the bot working again with
// nothing moved; once the bot is gone, folder moves and job removals that fail are only logged.
func (wk *Worker) DeleteBot(ctx context.Context, id int64) error {
	b, err := wk.halt(id)
	if err != nil {
		return err
	}
	defer wk.jobs.Released(id)
	js, err := wk.jobs.StopBot(ctx, id)
	if err == nil {
		err = wk.store.DeleteBot(context.WithoutCancel(ctx), id)
	}
	if err != nil {
		wk.resume(b)
		return err
	}
	close(b.gone)
	wk.listChanged()
	wk.retire(id)
	if err := wk.jobs.RemoveFiles(context.WithoutCancel(ctx), js); err != nil {
		wk.log.Warn("remove deleted bot's worktrees and logs", "bot", id, "err", err)
	}
	return nil
}

func (wk *Worker) retire(id int64) {
	if err := wk.memory.Retire(id, time.Now()); err != nil {
		wk.log.Warn("retire deleted bot's memory", "bot", id, "err", err)
	}
	if err := wk.skills.Retire(id, time.Now()); err != nil {
		wk.log.Warn("retire deleted bot's skills", "bot", id, "err", err)
	}
	if err := wk.art.Retire(id, time.Now()); err != nil {
		wk.log.Warn("retire deleted bot's artifacts", "bot", id, "err", err)
	}
}

func (wk *Worker) retireGone(home string, live []store.Bot) {
	dirs, err := os.ReadDir(filepath.Join(home, "bots"))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			wk.log.Warn("look for deleted bots' folders", "err", err)
		}
		return
	}
	for _, d := range dirs {
		id, err := strconv.ParseInt(d.Name(), 10, 64)
		if err == nil && !slices.ContainsFunc(live, func(b store.Bot) bool { return b.ID == id }) {
			wk.retire(id)
		}
	}
}

// removeStaleLocks removes the index.lock a killed git left in each bot's artifacts repo: reefd's lock
// on the home means no git of ours is running, so any lock found at start is stale.
func (wk *Worker) removeStaleLocks(home string) {
	locks, _ := filepath.Glob(filepath.Join(home, "bots", "*", "artifacts", ".git", "index.lock"))
	for _, lock := range locks {
		if err := os.Remove(lock); err != nil {
			wk.log.Warn("stale artifacts lock not removed", "lock", lock, "err", err)
		}
	}
}

// FirstRun sets the owner's name, trimmed, and returns the bot a fresh home starts with. ErrInvalid
// for a blank name, ErrOwnerSet once the name is set, ErrNoBot, with the name not set, when there is
// no bot.
func (wk *Worker) FirstRun(ctx context.Context, owner string) (store.Bot, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return store.Bot{}, errNoOwnerName
	}
	return wk.store.FirstRun(context.WithoutCancel(ctx), owner)
}

// halt takes the bot out of the live set and stops its goroutine and the Send clicks in progress,
// waiting until no engine or claude of it is left. ErrNoBot when it isn't live.
func (wk *Worker) halt(id int64) (*bot, error) {
	wk.mu.Lock()
	b, ok := wk.bots[id]
	if !ok {
		wk.mu.Unlock()
		return nil, ErrNoBot
	}
	delete(wk.bots, id)
	cancel, done := b.cancel, b.done
	wk.mu.Unlock()
	if cancel != nil {
		cancel(errDeleted)
		<-done
		b.sends.Wait()
	}
	return b, nil
}

// resume puts a halted bot back to work.
func (wk *Worker) resume(b *bot) {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	wk.bots[b.id] = b
	if wk.ctx != nil {
		wk.start(b)
	}
}

// Send stores the owner's message and wakes the bot's worker. The same id twice is one message.
func (wk *Worker) Send(ctx context.Context, botID int64, m api.SendRequest) error {
	if strings.TrimSpace(m.ID) == "" || strings.TrimSpace(m.Text) == "" {
		return fmt.Errorf("%w: id and text are required", ErrInvalid)
	}
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	if err := wk.store.AddAnswer(ctx, botID, m.ID, m.Text, m.Question); err != nil {
		return err
	}
	b.nudge()
	return nil
}

// Stop stops the bot's run if runID is still in progress; otherwise it does nothing. The run is
// ended in the store before the engine is told, so a crash while the engine stops can't bring the
// stopped message back.
func (wk *Worker) Stop(ctx context.Context, botID, runID int64) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	stop, ok := b.stops[runID]
	if !ok {
		return nil
	}
	// Recorded even if reefd starts quitting meanwhile: a Stop that was answered must stick.
	timer := runID != b.runID // only the chat run is the one in progress
	switch err := wk.stopped(context.WithoutCancel(ctx), runID, timer); {
	case errors.Is(err, store.ErrRunEnded):
		return nil // it ended on its own first
	case err != nil:
		return err
	}
	// No version bump here: the run's own end bumps once no engine or claude is left. The bot's other
	// run may bump first, and a watcher then reads the stop already.
	stop(errStopped)
	return nil
}

// work runs the bot's chat runs and its timer runs side by side until ctx is done: each kind goes
// one at a time, so an owner message never waits for this bot's timer run. Both wait for an engine
// slot, a chat run ahead of any timer run. It returns once both have. A failed store write in
// one stops the other, leaving its run open for the next start.
func (wk *Worker) work(ctx context.Context, b *bot) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var errs [2]error
	for i, kind := range []string{store.KindChat, store.KindTimer} {
		wg.Go(func() {
			if errs[i] = wk.claimLoop(ctx, b, kind); errs[i] != nil {
				cancel()
			}
		})
	}
	wg.Wait()
	return errors.Join(errs[:]...)
}

// claimLoop claims and runs the bot's events of one kind, one run at a time, until ctx is done.
// Messages sent during a chat run are claimed together by the next one; fireDue makes the timer
// events. A loop takes its engine slot before it claims, so waiting for one counts toward no time
// limit, no start time and no try. A loop with nothing to claim holds an engine slot for the length
// of the claim: the store can't say first whether an event is ready.
func (wk *Worker) claimLoop(ctx context.Context, b *bot, kind string) error {
	wake := b.chatWake
	queued := func() { b.setQueued(true) }
	if kind == store.KindTimer {
		wake, queued = b.timerWake, nil
	}
	for {
		release, err := wk.pool.acquire(ctx, kind == store.KindTimer, queued)
		if err != nil {
			return nil // ctx is done
		}
		c, err := wk.claim(ctx, b.id, kind)
		if kind == store.KindChat {
			b.setQueued(false) // after the claim, so no watcher reads a claimed message as still pending
		}
		if ctx.Err() != nil {
			release()
			return nil
		}
		if err != nil {
			release()
			return err
		}
		if c.RunID == 0 {
			release()
			if !b.idle(ctx, c.Next, wake) {
				return nil
			}
			continue
		}
		err = wk.run(ctx, b, c)
		release() // the engine and claude are gone once run returns
		if err != nil {
			return err
		}
	}
}

// claim is the store's Claim, but while a limit holds the bot's model it claims no timer event and Next
// is when the limit ends.
func (wk *Worker) claim(ctx context.Context, botID int64, kind string) (store.Claim, error) {
	if kind == store.KindTimer {
		held, err := wk.limitEnds(ctx, botID)
		if err != nil {
			return store.Claim{}, err
		}
		if !held.IsZero() {
			return store.Claim{Next: held.Add(rand.N(_spread))}, nil
		}
	}
	return wk.store.Claim(ctx, botID, kind)
}

// run does one claimed run and ends it in the store: committed with the reply, failed with why
// ('stopped' for Stop), or deferred (see end). When reefd's ctx is done and the owner didn't stop
// the run, it writes nothing and leaves the run open. A run cut off by the bot's deletion is
// deferred at once. The error is a failed store write.
func (wk *Worker) run(ctx context.Context, b *bot, c store.Claim) error {
	runCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	limit := wk.limit
	if c.Timer == nil {
		limit = min(limit, _chatLimit)
	}
	first, release := limited(stop, limit)
	defer release()
	b.started(c.RunID, c.Timer == nil, stop)
	defer b.ended(c.RunID) // after the store write below, so watchers see the run end and its outcome together

	why := _offlineLine
	if c.Timer == nil || !c.Timer.Offline || !tooLate(c.Timer, time.Now()) {
		why = wk.claude.Blocked(runCtx)
	}
	if why != "" {
		return wk.finish(ctx, runCtx, b, c, errors.New(why), nil)
	}
	if tidying(c) {
		return wk.finish(ctx, runCtx, b, c, wk.tidy(runCtx, b, c, first), func(ctx context.Context) error {
			return wk.store.CommitTimer(ctx, c.RunID, "", nil, store.Wrote{}, store.Meta{})
		})
	}
	var pl prompt.Plan
	var res engine.Result
	var known, seen string
	var outside store.Reads // what the session has read from outside
	names := map[string]string{}
	events, err := wk.said(ctx, b, c)
	var tools toolset
	if err == nil {
		tools, err = wk.tools(runCtx, c)
	}
	if err == nil {
		known, seen, err = wk.known(runCtx, c, tools.slackURL, tools.statuses)
		known += tools.blocks
	}
	if err == nil {
		pl, err = prompt.Build(runCtx, wk.store, wk.memory, b.id, c, events, known, seen,
			tools.described, time.Now())
		outside = pl.Outside
	}
	if err == nil {
		var note string
		note, err = wk.skipped(runCtx, c)
		pl.Prompt += note
	}
	if err == nil {
		spec := wk.spec(runCtx, b, c, pl, tools, &outside, names)
		spec.Message = first
		online := sync.OnceFunc(func() { wk.backOnline(ctx, b, c) })
		answered := sync.OnceFunc(func() { wk.answered(ctx, c) })
		res, err = engine.Run(runCtx, wk.engineFor(c), spec,
			func(u engine.Update) { online(); answered(); b.update(c.RunID, u, names) })
		if err == nil {
			answered()
		}
		wk.addCost(ctx, b, c.RunID, res.CostUSD-pl.Spent)
		wk.addUsage(ctx, b, c.RunID, res, pl.Turn)
	}
	return wk.finish(ctx, runCtx, b, c, err, func(ctx context.Context) error {
		return wk.commit(ctx, c, events, res, pl, outside, tools)
	})
}

// limited ends a run with errTooLong through stop when it has sent no message in engine.StartLimit,
// or after limit from its first. first is the spec's Message; release stops the timer.
func limited(stop context.CancelCauseFunc, limit time.Duration) (first func(json.RawMessage), release func() bool) {
	t := time.AfterFunc(engine.StartLimit, func() { stop(errTooLong) })
	once := sync.OnceFunc(func() { t.Reset(limit) })
	return func(json.RawMessage) { once() }, t.Stop
}

// finish ends the run as err says, in the store: commit when err is nil, else failed, or deferred
// (see end), or left as it is when Stop or a quit already decided it.
func (wk *Worker) finish(ctx, runCtx context.Context, b *bot, c store.Claim, err error,
	commit func(context.Context) error) error {
	write := context.WithoutCancel(ctx)
	switch {
	case errors.Is(context.Cause(runCtx), errStopped):
		return nil // Stop already ended it in the store
	case errors.Is(context.Cause(ctx), errDeleted):
		// The delete may still fail, and then the bot works on with this message.
		err = wk.store.Defer(write, c.RunID,
			store.Wait{Until: time.Now(), Reason: errDeleted.Error()})
	case ctx.Err() != nil:
		return nil // quit: the next start recovers and retries it
	case err != nil:
		if errors.Is(context.Cause(runCtx), errTooLong) {
			err = errTooLong // not the "context canceled" a step before the engine returned
		}
		wk.log.Warn("run failed", "bot", b.id, "run", c.RunID, "err", err)
		err = wk.end(write, c, err)
	default:
		err = commit(write)
	}
	if errors.Is(err, store.ErrRunEnded) {
		return nil // a Stop landed after the engine finished: the stop stands
	}
	return err
}

// backOnline is told of the run's first tool call, the first sure sign that it reached Claude. A
// store error is logged, as the run's outcome matters more.
func (wk *Worker) backOnline(ctx context.Context, b *bot, c store.Claim) {
	if c.Timer == nil || !c.Timer.Offline {
		return
	}
	if err := wk.store.BackOnline(context.WithoutCancel(ctx), c.RunID); err != nil {
		wk.log.Warn("run still marked offline", "bot", b.id, "run", c.RunID, "err", err)
	}
}

// answered ends the limit on the run's model, now that Claude answered on it, and wakes what it held. A
// store error is logged, as the run's outcome matters more.
func (wk *Worker) answered(ctx context.Context, c store.Claim) {
	ended := wk.limits.answered(c.Model, c.Started)
	released, err := wk.store.EndLimit(context.WithoutCancel(ctx), c.Model, c.Started)
	if err != nil {
		wk.log.Warn("limited runs still held", "model", c.Model, "err", err)
	}
	if !ended && !released {
		return
	}
	wk.mu.Lock()
	defer wk.mu.Unlock()
	for _, b := range wk.bots {
		b.nudge()
	}
}

// limitEnds is when the limit on the bot's model ends, zero when it has none.
func (wk *Worker) limitEnds(ctx context.Context, botID int64) (time.Time, error) {
	model, err := wk.store.Model(ctx, botID)
	if err != nil {
		return time.Time{}, err
	}
	return wk.limits.until(model), nil
}

// addCost records what part of a run cost; a store error is logged, as the run's outcome matters
// more.
func (wk *Worker) addCost(ctx context.Context, b *bot, runID int64, usd float64) {
	if usd <= 0 {
		return
	}
	if err := wk.store.AddRunUSD(context.WithoutCancel(ctx), runID, usd); err != nil {
		wk.log.Warn("run's cost not stored", "bot", b.id, "run", runID, "err", err)
	}
}

// addUsage records what the run's model calls used and its place in its session; a store error is
// logged, as addCost's is. A resumed run that read nothing from the prompt cache paid for the whole
// session again: its cache was cold, or the session's start changed.
func (wk *Worker) addUsage(ctx context.Context, b *bot, runID int64, res engine.Result, turn int) {
	u := store.Usage{Input: res.Input, CacheRead: res.CacheRead, CacheCreation: res.CacheCreation,
		Output: res.Output, Turn: turn}
	if err := wk.store.AddRunUsage(context.WithoutCancel(ctx), runID, u); err != nil {
		wk.log.Warn("run's token usage not stored", "bot", b.id, "run", runID, "err", err)
	}
	if turn >= 2 && u.Input+u.CacheRead+u.CacheCreation > 0 && u.CacheRead == 0 {
		wk.log.Warn("resumed run read nothing from the prompt cache", "bot", b.id, "run", runID, "turn", turn)
	}
}

// eventsText is what the run's events say to the model: the updates, one to a line, then the
// owner's messages, a blank line between each, then the lines of the jobs that ended and of a job
// the owner just set, one to a line. A message that waited over _longWait says when it was sent, as
// [Now: …] is the run's time and "in 30 minutes" counts from the owner's. Later sessions read the line
// again in <recent_chat>, so it must stay true.
func eventsText(events []store.Event, started time.Time, loc *time.Location) string {
	var updates, messages, wakes []string
	for _, e := range events {
		switch e.Source {
		case "card":
			updates = append(updates, e.Text)
		case "job", "start":
			wakes = append(wakes, e.Text)
		default:
			if !e.Held && started.Sub(e.At) > _longWait {
				e.Text = "[Sent: " + prompt.Stamp(e.At, loc) + ". Times in it count from then]\n" + e.Text
			}
			messages = append(messages, e.Text)
		}
	}
	var parts []string
	for _, group := range []struct {
		lines []string
		sep   string
	}{{updates, "\n"}, {messages, "\n\n"}, {wakes, "\n"}} {
		if len(group.lines) > 0 {
			parts = append(parts, strings.Join(group.lines, group.sep))
		}
	}
	return strings.Join(parts, "\n\n")
}

// notice: the file is already saved, so a store error is logged, not told to the model.
func (wk *Worker) notice(ctx context.Context, b *bot, runID int64, tool, file string) {
	if err := wk.store.AddNotice(context.WithoutCancel(ctx), runID, tool, file); err != nil {
		wk.log.Warn("notice not stored", "bot", b.id, "run", runID, "err", err)
		return
	}
	b.changed()
}

func (wk *Worker) end(ctx context.Context, c store.Claim, runErr error) error {
	reason := runErr.Error()
	var apiErr *engine.APIError
	if errors.As(runErr, &apiErr) && (!tidying(c) || apiErr.Kind == _rateLimit) {
		now := time.Now()
		switch {
		case apiErr.Kind == _rateLimit:
			until := apiErr.ResetsAt
			if !until.After(now) {
				until = now.Add(_resetFallback)
			}
			wk.limits.hit(c.Model, now, until)
			wk.redraw()
			return wk.store.Defer(ctx, c.RunID,
				store.Wait{Until: until, Reason: reason, Limited: now, Model: c.Model})
		case c.Timer != nil && (_noInternet.MatchString(reason) ||
			c.Timer.Kind == api.TimerFollowup && strings.Contains(reason, _lostAsleep)):
			if !tooLate(c.Timer, now) {
				return wk.store.Defer(ctx, c.RunID,
					store.Wait{Until: now.Add(wk.waits[0]), Reason: reason, Offline: true})
			}
			reason = _offlineLine
		case slices.Contains(_serverErrors, apiErr.Kind) && c.Waits < len(wk.waits):
			return wk.store.Defer(ctx, c.RunID, store.Wait{
				Until: now.Add(wk.waits[c.Waits]), Reason: reason, ServerError: true})
		case slices.Contains(_serverErrors, apiErr.Kind):
			reason = _outageLine
		}
	}
	return wk.fail(ctx, c, reason)
}

// tooLate is whether a timer run with no internet is past waiting for it. A follow-up has no
// schedule, so it waits however long it takes.
func tooLate(f *store.Fire, now time.Time) bool {
	s, err := timers.Parse(f.Schedule)
	return err == nil && s.Late(f.Due, now)
}

// redraw tells every bot's watchers to look again: a limit holds back the routines of every bot on its
// model.
func (wk *Worker) redraw() {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	for _, b := range wk.bots {
		b.changed()
	}
}

// bot returns the bot with this id, or ErrNoBot.
func (wk *Worker) bot(id int64) (*bot, error) {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	b, ok := wk.bots[id]
	if !ok {
		return nil, ErrNoBot
	}
	return b, nil
}

// start runs the bot's goroutine, joined by wk.wg, until Run's ctx is done or the bot is deleted.
// wk.mu is held and wk.ctx is set.
func (wk *Worker) start(b *bot) {
	ctx, cancel := context.WithCancelCause(wk.ctx)
	b.ctx, b.cancel, b.done = ctx, cancel, make(chan struct{})
	wk.wg.Go(func() {
		defer close(b.done)
		defer cancel(nil)
		if err := wk.work(ctx, b); err != nil {
			wk.abort(fmt.Errorf("bot %d: %w", b.id, err))
		}
	})
}

func newBot(wk *Worker, id int64) *bot {
	return &bot{
		id: id, wk: wk, chatWake: make(chan struct{}, 1), timerWake: make(chan struct{}, 1),
		gone: make(chan struct{}), stops: map[int64]context.CancelCauseFunc{},
		subs: map[chan struct{}]struct{}{},
	}
}

// validate checks the fields that are set (not nil).
func validate(name, model, effort, timezone *string) error {
	switch {
	case name != nil && strings.TrimSpace(*name) == "":
		return ownerError("A bot needs a name.")
	case model != nil && !slices.Contains(_models, *model):
		return fmt.Errorf("%w: model %q is not one of %v", ErrInvalid, *model, _models)
	case effort != nil && !slices.Contains(_efforts, *effort):
		return fmt.Errorf("%w: effort %q is not one of %v", ErrInvalid, *effort, _efforts)
	case timezone != nil && !validZone(*timezone):
		return fmt.Errorf("%w: time zone %q is not an IANA name", ErrInvalid, *timezone)
	}
	return nil
}

// validZone is true for a zone name Go can load. LoadLocation reads "" as UTC and "Local" as this
// process's zone, neither of which names a zone.
func validZone(name string) bool {
	if name == "" || name == "Local" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// idle waits until wake fills, ctx is done, or next, the time an event that waits becomes ready. It
// looks again at least every _poll: a Go timer stops while the Mac sleeps, so only the wall clock
// says that a wait has passed.
func (b *bot) idle(ctx context.Context, next time.Time, wake <-chan struct{}) bool {
	var due <-chan time.Time
	if !next.IsZero() {
		t := time.NewTimer(min(time.Until(next), _poll))
		defer t.Stop()
		due = t.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-wake:
	case <-due:
	}
	return true
}

// started records an open run and tells watchers. A chat run is also the one in progress the chat
// shows; a timer run only makes watchers read the store again.
func (b *bot) started(runID int64, chat bool, stop context.CancelCauseFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stops[runID] = stop
	if chat {
		b.runID, b.status = runID, ""
	}
	b.bump()
}

// ended forgets the run and tells watchers.
func (b *bot) ended(runID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.stops, runID)
	if b.runID == runID {
		b.runID, b.status = 0, ""
	}
	b.bump()
}

// nudge tells watchers the store changed and wakes both kinds of run: a message or a timer event
// may be ready.
func (b *bot) nudge() {
	b.changed()
	for _, wake := range []chan struct{}{b.chatWake, b.timerWake} {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// changed tells watchers the store changed.
func (b *bot) changed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bump()
}

// setQueued records whether the chat loop waits for an engine slot. The bot list doesn't show it.
func (b *bot) setQueued(queued bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.queued == queued {
		return
	}
	b.queued = queued
	b.version++
	b.notify()
}

// update sets the status sentence for a tool call and tells watchers.
func (b *bot) update(runID int64, u engine.Update, names map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.runID != runID {
		return
	}
	b.status = sentence(u.Tool, u.ToolInput, names)
	b.version++
	b.notify()
}

// bump is a change the bot list shows too; mu is held.
func (b *bot) bump() {
	b.version++
	b.notify()
	b.wk.listChanged()
}

// notify wakes every watcher without blocking; mu is held.
func (b *bot) notify() { wake(b.subs) }

// listChanged tells the bot list's watchers.
func (wk *Worker) listChanged() {
	wk.listMu.Lock()
	defer wk.listMu.Unlock()
	wk.listVersion++
	wake(wk.listSubs)
}

// wake wakes every watcher without blocking. A watcher already woken keeps its one pending wake and
// reads the latest state when it gets to it, so nothing is dropped or queued.
func wake(subs map[chan struct{}]struct{}) {
	for ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
