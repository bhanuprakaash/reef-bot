// Package run turns each bot's pending events into runs and runs into outbox rows, and streams each
// bot's chat to watchers. One worker per bot; the store is the record, this package holds only what is
// live (the run in progress and its reply so far).
package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"reefbot/engine"
	"reefbot/store"
)

var (
	// ErrInvalid is returned by Send for an empty id or text.
	ErrInvalid = errors.New("id and text are required")
	// ErrNoBot is returned for a bot id that doesn't exist.
	ErrNoBot = errors.New("no such bot")

	// errStopped is the cause of a run the owner stopped; its text is the events' error.
	errStopped = errors.New("stopped")
)

// Worker runs every bot's events.
type Worker struct {
	store  *store.Store
	engine engine.Config
	log    *slog.Logger
	bots   map[int64]*bot // fixed by New; read without a lock
}

// bot is one bot's live state. mu guards every field below it.
type bot struct {
	store.Bot
	wake chan struct{} // cap 1: a pending event may be waiting

	mu      sync.Mutex
	runID   int64                   // the run in progress, 0 when none
	stop    context.CancelCauseFunc // cancels it
	draft   string                  // its reply so far
	status  string                  // its status sentence: the latest tool call's, "" before any
	version int64                   // bumped after every store change; watchers re-read on change
	subs    map[chan struct{}]struct{}
}

// New loads the bots. The store has already recovered runs a previous reefd left open.
func New(ctx context.Context, st *store.Store, eng engine.Config, log *slog.Logger) (*Worker, error) {
	bots, err := st.Bots(ctx)
	if err != nil {
		return nil, err
	}
	wk := &Worker{store: st, engine: eng, log: log, bots: make(map[int64]*bot, len(bots))}
	for _, b := range bots {
		// Woken once at start, so events left pending by a previous reefd run.
		wake := make(chan struct{}, 1)
		wake <- struct{}{}
		wk.bots[b.ID] = &bot{Bot: b, wake: wake, subs: map[chan struct{}]struct{}{}}
	}
	return wk, nil
}

// Run works every bot's events until ctx is done, then waits for runs in progress to stop.
// A run cut off this way stays open in the store, so the next start runs it again.
// A store write that fails ends Run with that error: reefd exits and the next Open recovers the run,
// instead of the bot sitting behind a run that never ends.
func (wk *Worker) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	for _, b := range wk.bots {
		wg.Go(func() {
			if err := wk.work(ctx, b); err != nil {
				cancel(fmt.Errorf("bot %d: %w", b.ID, err))
			}
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// Send stores the owner's message and wakes the bot's worker. The same id twice is one message.
func (wk *Worker) Send(ctx context.Context, botID int64, id, text string) error {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(text) == "" {
		return ErrInvalid
	}
	b, ok := wk.bots[botID]
	if !ok {
		return ErrNoBot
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
	b, ok := wk.bots[botID]
	if !ok {
		return ErrNoBot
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
		c, err := wk.store.Claim(ctx, b.ID)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if c.RunID == 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-b.wake:
				continue
			}
		}
		if err := wk.run(ctx, b, c); err != nil {
			return err
		}
	}
}

// run does one claimed run and ends it in the store: committed with the reply, or failed with why
// ('stopped' for Stop). When ctx (reefd) is done and the owner didn't stop the run, it writes
// nothing and leaves the run open. The error is a failed store write.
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
	res, err := engine.Run(runCtx, wk.engine, engine.Spec{
		Prompt: prompt, SystemPrompt: b.Persona, Model: b.Model, Effort: b.Effort,
	}, func(u engine.Update) { b.update(c.RunID, u) })

	write := context.WithoutCancel(ctx)
	switch {
	case errors.Is(context.Cause(runCtx), errStopped):
		return nil // Stop already ended it in the store
	case ctx.Err() != nil:
		return nil // quit: the next start recovers and retries it
	case err != nil:
		wk.log.Warn("run failed", "bot", b.ID, "run", c.RunID, "err", err)
		err = wk.store.Fail(write, c.RunID, err.Error())
	default:
		err = wk.store.Commit(write, c.RunID, prompt, res.Reply,
			store.Meta{CostUSD: res.CostUSD, Duration: res.Duration, Turns: res.Turns})
	}
	if errors.Is(err, store.ErrRunEnded) {
		return nil // a Stop landed after the engine finished: the stop stands
	}
	return err
}

// started records the run in progress and tells watchers.
func (b *bot) started(runID int64, stop context.CancelCauseFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runID, b.stop, b.draft, b.status = runID, stop, "", ""
	b.version++
	b.notify()
}

// ended clears the run in progress and tells watchers.
func (b *bot) ended() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runID, b.stop, b.draft, b.status = 0, nil, "", ""
	b.version++
	b.notify()
}

// changed tells watchers the store changed.
func (b *bot) changed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.version++
	b.notify()
}

// update adds text to the reply so far (no version bump: watchers send only the new part), or sets
// the status sentence for a tool call (version++: watchers get a snapshot).
func (b *bot) update(runID int64, u engine.Update) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.runID != runID {
		return
	}
	if u.Text != "" {
		b.draft += u.Text
	}
	if u.Tool != "" {
		b.status = sentence(u.Tool, u.ToolInput)
		b.version++
	}
	b.notify()
}

// sentence is the status line for a tool call, written by our code ("Checking #eng…"). No tool has
// one yet; each tool adds its sentence when it arrives.
func sentence(string, json.RawMessage) string {
	return "Working…"
}

// notify wakes every watcher without blocking; mu is held. A watcher already woken keeps its one
// pending wake and reads the latest state when it gets to it, so nothing is dropped or queued.
func (b *bot) notify() {
	for ch := range b.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
