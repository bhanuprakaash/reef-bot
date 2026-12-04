// Package run turns each bot's pending events into runs and runs into outbox rows, and streams each
// bot's chat to watchers. One worker per bot; the store is the record, this package holds only what is
// live (the run in progress and its reply so far).
package run

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/memory"
	"reefbot/protocol"
	"reefbot/store"
)

var (
	// ErrInvalid is returned for a request that can't be done as asked; the error says why.
	ErrInvalid = errors.New("invalid request")
	// ErrNoBot is returned for a bot id that doesn't exist.
	ErrNoBot = store.ErrNoBot

	// errStopped is the cause of a run the owner stopped; its text is the events' error.
	errStopped = errors.New("stopped")
	// errDeleted is the cause of a bot's goroutine and run cancelled by its deletion.
	errDeleted = errors.New("deleted")

	// _core is the core prompt: the same for every bot, with {owner} and {persona} to fill.
	//go:embed core.md
	_core string

	_models  = []string{"sonnet", "opus", "haiku"}
	_efforts = []string{"low", "medium", "high"}

	_serverErrors = []string{"server_error", "overloaded"}
)

const (
	_rateLimit = "rate_limit"
	// _resetFallback is the wait for a rate limit with no reset time in the future.
	_resetFallback = 60 * time.Second
	_outageLine    = "Claude's servers kept failing; try again later."
)

// Worker runs every bot's events.
type Worker struct {
	store  *store.Store
	engine engine.Config
	waits  []time.Duration
	memory *memory.Memory
	log    *slog.Logger

	mu    sync.Mutex // guards bots and ctx
	bots  map[int64]*bot
	ctx   context.Context // Run's, nil until it starts and again once it is done
	abort context.CancelCauseFunc
	wg    sync.WaitGroup // every bot's goroutine

	listMu      sync.Mutex // guards listVersion and listSubs
	listVersion int64      // bumped after every change in any bot, and in the set of bots
	listSubs    map[chan struct{}]struct{}
}

// bot is one bot's live state. mu guards every field below it.
type bot struct {
	id   int64
	wk   *Worker
	wake chan struct{} // cap 1: a pending event may be waiting
	gone chan struct{} // closed when the bot is deleted, which ends its watchers

	// Set when its goroutine starts, under Worker.mu.
	cancel context.CancelCauseFunc
	done   chan struct{} // closed when the goroutine has returned

	mu      sync.Mutex
	runID   int64                   // the run in progress, 0 when none
	stop    context.CancelCauseFunc // cancels it
	status  string                  // its status sentence: the latest tool call's, "" before any
	version int64                   // bumped after every store change; watchers re-read on change
	subs    map[chan struct{}]struct{}
}

// New loads the bots. The store has already recovered runs a previous reefd left open. A run that
// ends in a server error runs again after each of waits, then fails.
func New(ctx context.Context, st *store.Store, eng engine.Config, waits []time.Duration,
	mem *memory.Memory, log *slog.Logger) (*Worker, error) {
	bots, err := st.Bots(ctx)
	if err != nil {
		return nil, err
	}
	wk := &Worker{
		store: st, engine: eng, waits: waits, memory: mem, log: log,
		bots:     make(map[int64]*bot, len(bots)),
		listSubs: map[chan struct{}]struct{}{},
	}
	for _, b := range bots {
		wk.bots[b.ID] = newBot(wk, b.ID)
	}
	return wk, nil
}

// Run works every bot's events, those made while it runs too, until ctx is done, then waits for
// runs in progress to stop. A run cut off this way stays open in the store, so the next start runs
// it again. A store write that fails ends Run with that error: reefd exits and the next Open
// recovers the run, instead of the bot sitting behind a run that never ends.
func (wk *Worker) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	wk.mu.Lock()
	wk.ctx, wk.abort = ctx, cancel
	for _, b := range wk.bots {
		wk.start(b)
	}
	wk.mu.Unlock()

	<-ctx.Done()
	// From here no bot's goroutine is added, so Wait doesn't race an Add.
	wk.mu.Lock()
	wk.ctx = nil
	wk.mu.Unlock()
	wk.wg.Wait()
	if err := context.Cause(ctx); !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// CreateBot validates and stores a new bot and starts working it. ErrInvalid when the name is
