package run

import (
	"context"
	"fmt"
	"time"

	"reefbot/api"
	"reefbot/briefs"
	"reefbot/cards"
	"reefbot/jobs"
	"reefbot/prompt"
	"reefbot/store"
)

const (
	_history = 40
	_ping    = 15 * time.Second
)

// Frame is one SSE message. The zero Frame is a keepalive.
type Frame struct {
	Event string // api.EventSnapshot or api.EventBots
	Data  any    // api.Snapshot or []api.Bot
}

// Watch sends the bot's chat to emit until ctx is done or emit fails: a snapshot first, then a new
// snapshot after every change. With nothing to send for _ping, it sends the zero Frame, or a snapshot
// while the chat loop waits for an engine slot. ErrNoBot, with nothing sent, when there is no such bot.
//
// Each watcher pulls the latest state when woken, so a slow one gets fewer, larger frames instead of
// a queue.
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
	ping := time.NewTicker(_ping)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-b.gone:
			return nil
		case <-ping.C:
			b.mu.Lock()
			queued := b.queued
			b.mu.Unlock()
			if queued {
				seen = -1 // a retry time that passes while the loop waits changes no version
				break
			}
			if err := emit(Frame{}); err != nil {
				return err
			}
			continue
		case <-ch:
		}
		ping.Reset(_ping)
		b.mu.Lock()
		version, run, status, queued := b.version, b.runID, b.status, b.queued
		b.mu.Unlock()
		if version == seen {
			continue
		}
		// version is read before the store, so a change after this read bumps it again: no gap.
		c, err := wk.store.Chat(ctx, b.id, _history)
		if err != nil {
			return err
		}
		mySkills, broken, files, err := wk.library(b.id, c.Timers)
		if err != nil {
			return err
		}
		made, err := wk.art.List(b.id)
		if err != nil {
			wk.log.Warn("artifacts not listed", "bot", b.id, "err", err)
		}
		cooling, err := wk.limitEnds(ctx, b.id)
		if err != nil {
			return err
		}
		if err := emit(Frame{Event: api.EventSnapshot, Data: snapshot(c, run, status, queued, cooling, mySkills, broken, files, made)}); err != nil {
			return err
		}
		seen = version
	}
}

// Bots reads the bot list in sidebar order.
func (wk *Worker) Bots(ctx context.Context) ([]api.Bot, error) {
	bots, err := wk.store.Bots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.Bot, 0, len(bots))
	for _, b := range bots {
		out = append(out, APIBot(b))
	}
	return out, nil
}

// WatchBots sends the bot list to emit until ctx is done or emit fails: first, then again after any
// change in any bot or in the set of bots, as Watch does for one chat.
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
		bots, err := wk.Bots(ctx)
		if err != nil {
			return err
		}
		if err := emit(Frame{Event: api.EventBots, Data: bots}); err != nil {
			return err
		}
		seen = version
	}
}

// APIBot is b as the web app sees it.
func APIBot(b store.Bot) api.Bot {
	out := api.Bot{
		ID: b.ID, Name: b.Name, Persona: b.Persona, Model: b.Model, Effort: b.Effort, Look: b.Look,
		Colour: b.Colour, Timezone: b.Timezone, Preview: b.Preview, Running: b.Running,
		LastActivity: b.LastActivity.UnixMilli(), Connections: b.Connections, Coding: b.Coding, Web: b.Web,
		NeedsYou: b.NeedsYou,
	}
	if !b.LastBrief.IsZero() {
		out.LastBrief = b.LastBrief.UnixMilli()
	}
	if !b.PinnedAt.IsZero() {
		ms := b.PinnedAt.UnixMilli()
		out.PinnedAt = &ms
	}
	return out
}

// History reads up to _history messages before the bot's message with this id, as the chat shows
// them. ErrInvalid when id is empty, ErrNoBot when there is no such bot.
func (wk *Worker) History(ctx context.Context, botID int64, id string) (api.History, error) {
	if id == "" {
		return api.History{}, fmt.Errorf("%w: before is required", ErrInvalid)
	}
	if _, err := wk.bot(botID); err != nil {
		return api.History{}, err
	}
	c, err := wk.store.Before(ctx, botID, id, _history)
	if err != nil {
		return api.History{}, err
	}
	return history(c), nil
}

// snapshot builds what a watcher sees. The store says whether a run is open; the status sentence is
// added only when it belongs to that run. queued says the chat loop waits for an engine slot, and so
// does each pending message that is due, unless a run opened since queued was read. cooling
// is when the limit on the bot's model ends, zero when it has none.
func snapshot(c store.Chat, runID int64, status string, queued bool, cooling time.Time, skills []api.Skill,
	broken []api.BrokenSkill, files []api.MemoryFile, made []api.Artifact) api.Snapshot {
	h := history(c)
	s := api.Snapshot{
		Messages:     h.Messages,
		More:         h.More,
		Notices:      h.Notices,
		Questions:    h.Questions,
		Cards:        h.Cards,
		Timers:       make([]api.Timer, 0, len(c.Timers)),
		Jobs:         make([]api.Job, 0, len(c.Jobs)),
		Skills:       skills,
		BrokenSkills: broken,
		Files:        files,
		Artifacts:    append([]api.Artifact{}, made[:min(len(made), _artifactsPage)]...),
	}
	if queued && c.OpenRun == 0 {
		now := time.Now().UnixMilli()
		for i, m := range s.Messages {
			s.Messages[i].Queued = m.Status == api.StatusPending && m.RetryAt <= now
		}
	}
	for _, t := range c.Timers {
		s.Timers = append(s.Timers, apiTimer(t, cooling))
	}
	for _, j := range c.Jobs {
		s.Jobs = append(s.Jobs, jobs.Row(j))
	}
	s.JobCount = c.JobCount
	if c.OpenRun != 0 {
		s.Running = &api.Running{RunID: c.OpenRun}
		if runID == c.OpenRun {
			s.Running.Status = status
		}
	}
	return s
}

