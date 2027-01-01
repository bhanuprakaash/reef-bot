package timers

// tools.go is the tools a run has for timers: the follow-up tools and the `<timers>` block of a new session.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/prompt"
	"reefbot/protocol"
	"reefbot/store"
)

// The in-process servers of the timer tools and the tools the gate treats apart: set_routine and
// schedule_followup make a card, so package run answers them.
const (
	Server           = "timers"
	RoutineServer    = "routines"
	ScheduleFollowup = "mcp__timers__schedule_followup"
	SetRoutine       = "mcp__routines__set_routine"
	ListTimers       = "mcp__timers__list_timers"
)

var _timerID = regexp.MustCompile(`^([fr])(\d+)$`)

// _due stands for the time of a follow-up that came due and whose run hasn't ended.
const _due = "due, waiting its turn"

// _skillsWords is the description of the `skills` parameter of both tools that take them, as JSON.
const _skillsWords = `"names from <skills> this run needs; their SKILL.md is put in its first message"`

// Servers is the tools of every run: `schedule_followup`, `list_timers`,
// `cancel_followup` and `set_routine`. Their schemas stay literal JSON so their key order reaches the model unchanged.
func Servers() []protocol.Server {
	return []protocol.Server{{Name: Server, Tools: []protocol.Tool{{
		Name: "schedule_followup",
		Description: "Come back to something later on your own, e.g. check tomorrow morning whether " +
			"Ravi replied. At `at` you get a run with `prompt` as its instruction. Check <timers> " +
			"first so you don't set the same one twice. After you have read outside content in this " +
			`run, it shows the owner a card: the follow-up is set only if ` +
			"they approve it, after your turn. They see the card, so don't describe it. Don't " +
			"retry, and don't say it is set.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string",` +
			`"description":"short label, e.g. check-ravi-reply"},"at":{"type":"string","description":` +
			`"when: owner's local time as YYYY-MM-DD HH:MM, or ISO with a zone"},"prompt":` +
			`{"type":"string","description":"what to check and what to tell the owner, written so ` +
			`you understand it later without this chat"},"skills":{"description":` + _skillsWords +
			`,"type":"array","items":{"type":"string"}}},"required":["name","at","prompt"],` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name: "list_timers",
		Description: "List the owner's routines (change them with set_routine) and your follow-ups " +
			"that haven't run yet.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name: "cancel_followup",
		Description: "Cancel a follow-up you set, when it's no longer needed. To change or remove a " +
			"routine, use set_routine.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string",` +
			`"description":"e.g. f3"}},"required":["id"],` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}, {Name: RoutineServer, Tools: []protocol.Tool{{
		Name: "set_routine",
		Description: "Set a routine: a run on the owner's schedule, like a morning brief. A schedule is " +
			"daily, weekdays, weekly on one weekday, or every N minutes. Give the " +
			"whole routine each call. A different ask is a new routine with its own name, even when " +
			"routines exist. Change an existing routine (<timers> lists them) only when the owner names " +
			"it or says to change, move, pause or remove it; then give its name or its id from <timers>. Pass `paused` to keep " +
			"it without running it, `remove` to delete it, or `rename_to` to rename it. Name the " +
			"skills from <skills> the routine's task uses. \"Set.\" means the change is made and the " +
			"owner can undo it. When the result says pending_approval, they see a card and nothing " +
			"changes unless they approve it, after your turn: don't describe the card, don't retry, " +
			"and don't say it is set.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string",` +
			`"description":"the routine's name: a new one for a new ask; an existing one changes that routine"},` +
			`"schedule":{"type":"string","description":"\"daily HH:MM\", \"weekdays HH:MM\", ` +
			`\"fridays HH:MM\" (weekly, any one weekday, plural) or \"every Nm\", in the owner's time ` +
			`zone, e.g. weekdays 08:30"},"prompt":{"type":"string",` +
			`"description":"what each run does and what it tells the owner, written so you ` +
			`understand it later without this chat. What a run with nothing new does is settled: a ` +
			`daily or weekly one says so in a line, an \"every Nm\" one says nothing. So never ask it ` +
			`to say there is nothing new or to repeat a status that hasn't changed. If they want to ` +
			`hear only when something happens, write that"},"paused":` +
			`{"type":"boolean","description":` +
			`"true to keep the routine without running it; leave out to run it"},"remove":` +
			`{"type":"boolean","description":"true to delete the routine"},"rename_to":` +
			`{"type":"string","description":"a new name for the routine"},"skills":` +
			`{"description":` + _skillsWords + `,"type":"array","items":{"type":"string"}}},` +
			`"required":["name","schedule","prompt"],` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}}
}

