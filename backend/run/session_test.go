package run

import (
	"testing"
	"time"
)

// TestStamp holds [Now: …] to what the mock-up's Intl.DateTimeFormat writes for the same instant
// (Node, en-US): UTC, North American abbreviations, else GMT and the offset.
func TestStamp(t *testing.T) {
	t.Parallel()
	winter := time.Date(2026, 12, 3, 16, 46, 7, 0, time.UTC)
	summer := time.Date(2026, 7, 15, 3, 5, 0, 0, time.UTC)
	tests := []struct {
		zone string
		at   time.Time
		want string
	}{
		{"UTC", winter, "Thu, Dec 3, 2026, 16:46 UTC (UTC)"},
		{"Asia/Kolkata", winter, "Thu, Dec 3, 2026, 22:16 GMT+5:30 (Asia/Kolkata)"},
		{"Asia/Kathmandu", winter, "Thu, Dec 3, 2026, 22:31 GMT+5:45 (Asia/Kathmandu)"},
		{"Asia/Tokyo", winter, "Fri, Dec 4, 2026, 01:46 GMT+9 (Asia/Tokyo)"},
		{"America/New_York", winter, "Thu, Dec 3, 2026, 11:46 EST (America/New_York)"},
		{"America/New_York", summer, "Tue, Jul 14, 2026, 23:05 EDT (America/New_York)"},
		{"America/Los_Angeles", winter, "Thu, Dec 3, 2026, 08:46 PST (America/Los_Angeles)"},
		{"America/St_Johns", winter, "Thu, Dec 3, 2026, 13:16 GMT-3:30 (America/St_Johns)"},
		{"Pacific/Honolulu", winter, "Thu, Dec 3, 2026, 06:46 HST (Pacific/Honolulu)"},
		{"Pacific/Pago_Pago", winter, "Thu, Dec 3, 2026, 05:46 GMT-11 (Pacific/Pago_Pago)"},
		{"Europe/London", winter, "Thu, Dec 3, 2026, 16:46 GMT (Europe/London)"},
		{"Europe/London", summer, "Wed, Jul 15, 2026, 04:05 GMT+1 (Europe/London)"},
		{"Australia/Sydney", winter, "Fri, Dec 4, 2026, 03:46 GMT+11 (Australia/Sydney)"},
	}
	for _, tt := range tests {
		t.Run(tt.zone+" "+tt.at.Month().String(), func(t *testing.T) {
			t.Parallel()
			loc, err := time.LoadLocation(tt.zone)
			if err != nil {
				t.Fatal(err)
			}
			if got := stamp(tt.at, loc); got != tt.want {
				t.Errorf("stamp = %q, want %q", got, tt.want)
			}
		})
	}
}
