package timers

import (
	"context"
	"errors"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/store"
)

// ErrBlank is returned for a routine whose name or prompt is blank.
var ErrBlank = errors.New("name and prompt are required")

// TidySchedule is when each bot's system timer, the nightly memory tidy, comes due.
const TidySchedule = "daily 03:00"

// TidyNext is the first slot of the tidy after now, in zone.
func TidyNext(zone string, now time.Time) (time.Time, error) {
	return NextRun(TidySchedule, zone, now)
}

// Rule is the rule store.FireDue asks of each timer whose slot has come, in its bot's zone: a
// follow-up always fires, once, at its time; a routine is Schedule.Due.
func Rule(t store.Timer, zone string, now time.Time) (store.Due, error) {
	if t.Kind == api.TimerFollowup {
		return store.Due{Slot: t.Next, Fire: true}, nil
	}
	s, err := Parse(t.Schedule)
	if err != nil {
		return store.Due{}, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return store.Due{}, err
	}
	slot, fire, next := s.Due(t.Next, now, loc)
	return store.Due{Slot: slot, Fire: fire, Next: next}, nil
}

// Reslot is the rule store.UpdateBot asks of each unpaused routine when its bot's zone changes: its
// next slot after now in the new zone; `every Nm` has no wall time, so it keeps its slot.
func Reslot(t store.Timer, zone string, now time.Time) (time.Time, error) {
	s, err := Parse(t.Schedule)
	if err != nil {
		return time.Time{}, err
	}
	if s.every > 0 {
		return t.Next, nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	return s.Next(now, now, loc), nil
}

// Gone is the notice that the timer names a skill that is gone or broken.
func Gone(f store.Fire, skill string) string {
	return f.Name + " uses " + skill + ", which is gone or broken"
}

// Prompt is a timer run's message after the blocks every new session starts with: how this run
// reaches the owner, and for a daily or weekly routine that a quiet run says so, since silence there
// looks like a brief that got lost; then a notice for each skill the timer names that is gone or
// broken, then the skills it names, as skills.Loaded wrote them, then the timer's own prompt.
func Prompt(owner string, f store.Fire, skills string, gone []string) string {
	if skills != "" {
		skills += "In this run, what a skill calls your reply goes to notify_owner.\n"
	}
	var notices strings.Builder
	for _, name := range gone {
		notices.WriteString(Gone(f, name) + "\n")
	}
	reach := "call notify_owner only when there is something worth telling them; if nothing changed, " +
		"finish without calling it."
	if f.Kind == api.TimerRoutine && !_every.MatchString(f.Schedule) {
		reach = "call notify_owner with only what is worth telling them, never what they said is done, " +
			"even if Slack doesn't show it; if nothing is, tell them so in one short line, e.g. \"Nothing new in Slack.\" Only when the task below is to tell them " +
			"if or when something happens, and it didn't, finish without calling it."
	}
	return "[" + store.Label(f.Kind, f.Name) + ". " + owner + " isn't in the chat: " + reach + "]\n" + notices.String() + skills + f.Prompt
}

// Create makes the bot's routine, which first runs at its next slot after now unless it is made
// paused. ErrBlank, ErrSchedule or store.ErrRoutineName when it can't be made.
func Create(ctx context.Context, st *store.Store, botID int64, req api.NewRoutine,
	now time.Time) (store.Timer, error) {
	name, prompt := strings.TrimSpace(req.Name), strings.TrimSpace(req.Prompt)
	if name == "" || prompt == "" {
		return store.Timer{}, ErrBlank
	}
	s, err := Parse(req.Schedule)
	if err != nil {
		return store.Timer{}, err
	}
	zone, err := st.Timezone(ctx, botID)
	if err != nil {
		return store.Timer{}, err
	}
	n := store.NewRoutine{Name: name, Schedule: req.Schedule, Prompt: prompt, Paused: req.Paused,
		Skills: req.Skills}
	if !req.Paused {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			return store.Timer{}, err
		}
		n.Next = s.Next(now, now, loc)
	}
	return st.CreateRoutine(ctx, botID, n)
}

// Update changes the fields of the bot's routine that are set. A new schedule or unpausing sets its
// next slot to the one after now, with no catch-up. store.ErrNoTimer when the bot has no such
// routine; otherwise the errors of Create.
func Update(ctx context.Context, st *store.Store, botID, id int64, req api.UpdateRoutine,
	now time.Time) (store.Timer, error) {
	t, err := st.Timer(ctx, botID, id)
	if err != nil {
		return store.Timer{}, err
	}
	if t.Kind != api.TimerRoutine {
		return store.Timer{}, store.ErrNoTimer
	}
	patch := store.RoutinePatch{Schedule: req.Schedule, Paused: req.Paused, Skills: req.Skills}
	if patch.Name, err = trimmed(req.Name); err != nil {
		return store.Timer{}, err
	}
	if patch.Prompt, err = trimmed(req.Prompt); err != nil {
		return store.Timer{}, err
	}
	schedule, paused := t.Schedule, t.Paused
	if req.Schedule != nil {
		schedule = *req.Schedule
	}
	if req.Paused != nil {
		paused = *req.Paused
	}
	s, err := Parse(schedule)
	if err != nil {
		return store.Timer{}, err
	}
	if !paused && (schedule != t.Schedule || t.Paused) {
		zone, err := st.Timezone(ctx, botID)
		if err != nil {
			return store.Timer{}, err
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			return store.Timer{}, err
		}
		next := s.Next(now, now, loc)
		patch.Next = &next
	}
	return st.UpdateRoutine(ctx, botID, id, patch)
}

// trimmed is the text without surrounding space; ErrBlank when it is set and blank.
func trimmed(text *string) (*string, error) {
	if text == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*text)
	if v == "" {
		return nil, ErrBlank
	}
	return &v, nil
}
