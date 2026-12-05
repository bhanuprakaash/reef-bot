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

// ErrSchedule is returned for a schedule that is not `daily HH:MM`, `weekdays HH:MM` or `every Nm`.
var ErrSchedule = errors.New(`a schedule is "daily HH:MM", "weekdays HH:MM" or "every Nm"`)

var (
	_daily = regexp.MustCompile(`^(daily|weekdays) ([01]\d|2[0-3]):([0-5]\d)$`)
	_every = regexp.MustCompile(`^every ([1-9]\d*)m$`)
)

// Schedule is when a routine runs, in its bot's time zone.
type Schedule struct {
	weekdays bool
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
	return Schedule{weekdays: m[1] == "weekdays", hour: hour, minute: minute}, nil
}

// Interval is the length of one slot: a day for daily and weekdays, N minutes for every Nm. A
// routine more than half of it late is skipped.
func (s Schedule) Interval() time.Duration {
	if s.every > 0 {
		return s.every
	}
	return 24 * time.Hour
}

// Next is the first slot strictly after after, in loc. `every Nm` counts on from from, its last
// slot, as the mock-up's nextSlot does.
func (s Schedule) Next(after, from time.Time, loc *time.Location) time.Time {
	if s.every > 0 {
		return from.Add((after.Sub(from)/s.every + 1) * s.every)
	}
	y, m, d := after.In(loc).Date()
	for i := range 9 {
		t := time.Date(y, m, d+i, s.hour, s.minute, 0, 0, loc)
		if !t.After(after) || (s.weekdays && (t.Weekday() == time.Saturday || t.Weekday() == time.Sunday)) {
			continue
		}
		return t
	}
	return time.Time{} // unreachable: nine days hold a weekday
}

// Due decides a routine whose next slot has come at now: no backfill, so slot is the latest slot
// missed; fire is false when that slot is more than half an interval late, which skips it; next
// is the routine's next slot after now.
func (s Schedule) Due(due, now time.Time, loc *time.Location) (slot time.Time, fire bool, next time.Time) {
	slot = due
	for n := s.Next(slot, slot, loc); !n.After(now); n = s.Next(slot, slot, loc) {
		slot = n
	}
	return slot, now.Sub(slot) <= s.Interval()/2, s.Next(now, slot, loc)
}