// blank or the model or effort is not in the lists.
func (wk *Worker) CreateBot(ctx context.Context, req api.CreateBot) (store.Bot, error) {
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
		return store.Bot{}, err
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

// UpdateBot validates and applies the patch. ErrInvalid as for CreateBot, ErrNoBot for no such bot.
// A run in progress keeps the settings it started with; the next one uses the new ones.
func (wk *Worker) UpdateBot(ctx context.Context, id int64, req api.UpdateBot) (store.Bot, error) {
	if err := validate(req.Name, req.Model, req.Effort, req.Timezone); err != nil {
		return store.Bot{}, err
	}
	b, err := wk.store.UpdateBot(ctx, id, store.BotPatch(req))
	if err == nil {
		wk.listChanged()
	}
	return b, err
}

// DeleteBot stops the bot's run and goroutine, waiting until no engine or claude of it is left,
// moves its memory aside, then removes it and its messages. The run it stopped puts its messages
// back to pending, so a delete that fails leaves the bot working again.
func (wk *Worker) DeleteBot(ctx context.Context, id int64) error {
	wk.mu.Lock()
	b, ok := wk.bots[id]
	if !ok {
		wk.mu.Unlock()
		return ErrNoBot
	}
	delete(wk.bots, id)
	cancel, done := b.cancel, b.done
	wk.mu.Unlock()
	if cancel != nil {
		cancel(errDeleted)
		<-done
	}
	err := wk.memory.Retire(id, time.Now())
	if err == nil {
		err = wk.store.DeleteBot(context.WithoutCancel(ctx), id)
	}
	wk.mu.Lock()
	defer wk.mu.Unlock()
	if err != nil {
		wk.bots[id] = b
		if wk.ctx != nil {
			wk.start(b)
		}
		return err
	}
	close(b.gone)
	wk.listChanged()
	return nil
}

// Send stores the owner's message and wakes the bot's worker. The same id twice is one message.
func (wk *Worker) Send(ctx context.Context, botID int64, id, text string) error {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w: id and text are required", ErrInvalid)
	}
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	if err := wk.store.AddMessage(ctx, botID, id, text); err != nil {
		return err
	}
	b.changed()
	select {
	case b.wake <- struct{}{}:
	default:
	}
	return nil
}

// Stop stops the bot's run if runID is still the one in progress; otherwise it does nothing. The
// run is ended in the store before the engine is told, so a crash while the engine stops can't
// bring the stopped message back.
func (wk *Worker) Stop(ctx context.Context, botID, runID int64) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if runID == 0 || b.runID != runID {
		return nil
	}
	// Recorded even if reefd starts quitting meanwhile: a Stop that was answered must stick.
	switch err := wk.store.Fail(context.WithoutCancel(ctx), runID, errStopped.Error()); {
	case errors.Is(err, store.ErrRunEnded):
		return nil // it ended on its own first
	case err != nil:
		return err
	}
	// No version bump: watchers see the stop with the run's end, once no engine or claude is left.
	b.stop(errStopped)
	return nil
}

// work claims and runs the bot's pending events, one run at a time, until ctx is done. Messages
// sent during a run are claimed together by the next one.
func (wk *Worker) work(ctx context.Context, b *bot) error {
	for {
		c, err := wk.store.Claim(ctx, b.id)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if c.RunID == 0 {
			if !b.idle(ctx, c.Next) {
				return nil
			}
			continue
		}
		if err := wk.run(ctx, b, c); err != nil {
			return err
		}
	}
}