// history is the chat's messages, notices, setup questions and cards as the web app sees them.
func history(c store.Chat) api.History {
	h := api.History{
		Messages:  make([]api.Message, 0, len(c.Messages)),
		Notices:   make([]api.Notice, 0, len(c.Notices)),
		Questions: make([]api.Question, 0, len(c.Questions)),
		Cards:     make([]api.Card, 0, len(c.Cards)),
		More:      c.More,
	}
	for _, m := range c.Messages {
		from := api.FromOwner
		if m.FromBot {
			from = api.FromBot
		}
		msg := api.Message{
			ID: m.ID, From: from, Text: m.Text, Status: m.Status, Error: m.Error, At: m.At.UnixMilli(),
			Question: m.Question,
		}
		if !m.RetryAt.IsZero() {
			msg.RetryAt = m.RetryAt.UnixMilli()
		}
		for _, j := range m.Jobs {
			msg.Jobs = append(msg.Jobs, api.JobBadge(j))
		}
		if m.Brief != nil {
			msg.Brief = &api.Brief{
				Timer: m.Brief.Timer, Kind: m.Brief.Kind, Name: m.Label, Ran: m.Brief.Fired.UnixMilli(),
				Lines: briefs.Lines(*m.Brief, c.Timezone), Error: m.Brief.Error,
			}
		}
		h.Messages = append(h.Messages, msg)
	}
	for _, n := range c.Notices {
		h.Notices = append(h.Notices,
			api.Notice{ID: n.ID, After: n.After, File: n.File, Tool: n.Tool, At: n.At.UnixMilli()})
	}
	for _, q := range c.Questions {
		h.Questions = append(h.Questions, api.Question{
			ID: q.ID, After: q.After, Question: q.Question, Options: q.Options, N: q.N, Of: q.Total})
	}
	for _, card := range c.Cards {
		h.Cards = append(h.Cards, apiCard(card))
	}
	return h
}

// APITimer is t as the web app sees it.
func (wk *Worker) APITimer(ctx context.Context, t store.Timer) (api.Timer, error) {
	cooling, err := wk.limitEnds(ctx, t.Bot)
	return apiTimer(t, cooling), err
}

// apiTimer is t as the web app sees it. While a limit on the bot's model holds its timer runs back
// until cooling, a fire about to run isn't running: it waits until then.
func apiTimer(t store.Timer, cooling time.Time) api.Timer {
	if t.Queued && cooling.IsZero() {
		t.Running = true
	} else if (t.Queued || !t.RetryAt.IsZero()) && !t.Running && t.RetryAt.Before(cooling) {
		t.RetryAt = cooling
	}
	out := api.Timer{
		ID: t.ID, Kind: t.Kind, Name: t.Name, Schedule: t.Schedule, Prompt: t.Prompt, Paused: t.Paused,
		Skills: append([]string{}, t.Skills...), LastOutcome: t.LastOutcome, Running: t.Running,
	}
	if !t.Paused && !t.Next.IsZero() {
		ms := t.Next.UnixMilli()
		out.Next = &ms
	}
	if !t.LastOutcomeAt.IsZero() {
		ms := t.LastOutcomeAt.UnixMilli()
		out.LastOutcomeAt = &ms
	}
	if !t.RetryAt.IsZero() {
		ms := t.RetryAt.UnixMilli()
		out.RetryAt = &ms
	}
	return out
}

// apiCard is c as the web app sees it.
func apiCard(c store.Card) api.Card {
	card := api.Card{
		ID: c.ID, After: c.After, Kind: c.Kind, Channel: c.Channel, Label: c.Label,
		ReplyTo: c.ReplyTo, Text: c.Text, Final: c.Final, State: c.State, Result: c.Result, At: c.At.UnixMilli(),
	}
	if c.State != api.CardPending {
		card.Ended = c.Updated.UnixMilli()
	}
	switch {
	case c.Undone:
		card.Undo = api.UndoUndone
	case c.Applied && c.State == api.CardDone:
		card.Undo = api.UndoOpen
	}
	switch c.Kind {
	case api.CardSend:
		var toOwner bool
		if card.Name, toOwner = cards.SendName(c); toOwner {
			card.Label = "" // or the web would show the bot's word beside the name, or warn of it
		}
	case api.CardMemory:
		ch := cards.MemoryOf(c, "")
		card.File, card.Old = ch.File, ch.Old
	case api.CardPersona:
		card.Old, card.Needs = cards.PersonaOld(c), cards.PersonaNeeds(c)
	case api.CardRoutine:
		card.Routine = cards.RoutineOf(c)
		if !card.Routine.Remove && !card.Routine.Paused {
			card.Needs = prompt.Named(c.Text)
		}
	case api.CardFollowup:
		card.Followup = cards.FollowupOf(c)
	case api.CardSkill:
		ch := cards.SkillOf(c)
		card.Skill = &ch
	case api.CardJob:
		in, brief := cards.JobOf(c), cards.BriefOf(c)
		card.Job = &api.JobChange{Repo: in.Repo, Path: in.Path, Kind: cards.JobKind(c), Job: in.Job, Goal: in.Goal,
			Ref: brief.Ref, Check: brief.Check}
		if l := brief.Limits; l != nil {
			card.Job.Minutes, card.Job.USD = l.Minutes, l.USD
		}
	}
	return card
}