// Followup is a follow-up the bot asked for that can be set.
type Followup struct {
	Name   string
	Prompt string
	At     time.Time
	Skills []string
}

// ParseFollowup reads a call of schedule_followup with its time in the bot's zone. why is what the
// model is told when it can't be set, "" when it can: the time can't be read or has passed, or
// unknown says one of its skills is not the bot's.
func ParseFollowup(input json.RawMessage, zone string, now time.Time,
	unknown func(names []string) string) (f Followup, why string) {
	var in struct {
		Name   string   `json:"name"`
		At     string   `json:"at"`
		Prompt string   `json:"prompt"`
		Skills []string `json:"skills"`
	}
	_ = json.Unmarshal(input, &in)
	loc := location(zone)
	at, ok := zoned(in.At, loc)
	switch {
	case !ok:
		return Followup{}, fmt.Sprintf(`can't read "%s": use YYYY-MM-DD HH:MM`, in.At)
	case !at.After(now):
		return Followup{}, fmt.Sprintf("%s has passed; it's %s", in.At, prompt.Stamp(now, loc))
	}
	if why := unknown(in.Skills); why != "" {
		return Followup{}, why
	}
	return Followup{Name: strings.TrimSpace(in.Name), Prompt: strings.TrimSpace(in.Prompt), At: at,
		Skills: in.Skills}, ""
}

// Call answers the model's call of one of the timers server's tools. cancelled is the name of the
// follow-up the call cancelled, "" when it cancelled none. A non-nil error is a failure to log, and
// the result then tells the model only that the call failed. schedule_followup is not answered here:
// it makes a card.
func Call(ctx context.Context, st *store.Store, botID int64, c store.Claim,
	p protocol.CallToolParams) (res protocol.CallToolResult, cancelled string, err error) {
	switch p.Tool {
	case "list_timers":
		res, err = list(ctx, st, botID, c)
	case "cancel_followup":
		return cancel(ctx, st, botID, c, p.Input)
	default:
		res = fail("no tool " + p.Tool)
	}
	return res, "", err
}

// Scheduled is what the model reads of the follow-up it set.
func Scheduled(id int64, at time.Time, zone string) string {
	return fmt.Sprintf("set f%d for %s", id, prompt.Stamp(at, location(zone)))
}

// Others are ts without the follow-up whose run c is: to that run it is no longer ahead.
func Others(ts []store.Timer, c store.Claim) []store.Timer {
	return slices.DeleteFunc(ts, func(t store.Timer) bool { return t.Kind == api.TimerFollowup && own(t.ID, c) })
}

func own(id int64, c store.Claim) bool { return c.Timer != nil && c.Timer.Timer == id }