// run does one claimed run and ends it in the store: committed with the reply, failed with why
// ('stopped' for Stop), or deferred (see end). When reefd's ctx is done and the owner didn't stop
// the run, it writes nothing and leaves the run open. A run cut off by the bot's deletion is
// deferred at once. The error is a failed store write.
func (wk *Worker) run(ctx context.Context, b *bot, c store.Claim) error {
	runCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	b.started(c.RunID, stop)
	defer b.ended() // after the store write below, so watchers see the run end and its outcome together

	texts := make([]string, len(c.Events))
	for i, e := range c.Events {
		texts[i] = e.Text
	}
	prompt := strings.Join(texts, "\n\n")
	pl, err := wk.plan(runCtx, b.id, c, prompt, time.Now())
	var res engine.Result
	if err == nil {
		res, err = engine.Run(runCtx, wk.engine, engine.Spec{
			Prompt: pl.prompt, SystemPrompt: pl.system, Model: c.Model,
			Effort: c.Effort, Resume: pl.resume, Servers: servers(c),
			CallTool: func(p protocol.CallToolParams) protocol.CallToolResult {
				if p.Server == "setup" && p.Tool == "set_persona" {
					res, saved := wk.setPersona(context.WithoutCancel(ctx), b, p.Input)
					if saved {
						wk.notice(ctx, b, c.RunID, p.Tool, "persona")
					}
					return res
				}
				res, saved := wk.memory.Call(b.id, c.Timezone, p, pl.seen)
				if saved != "" {
					wk.notice(ctx, b, c.RunID, p.Tool, saved)
				}
				return res
			},
		}, func(u engine.Update) { b.update(c.RunID, u) })
	}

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
		wk.log.Warn("run failed", "bot", b.id, "run", c.RunID, "err", err)
		err = wk.end(write, c, err)
	default:
		err = wk.store.Commit(write, c.RunID, prompt, res.Reply,
			store.Meta{CostUSD: res.CostUSD - pl.spent, Duration: res.Duration, Turns: res.Turns},
			store.Session{ID: res.SessionID, Tokens: res.Tokens, Date: pl.date,
				Timezone: c.Timezone, Seen: pl.seen, System: pl.hash})
	}
	if errors.Is(err, store.ErrRunEnded) {
		return nil // a Stop landed after the engine finished: the stop stands
	}
	return err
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
	if errors.As(runErr, &apiErr) {
		now := time.Now()
		switch {
		case apiErr.Kind == _rateLimit:
			until := apiErr.ResetsAt
			if !until.After(now) {
				until = now.Add(_resetFallback)
			}
			return wk.store.Defer(ctx, c.RunID, store.Wait{Until: until, Reason: reason})
		case slices.Contains(_serverErrors, apiErr.Kind) && c.Waits < len(wk.waits):
			return wk.store.Defer(ctx, c.RunID, store.Wait{
				Until: now.Add(wk.waits[c.Waits]), Reason: reason, ServerError: true})
		case slices.Contains(_serverErrors, apiErr.Kind):
			reason = _outageLine
		}
	}
	return wk.store.Fail(ctx, c.RunID, reason)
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
	b.cancel, b.done = cancel, make(chan struct{})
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
		id: id, wk: wk, wake: make(chan struct{}, 1), gone: make(chan struct{}),
		subs: map[chan struct{}]struct{}{},
	}
}

// systemPrompt is the core prompt with the owner's name in every {owner}, the persona's included.
// An empty persona is setup: setup.md goes in its place.
func systemPrompt(owner, persona string) string {
	if strings.TrimSpace(persona) == "" {
		persona = _setup
	}
	fill := strings.NewReplacer("{owner}", owner).Replace
	return strings.Replace(fill(_core), "{persona}", strings.TrimSpace(fill(persona)), 1)
}

// servers are the run's tools: memory and progress, and set_persona while the persona is empty.
func servers(c store.Claim) []protocol.Server {
	s := memory.Servers()
	if strings.TrimSpace(c.Persona) == "" {
		s = append(s, setupServer(c.Owner))
	}
	return s
}

// validate checks the fields that are set (not nil).
func validate(name, model, effort, timezone *string) error {
	switch {
	case name != nil && strings.TrimSpace(*name) == "":
		return fmt.Errorf("%w: name is blank", ErrInvalid)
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

func (b *bot) idle(ctx context.Context, next time.Time) bool {
	var due <-chan time.Time
	if !next.IsZero() {
		t := time.NewTimer(time.Until(next))
		defer t.Stop()
		due = t.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-b.wake:
	case <-due:
	}
	return true
}

// started records the run in progress and tells watchers.
func (b *bot) started(runID int64, stop context.CancelCauseFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runID, b.stop, b.status = runID, stop, ""
	b.bump()
}

// ended clears the run in progress and tells watchers.
func (b *bot) ended() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runID, b.stop, b.status = 0, nil, ""
	b.bump()
}

// changed tells watchers the store changed.
func (b *bot) changed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bump()
}

// update sets the status sentence for a tool call and tells watchers.
func (b *bot) update(runID int64, u engine.Update) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.runID != runID {
		return
	}
	b.status = sentence(u.Tool, u.ToolInput)
	b.version++
	b.notify()
}

// _sentences are the mock-up's status lines, word for word, by tool name without its server.
var _sentences = map[string]string{
	"read_memory":   "Checking your notes…",
	"remember":      "Updating your notes…",
	"edit_memory":   "Updating your notes…",
	"read_progress": "Opening a saved draft…",
	"save_progress": "Saving a draft…",
	"drop_progress": "Removing a draft…",
	"set_persona":   "Saving your job…",
}

// sentence is the status line for a tool call ("server.tool"), written by our code; a tool without
// one is "Working…".
func sentence(tool string, _ json.RawMessage) string {
	_, name, _ := strings.Cut(tool, ".")
	if s, ok := _sentences[name]; ok {
		return s
	}
	return "Working…"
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
