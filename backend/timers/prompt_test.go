package timers

import (
	"strings"
	"testing"

	"reefbot/api"
	"reefbot/store"
)

func TestPrompt_quiet(t *testing.T) {
	t.Run("briefs.42 a daily or weekly routine is told to say when nothing is new, an every Nm one and a follow-up to finish without a word", func(t *testing.T) {
		for _, c := range []struct {
			kind, schedule string
			says           bool
		}{
			{api.TimerRoutine, "daily 10:30", true},
			{api.TimerRoutine, "weekdays 10:30", true},
			{api.TimerRoutine, "fridays 10:30", true},
			{api.TimerRoutine, "every 15m", false},
			{api.TimerFollowup, "", false},
		} {
			got := Prompt("Sam", store.Fire{Kind: c.kind, Name: "x", Schedule: c.schedule, Prompt: "Read Slack."}, "", nil)
			says := strings.Contains(got, "if nothing changed, tell them that in one short line")
			quiet := strings.Contains(got, "if nothing changed, finish without calling it")
			if says != c.says || quiet == c.says {
				t.Errorf("%s %q is told %q, want to say a quiet run: %v", c.kind, c.schedule, got, c.says)
			}
		}
	})
}
