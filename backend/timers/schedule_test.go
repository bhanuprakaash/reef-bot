package timers

import (
	"errors"
	"testing"
	"time"

	"reefbot/store"
)

func TestSchedule(t *testing.T) {
	t.Parallel()
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	york, _ := time.LoadLocation("America/New_York")
	at := func(loc *time.Location, s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	t.Run("timers.1 the next slot is in the bot's zone: daily every day, weekdays Monday to Friday, every N minutes", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name     string
			schedule string
			loc      *time.Location
			after    string
			want     string
		}{
			{"daily, later today", "daily 08:30", tokyo, "2026-12-04 07:00", "2026-12-04 08:30"},
			{"daily, at the slot is past it", "daily 08:30", tokyo, "2026-12-04 08:30", "2026-12-05 08:30"},
			{"weekdays skip Saturday and Sunday", "weekdays 08:30", tokyo, "2026-12-04 09:00", "2026-12-07 08:30"},
			{"weekdays on a Saturday", "weekdays 09:00", tokyo, "2026-12-05 07:00", "2026-12-07 09:00"},
			{"daily across a DST change", "daily 08:30", york, "2026-11-01 00:00", "2026-11-01 08:30"},
			{"every 30m from its last slot", "every 30m", tokyo, "2026-12-04 08:10", "2026-12-04 08:30"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				s, err := Parse(tt.schedule)
				if err != nil {
					t.Fatal(err)
				}
				after := at(tt.loc, tt.after)
				from := at(tt.loc, "2026-12-04 08:00")
				if got := s.Next(after, from, tt.loc); !got.Equal(at(tt.loc, tt.want)) {
					t.Errorf("Next(%s) = %s, want %s", tt.after, got.In(tt.loc).Format("2006-01-02 15:04 Mon"), tt.want)
				}
			})
		}
	})

	t.Run("timers.1 the rule slots a routine in the bot's zone, not the process's", func(t *testing.T) {
		t.Parallel()
		for _, zone := range []string{"Asia/Tokyo", "America/New_York"} {
			loc, _ := time.LoadLocation(zone)
			slot := at(loc, "2026-12-04 08:30")
			got, err := Rule(store.Timer{Schedule: "daily 08:30", Next: slot}, zone, slot)
			if err != nil || !got.Fire || !got.Slot.Equal(slot) || !got.Next.Equal(at(loc, "2026-12-05 08:30")) {
				t.Errorf("Rule in %s = %+v, %v, want slot %s fired, next 2026-12-05 08:30", zone, got, err, slot)
			}
		}
	})

	t.Run("timers.38 a weekly schedule runs once a week at that wall time in the bot's zone", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name     string
			schedule string
			loc      *time.Location
			after    string
			want     string
		}{
			{"later the same day", "fridays 16:00", tokyo, "2026-12-04 10:00", "2026-12-04 16:00"},
			{"at the slot is past it", "fridays 16:00", tokyo, "2026-12-04 16:00", "2026-12-11 16:00"},
			{"across a week boundary", "mondays 09:00", tokyo, "2026-12-06 23:00", "2026-12-07 09:00"},
			{"across a year boundary", "fridays 16:00", tokyo, "2026-12-30 08:00", "2027-01-01 16:00"},
			{"the day before", "sundays 00:00", tokyo, "2026-12-05 23:59", "2026-12-06 00:00"},
			{"across a DST change", "sundays 08:30", york, "2026-10-25 08:30", "2026-11-01 08:30"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				s, err := Parse(tt.schedule)
				if err != nil {
					t.Fatal(err)
				}
				after := at(tt.loc, tt.after)
				if got := s.Next(after, after, tt.loc); !got.Equal(at(tt.loc, tt.want)) {
					t.Errorf("Next(%s) = %s, want %s", tt.after, got.In(tt.loc).Format("2006-01-02 15:04 Mon"), tt.want)
				}
			})
		}

		s, _ := Parse("fridays 16:00")
		if got := s.Interval(); got != 7*24*time.Hour {
			t.Errorf("Interval = %s, want 168h", got)
		}
		slot, fire, next := s.Due(at(tokyo, "2026-12-04 16:00"), at(tokyo, "2026-12-08 03:59"), tokyo)
		if !slot.Equal(at(tokyo, "2026-12-04 16:00")) || !fire || !next.Equal(at(tokyo, "2026-12-11 16:00")) {
			t.Errorf("Due just inside half a week = %s %v %s", slot, fire, next)
		}
		if _, fire, _ := s.Due(at(tokyo, "2026-12-04 16:00"), at(tokyo, "2026-12-08 04:01"), tokyo); fire {
			t.Error("Due over half a week late fires, want it skipped")
		}
		got, err := Reslot(store.Timer{Schedule: "fridays 16:00", Next: at(tokyo, "2026-12-04 16:00")},
			"America/New_York", at(tokyo, "2026-12-04 00:00"))
		if err != nil || !got.Equal(at(york, "2026-12-04 16:00")) {
			t.Errorf("Reslot = %s, %v, want 2026-12-04 16:00 in New York", got, err)
		}
	})

	t.Run("timers.72 every weekly slot has a next one, also when a clock change skips its time at midnight", func(t *testing.T) {
		t.Parallel()
		tests := []struct{ zone, schedule, after, want string }{
			{"America/Havana", "sundays 00:30", "2026-03-01T00:30:00-05:00", "2026-03-07T23:30:00-05:00"},
			{"America/Havana", "sundays 00:30", "2026-03-07T23:30:00-05:00", "2026-03-15T00:30:00-04:00"},
			{"America/Santiago", "sundays 00:30", "2026-08-30T00:30:00-04:00", "2026-09-05T23:30:00-04:00"},
			{"America/Santiago", "sundays 00:30", "2026-09-05T23:30:00-04:00", "2026-09-13T00:30:00-03:00"},
			{"Atlantic/Azores", "sundays 00:30", "2026-03-22T00:30:00-01:00", "2026-03-28T23:30:00-01:00"},
			{"Atlantic/Azores", "sundays 00:30", "2026-03-28T23:30:00-01:00", "2026-04-05T00:30:00Z"},
			{"America/Havana", "saturdays 00:30", "2026-03-07T00:30:00-05:00", "2026-03-14T00:30:00-04:00"},
			{"Asia/Kolkata", "sundays 00:30", "2026-03-01T00:30:00+05:30", "2026-03-08T00:30:00+05:30"},
			{"America/New_York", "sundays 02:30", "2026-03-01T02:30:00-05:00", "2026-03-08T01:30:00-05:00"},
			{"Europe/London", "sundays 01:30", "2026-03-22T01:30:00Z", "2026-03-29T02:30:00+01:00"},
			{"Australia/Lord_Howe", "sundays 02:15", "2026-09-27T02:15:00+10:30", "2026-10-04T02:45:00+11:00"},
		}
		for _, tt := range tests {
			t.Run(tt.zone+" after "+tt.after, func(t *testing.T) {
				s, err := Parse(tt.schedule)
				if err != nil {
					t.Fatal(err)
				}
				loc, err := time.LoadLocation(tt.zone)
				if err != nil {
					t.Fatal(err)
				}
				after, err := time.Parse(time.RFC3339, tt.after)
				if err != nil {
					t.Fatal(err)
				}
				if got := s.Next(after, after, loc).Format(time.RFC3339); got != tt.want {
					t.Errorf("Next = %s, want %s", got, tt.want)
				}
			})
		}
	})

	t.Run("a schedule that is none of the three is refused", func(t *testing.T) {
		t.Parallel()
		for _, s := range []string{"", "daily 8:30", "daily 24:00", "hourly", "every 0m", "every 5", "weekdays 08:30 ", "friday 16:00", "Fridays 16:00", "fridays 4:00", "every 1441m"} {
			if _, err := Parse(s); !errors.Is(err, ErrSchedule) {
				t.Errorf("Parse(%q) = %v, want ErrSchedule", s, err)
			}
		}
	})

	t.Run("timers.10 the latest missed slot fires once, or is skipped when over half an interval late", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name     string
			schedule string
			due, now string
			slot     string
			fire     bool
			next     string
		}{
			{"on time", "daily 08:30", "2026-12-04 08:30", "2026-12-04 08:30", "2026-12-04 08:30", true, "2026-12-05 08:30"},
			{"three days missed, an hour late", "daily 08:30", "2026-12-01 08:30", "2026-12-04 09:30", "2026-12-04 08:30", true, "2026-12-05 08:30"},
			{"over half a day late", "daily 08:30", "2026-12-04 08:30", "2026-12-04 20:31", "2026-12-04 08:30", false, "2026-12-05 08:30"},
			{"every 10m, 26 minutes missed", "every 10m", "2026-12-04 08:00", "2026-12-04 08:26", "2026-12-04 08:20", false, "2026-12-04 08:30"},
			{"daily, exactly half a day late", "daily 08:30", "2026-12-04 08:30", "2026-12-04 20:30", "2026-12-04 08:30", true, "2026-12-05 08:30"},
			{"every 10m, exactly 5 minutes late", "every 10m", "2026-12-04 08:00", "2026-12-04 08:05", "2026-12-04 08:00", true, "2026-12-04 08:10"},
			{"every 1440m, exactly 12 hours late", "every 1440m", "2026-12-04 08:00", "2026-12-04 20:00", "2026-12-04 08:00", true, "2026-12-05 08:00"},
			{"every 10m, 4 minutes late", "every 10m", "2026-12-04 08:00", "2026-12-04 08:04", "2026-12-04 08:00", true, "2026-12-04 08:10"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				s, err := Parse(tt.schedule)
				if err != nil {
					t.Fatal(err)
				}
				slot, fire, next := s.Due(at(tokyo, tt.due), at(tokyo, tt.now), tokyo)
				if !slot.Equal(at(tokyo, tt.slot)) || fire != tt.fire || !next.Equal(at(tokyo, tt.next)) {
					t.Errorf("Due = %s %v %s, want %s %v %s", slot.In(tokyo).Format("01-02 15:04"), fire,
						next.In(tokyo).Format("01-02 15:04"), tt.slot, tt.fire, tt.next)
				}
			})
		}
	})
}
