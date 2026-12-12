package prompt

import (
	"testing"
	"time"

	"reefbot/store"
)

func TestResumes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	grown := func(ended time.Duration, base, tokens int, date string) store.Last {
		return store.Last{
			Session: store.Session{ID: "s1", Base: base, Tokens: tokens, Date: date, System: "p1"},
			EndedAt: now.Add(-ended),
		}
	}
	committed := func(ended time.Duration, tokens int, date string) store.Last {
		return grown(ended, 0, tokens, date)
	}
	tests := []struct {
		name string
		give store.Last
		want bool
	}{
		{"just under 60 minutes", committed(59*time.Minute+59*time.Second, 1, "2026-12-04"), true},
		{"60 minutes", committed(60*time.Minute, 1, "2026-12-04"), false},
		{"over 60 minutes", committed(61*time.Minute, 1, "2026-12-04"), false},
		{"growth of 35,000 over the first call", grown(time.Minute, 10_000, 45_000, "2026-12-04"), true},
		{"growth of 35,001 over the first call", grown(time.Minute, 10_000, 45_001, "2026-12-04"), false},
		{"80,000 tokens", grown(time.Minute, 50_000, 80_000, "2026-12-04"), true},
		{"80,001 tokens", grown(time.Minute, 50_000, 80_001, "2026-12-04"), false},
		{"35,000 tokens with no first call known", committed(time.Minute, 35_000, "2026-12-04"), true},
		{"35,001 tokens with no first call known", committed(time.Minute, 35_001, "2026-12-04"), false},
		{"same date", committed(time.Minute, 1, "2026-12-04"), true},
		{"another date in the same zone", committed(time.Minute, 1, "2026-12-03"), false},
		{"no last run", store.Last{}, false},
		{"another system prompt", store.Last{Session: store.Session{ID: "s1", Tokens: 1,
			Date: "2026-12-04", System: "p0"}, EndedAt: now.Add(-time.Minute)}, false},
		{"last run failed", store.Last{EndedAt: now.Add(-time.Minute)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := resumes(tt.give, now, "2026-12-04", "p1"); got != tt.want {
				t.Errorf("resumes = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestStamp holds [Now: …] to its format: "Thu, Dec 3, 2026, 16:46 UTC (UTC)", with UTC, North
// American abbreviations (EST, PDT, HST), else GMT and the offset (GMT+5:30).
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
			if got := Stamp(tt.at, loc); got != tt.want {
				t.Errorf("stamp = %q, want %q", got, tt.want)
			}
		})
	}
}