func list(ctx context.Context, st *store.Store, botID int64, c store.Claim) (protocol.CallToolResult, error) {
	ts, err := st.Timers(ctx, botID)
	if err != nil {
		return fail("could not list the timers"), err
	}
	ts = Others(ts, c)
	if len(ts) == 0 {
		return text("no routines or follow-ups"), nil
	}
	loc := location(c.Timezone)
	lines := make([]string, len(ts))
	for i, t := range ts {
		kind, next := "follow-up", ", next "+prompt.Stamp(t.Next, loc)
		if t.Kind == api.TimerRoutine {
			kind = "routine, " + t.Schedule
			if t.Paused {
				kind, next = kind+", paused", ""
			}
		} else if t.Next.IsZero() {
			next = ", " + _due
		}
		lines[i] = fmt.Sprintf("- %s (%s) %s%s: %s", ID(t), kind, t.Name, next, t.Prompt)
	}
	return text(strings.Join(lines, "\n")), nil
}

func cancel(ctx context.Context, st *store.Store, botID int64, c store.Claim, input json.RawMessage) (protocol.CallToolResult, string, error) {
	var in struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(input, &in)
	m := _timerID.FindStringSubmatch(in.ID)
	if m == nil {
		return fail("no timer " + in.ID), "", nil
	}
	row, _ := strconv.ParseInt(m[2], 10, 64)
	t, err := st.Timer(ctx, botID, row)
	switch {
	case errors.Is(err, store.ErrNoTimer) || (err == nil && ID(t) != in.ID):
		return fail("no timer " + in.ID), "", nil
	case err != nil:
		return fail("could not look up " + in.ID), "", err
	case t.Kind == api.TimerRoutine:
		return fail(in.ID + " is a routine; change or remove it with set_routine"), "", nil
	}
	err = store.ErrFollowupOver
	if !own(row, c) {
		err = st.DeleteTimer(ctx, botID, row)
	}
	switch {
	case errors.Is(err, store.ErrFollowupOver):
		return text(in.ID + " already ran or was cancelled"), "", nil
	case err != nil:
		return fail("could not cancel " + in.ID), "", err
	}
	return text("cancelled " + in.ID), t.Name, nil
}

// Block is the `<timers>` block of a session's first message, with its leading newline: the bot's
// routine names, so it changes the right one, and its follow-ups whose run hasn't ended, so it sets none
// twice. "" when there are none.
func Block(ts []store.Timer, zone string) string {
	loc := location(zone)
	var routines, followups []string
	for _, t := range ts {
		if t.Kind == api.TimerRoutine {
			line := fmt.Sprintf("- %s %s, %s", ID(t), t.Name, t.Schedule)
			if t.Paused {
				line += ", paused"
			}
			routines = append(routines, line)
		} else {
			when := _due
			if !t.Next.IsZero() {
				when = prompt.Stamp(t.Next, loc)
			}
			followups = append(followups, fmt.Sprintf("- %s %s, %s", ID(t), t.Name, when))
		}
	}
	var sections []string
	if len(routines) > 0 {
		sections = append(sections, "Routines (change with set_routine):\n"+strings.Join(routines, "\n"))
	}
	if len(followups) > 0 {
		sections = append(sections,
			"Follow-ups you've set (cancel with cancel_followup):\n"+strings.Join(followups, "\n"))
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n<timers>\n" + strings.Join(sections, "\n") + "\n</timers>"
}

// ID is how the model names a timer: f<id> for a follow-up, r<id> for a routine.
func ID(t store.Timer) string {
	if t.Kind == api.TimerRoutine {
		return "r" + strconv.FormatInt(t.ID, 10)
	}
	return "f" + strconv.FormatInt(t.ID, 10)
}

// location is the bot's zone; UTC when it can't be loaded.
func location(zone string) *time.Location {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// zoned reads a time as the owner or the bot writes it: "2026-12-02 09:00" (or with a T, or
// seconds) in loc, or ISO with a zone.
func zoned(s string, loc *time.Location) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05",
		"2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05Z0700",
		"2006-01-02T15:04Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func text(s string) protocol.CallToolResult {
	return protocol.CallToolResult{Content: []protocol.TextContent{{Type: "text", Text: s}}}
}

func fail(s string) protocol.CallToolResult {
	r := text(s)
	r.IsError = true
	return r
}
