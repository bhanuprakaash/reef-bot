// Package timers is a bot's routines and follow-ups: when each comes due, the tools a run has for
// them, and what the owner's Work tab does to them. A due timer becomes a `timer` event on its bot,
// fired by the bot's own goroutine before it claims; the store keeps every row.
package timers

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// ErrSchedule is returned for a schedule that is not `daily HH:MM`, `weekdays HH:MM`, a weekday
// like `fridays HH:MM`, or `every Nm`.
var ErrSchedule = errors.New(
	`a schedule is "daily HH:MM", "weekdays HH:MM", "fridays HH:MM" (any one weekday) or "every Nm"`)

var (
	_daily = regexp.MustCompile(
		`^(daily|weekdays|(?:sun|mon|tues|wednes|thurs|fri|satur)days) ([01]\d|2[0-3]):([0-5]\d)$`)
	_every = regexp.MustCompile(`^every ([1-9]\d*)m$`)

	_weekly = map[string]time.Weekday{"sundays": time.Sunday, "mondays": time.Monday,
		"tuesdays": time.Tuesday, "wednesdays": time.Wednesday, "thursdays": time.Thursday,
		"fridays": time.Friday, "saturdays": time.Saturday}
)

// Schedule is when a routine runs, in its bot's time zone.
type Schedule struct {
	weekdays bool
	weekly   bool
	day      time.Weekday // the day of a weekly schedule
	hour     int
	minute   int
	every    time.Duration // set for `every Nm`; the others are 0
}

// Parse reads a schedule as the owner and the bot write it. ErrSchedule when it is none.
func Parse(s string) (Schedule, error) {
	if m := _every.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n > 24*60 {
			return Schedule{}, fmt.Errorf("%w: %q", ErrSchedule, s)
		}
		return Schedule{every: time.Duration(n) * time.Minute}, nil
	}
	m := _daily.FindStringSubmatch(s)
	if m == nil {
		return Schedule{}, fmt.Errorf("%w: %q", ErrSchedule, s)
	}
	hour, _ := strconv.Atoi(m[2])
	minute, _ := strconv.Atoi(m[3])
	day, weekly := _weekly[m[1]]
	return Schedule{weekdays: m[1] == "weekdays", weekly: weekly, day: day, hour: hour,
		minute: minute}, nil
}

// Interval is the length of one slot: a day for daily and weekdays, a week for a weekday, N minutes
// for every Nm.
func (s Schedule) Interval() time.Duration {
	if s.every > 0 {
		return s.every
	}
	if s.weekly {
		return 7 * 24 * time.Hour
	}
	return 24 * time.Hour
}

// Late is whether now is too long after the slot at due for a routine to still run it: more than
// half an interval.
func (s Schedule) Late(due, now time.Time) bool { return now.Sub(due) > s.Interval()/2 }

// Next is the first slot strictly after after, in loc. `every Nm` counts on from from, its last
// slot.
func (s Schedule) Next(after, from time.Time, loc *time.Location) time.Time {
	if s.every > 0 {
		return from.Add((after.Sub(from)/s.every + 1) * s.every)
	}
	y, m, d := after.In(loc).Date()
	for i := range 9 {
		t := time.Date(y, m, d+i, s.hour, s.minute, 0, 0, loc)
		// Not t's weekday: a time skipped at midnight can come out on the day before.
		day := time.Date(y, m, d+i, 12, 0, 0, 0, loc).Weekday()
		if !t.After(after) || (s.weekdays && (day == time.Saturday || day == time.Sunday)) ||
			(s.weekly && day != s.day) {
			continue
		}
		return t
	}
	return time.Time{} // unreachable: nine days hold a weekday
}

// Due decides a routine whose next slot has come at now: no backfill, so slot is the latest slot
// missed; fire is false when that slot is Late, which skips it; next is the routine's next slot
// after now.
func (s Schedule) Due(due, now time.Time, loc *time.Location) (slot time.Time, fire bool, next time.Time) {
	slot = due
	for n := s.Next(slot, slot, loc); !n.After(now); n = s.Next(slot, slot, loc) {
		slot = n
	}
	return slot, !s.Late(slot, now), s.Next(now, slot, loc)
}
