package timers

// routine.go is what set_routine and a routine card's Set it mean: the call as the change a card
// shows, and the change as the write the click makes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/store"
)

// Proposal is a call of set_routine as a routine card holds it: the change, and the instruction,
// which Edit first edits.
type Proposal struct {
	Change api.RoutineChange
	Prompt string
}

// Propose reads a call of set_routine for the bot, in zone, against the routine it names now. why
// is what the model is told when there is nothing to propose: a schedule that is none of the three,
// a routine to remove or rename that isn't there, or, from unknown, a skill that isn't the bot's.
// err is a failed read.
func Propose(ctx context.Context, st *store.Store, botID int64, zone string, input json.RawMessage,
	now time.Time, unknown func(names []string) string) (p Proposal, why string, err error) {
	var in struct {
		Name     string    `json:"name"`
		Schedule string    `json:"schedule"`
		Prompt   string    `json:"prompt"`
		Paused   bool      `json:"paused"`
		Remove   bool      `json:"remove"`
		RenameTo string    `json:"rename_to"`
		Skills   *[]string `json:"skills"`
	}
	_ = json.Unmarshal(input, &in)
	name, schedule := strings.TrimSpace(in.Name), strings.TrimSpace(in.Schedule)
	p.Prompt = strings.TrimSpace(in.Prompt)
	if name == "" || p.Prompt == "" {
		return Proposal{}, ErrBlank.Error(), nil
	}
	if _, err := Parse(schedule); err != nil {
		return Proposal{}, err.Error(), nil
	}
	var named []string
	if in.Skills != nil {
		named = *in.Skills
	}
	if why := unknown(named); why != "" {
		return Proposal{}, why, nil
	}
	p.Change = api.RoutineChange{Name: name, Schedule: schedule, Paused: in.Paused, Remove: in.Remove,
		RenameTo: strings.TrimSpace(in.RenameTo), Skills: append([]string{}, named...)}
	old, err := routineOf(ctx, st, botID, name)
	switch {
	case err == nil:
		p.Change.Name = old.Name
		p.Change.Old = &api.Routine{Name: old.Name, Schedule: old.Schedule, Prompt: old.Prompt,
			Paused: old.Paused, Skills: old.Skills}
		if in.Skills == nil {
			p.Change.Skills = append([]string{}, old.Skills...)
		}
	case !errors.Is(err, store.ErrNoTimer):
		return Proposal{}, "", err
	case p.Change.Remove || p.Change.RenameTo != "":
		return Proposal{}, fmt.Sprintf(`no routine named "%s"; <timers> lists them`, name), nil
	}
	if to := p.Change.RenameTo; to != "" && !strings.EqualFold(to, p.Change.Name) {
		switch _, err := st.Routine(ctx, botID, to); {
		case err == nil:
			return Proposal{}, fmt.Sprintf(`a routine named "%s" already exists`, to), nil
		case !errors.Is(err, store.ErrNoTimer):
			return Proposal{}, "", err
		}
	}
	if !p.Change.Paused && !p.Change.Remove {
		next, err := nextRun(schedule, zone, now)
		if err != nil {
			return Proposal{}, "", err
		}
		ms := next.UnixMilli()
		p.Change.Next = &ms
	}
	return p, "", nil
}

// Rewrites returns the instructions that a call of set_routine would replace with others, "" when it
// keeps them, removes the routine or names none the bot has.
func Rewrites(ctx context.Context, st *store.Store, botID int64, input json.RawMessage) (string, error) {
	var in struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
		Remove bool   `json:"remove"`
	}
	_ = json.Unmarshal(input, &in)
	old, err := routineOf(ctx, st, botID, strings.TrimSpace(in.Name))
	switch {
	case errors.Is(err, store.ErrNoTimer):
		return "", nil
	case err != nil:
		return "", err
	case in.Remove || strings.TrimSpace(in.Prompt) == old.Prompt:
		return "", nil
	}
	return old.Prompt, nil
}

// routineOf is the bot's routine called name, or whose id in <timers> (r3) is name.
func routineOf(ctx context.Context, st *store.Store, botID int64, name string) (store.Timer, error) {
	t, err := st.Routine(ctx, botID, name)
	m := _timerID.FindStringSubmatch(name)
	if !errors.Is(err, store.ErrNoTimer) || m == nil {
		return t, err
	}
	row, _ := strconv.ParseInt(m[2], 10, 64)
	t, err = st.Timer(ctx, botID, row)
	if err == nil && (t.Kind != api.TimerRoutine || timerID(t) != name) {
		return store.Timer{}, store.ErrNoTimer
	}
	return t, err
}

// Write is what Set it writes for a routine card's change, with final as the instruction, at now:
// a new routine or a change gets its next slot after now unless it is paused, as in Work.
func Write(ch api.RoutineChange, final, zone string, now time.Time) (store.RoutineSet, error) {
	set := store.RoutineSet{Name: ch.Name, Remove: ch.Remove}
	if ch.Old != nil {
		set.Was = &store.RoutineSettings{Schedule: ch.Old.Schedule, Prompt: ch.Old.Prompt,
			Paused: ch.Old.Paused, Skills: ch.Old.Skills}
	}
	if ch.Remove {
		return set, nil
	}
	prompt := strings.TrimSpace(final)
	var next time.Time
	if !ch.Paused {
		var err error
		if next, err = nextRun(ch.Schedule, zone, now); err != nil {
			return store.RoutineSet{}, err
		}
	}
	if ch.Old == nil {
		set.New = store.NewRoutine{Name: ch.Name, Schedule: ch.Schedule, Prompt: prompt,
			Paused: ch.Paused, Next: next, Skills: ch.Skills}
		return set, nil
	}
	set.Patch = store.RoutinePatch{Schedule: &ch.Schedule, Prompt: &prompt, Paused: &ch.Paused,
		Skills: &ch.Skills}
	if ch.RenameTo != "" {
		set.Patch.Name = &ch.RenameTo
	}
	if !ch.Paused && (ch.Schedule != ch.Old.Schedule || ch.Old.Paused) {
		set.Patch.Next = &next
	}
	return set, nil
}

// nextRun is the first slot of the schedule after now, in zone.
func nextRun(schedule, zone string, now time.Time) (time.Time, error) {
	s, err := Parse(schedule)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	return s.Next(now, now, loc), nil
}
