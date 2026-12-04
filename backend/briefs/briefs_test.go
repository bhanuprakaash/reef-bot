package briefs

import (
	"slices"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/store"
)

func TestLines(t *testing.T) {
	t.Parallel()
	due := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC) // 9:00 in Tokyo, 19:00 the day before in New York
	for _, c := range []struct {
		name  string
		brief store.Brief
		zone  string
		want  []string
	}{
		{"on time", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(5 * time.Minute)}, "Asia/Tokyo", []string{}},
		{"late, in Tokyo", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(9*time.Hour + 30*time.Minute)}, "Asia/Tokyo",
			[]string{"Late: due 9:00, your Mac was asleep."}},
		{"late, in New York", store.Brief{Kind: api.TimerRoutine, Due: due.Add(30 * time.Minute), Fired: due.Add(2 * time.Hour)}, "America/New_York",
			[]string{"Late: due 19:30, your Mac was asleep."}},
		{"failed", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Failed: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it; the next brief will."}},
		{"half read", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due, Half: []string{"slack", "gmail"}}, "Asia/Tokyo",
			[]string{"Slack and Gmail had more than I read this time; the next brief picks up the rest."}},
		{"failed and half read of one source says only failed", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due,
			Failed: []string{"slack"}, Half: []string{"slack"}}, "Asia/Tokyo",
			[]string{"Couldn't read Slack this time, so this doesn't cover it; the next brief will."}},
		{"late, then failed, then half read", store.Brief{Kind: api.TimerRoutine, Due: due, Fired: due.Add(time.Hour),
			Failed: []string{"slack"}, Half: []string{"gmail"}}, "Asia/Tokyo",
			[]string{
				"Late: due 9:00, your Mac was asleep.",
				"Couldn't read Slack this time, so this doesn't cover it; the next brief will.",
				"Gmail had more than I read this time; the next brief picks up the rest.",
			}},
		{"a follow-up has none", store.Brief{Kind: api.TimerFollowup, Due: due, Fired: due.Add(time.Hour),
			Failed: []string{"slack"}, Half: []string{"gmail"}}, "Asia/Tokyo", []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := Lines(c.brief, c.zone); !slices.Equal(got, c.want) {
				t.Errorf("lines %q, want %q", got, c.want)
			}
		})
	}
}
