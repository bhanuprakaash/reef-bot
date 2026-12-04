package run

import (
	"context"
	"time"

	"reefbot/api"
	"reefbot/store"
)

const (
	_history = 40
	_ping    = 15 * time.Second
)

// Frame is one SSE message. The zero Frame is a keepalive.
type Frame struct {
	Event string // api.EventSnapshot, api.EventText or api.EventBots
	Data  any    // api.Snapshot, api.Text or []api.Bot
}

// Watch sends the bot's chat to emit until ctx is done or emit fails: a snapshot first, a new
// snapshot after every change, and text frames while a reply streams. With nothing to send for
// _ping, it sends the zero Frame.
//
// Each watcher pulls the latest state when woken, so a slow one gets fewer, larger frames instead of
// a queue, and one that reconnects gets the reply so far in its first snapshot.
func (wk *Worker) Watch(ctx context.Context, botID int64, emit func(Frame) error) error {
	b, err := wk.bot(botID)
	if err != nil {
		return err
	}
	ch := make(chan struct{}, 1)
	ch <- struct{}{} // the first pass sends the snapshot
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}()

	seen := int64(-1)
	var runID int64
	sent := 0
	ping := time.NewTicker(_ping)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-b.gone:
			return nil
		case <-ping.C:
			if err := emit(Frame{}); err != nil {
				return err
			}
			continue
		case <-ch:
		}
		ping.Reset(_ping)
		b.mu.Lock()
		version, run, draft, status := b.version, b.runID, b.draft, b.status
		b.mu.Unlock()
		if version != seen {
			// version is read before the store, so a change after this read bumps it again: no gap.
			c, err := wk.store.Chat(ctx, b.id, _history)
			if err != nil {
				return err
			}
			snap := snapshot(c, run, draft, status)
			if err := emit(Frame{Event: api.EventSnapshot, Data: snap}); err != nil {
				return err
			}
			seen, runID, sent = version, run, 0
			if snap.Running != nil {
				sent = len(snap.Running.Text)
			}
			continue
		}
		if run == runID && run != 0 && len(draft) > sent {
			if err := emit(Frame{Event: api.EventText, Data: api.Text{RunID: run, Text: draft[sent:]}}); err != nil {
				return err
			}
			sent = len(draft)
		}
	}
}

// WatchBots sends the bot list to emit until ctx is done or emit fails: first, then again after any
// change in any bot or in the set of bots, as Watch does for one chat. Streaming text is not a
// change: the list shows only stored lines.
func (wk *Worker) WatchBots(ctx context.Context, emit func(Frame) error) error {
	ch := make(chan struct{}, 1)
	ch <- struct{}{} // the first pass sends the list
	wk.listMu.Lock()
	wk.listSubs[ch] = struct{}{}
	wk.listMu.Unlock()
	defer func() {
		wk.listMu.Lock()
		delete(wk.listSubs, ch)
		wk.listMu.Unlock()
	}()

	seen := int64(-1)
	ping := time.NewTicker(_ping)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ping.C:
			if err := emit(Frame{}); err != nil {
				return err
			}
			continue
		case <-ch:
		}
		ping.Reset(_ping)
		wk.listMu.Lock()
		version := wk.listVersion
		wk.listMu.Unlock()
		if version == seen {
			continue
		}
		// version is read before the store, so a change after this read bumps it again: no gap.
		bots, err := wk.apiBots(ctx)
		if err != nil {
			return err
		}
		if err := emit(Frame{Event: api.EventBots, Data: bots}); err != nil {
			return err
		}
		seen = version
	}
}

// snapshot builds what a watcher sees. The store says whether a run is open; the reply so far is
// added only when it belongs to that run.
func snapshot(c store.Chat, runID int64, draft, status string) api.Snapshot {
	s := api.Snapshot{
		Messages: make([]api.Message, 0, len(c.Messages)),
		Notices:  make([]api.Notice, 0, len(c.Notices)),
	}
	for _, m := range c.Messages {
		from := api.FromOwner
		if m.FromBot {
			from = api.FromBot
		}
		msg := api.Message{
			ID: m.ID, From: from, Text: m.Text, Status: m.Status, Error: m.Error, At: m.At.UnixMilli(),
		}
		if !m.RetryAt.IsZero() {
			msg.RetryAt = m.RetryAt.UnixMilli()
		}
		s.Messages = append(s.Messages, msg)
	}
	for _, n := range c.Notices {
		s.Notices = append(s.Notices,
			api.Notice{ID: n.ID, After: n.After, File: n.File, At: n.At.UnixMilli()})
	}
	if c.OpenRun != 0 {
		s.Running = &api.Running{RunID: c.OpenRun}
		if runID == c.OpenRun {
			s.Running.Text, s.Running.Status = draft, status
		}
	}
	return s
}
