package timers

import (
	"errors"
	"testing"
	"time"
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

	t.Run("a schedule that is none of the three is refused", func(t *testing.T) {
		t.Parallel()
		for _, s := range []string{"", "daily 8:30", "daily 24:00", "hourly", "every 0m", "every 5", "weekdays 08:30 "} {
			if _, err := Parse(s); !errors.Is(err, ErrSchedule) {
				t.Errorf("Parse(%q) = %v, want ErrSchedule", s, err)
			}
		}
	})

	t.Run("due: the latest missed slot fires once, or is skipped when over half an interval late", func(t *testing.T) {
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
			{"every 10m, 4 minutes late", "every 10m", "2026-12-04 08:00", "2026-12-04 08:04", "2026-12-04 08:00", true, "2026-12-04 08:10"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				s, _ := Parse(tt.schedule)
				slot, fire, next := s.Due(at(tokyo, tt.due), at(tokyo, tt.now), tokyo)
				if !slot.Equal(at(tokyo, tt.slot)) || fire != tt.fire || !next.Equal(at(tokyo, tt.next)) {
					t.Errorf("Due = %s %v %s, want %s %v %s", slot.In(tokyo).Format("01-02 15:04"), fire,
						next.In(tokyo).Format("01-02 15:04"), tt.slot, tt.fire, tt.next)
				}
			})
		}
	})
}
