package jobs

import (
	"strings"
	"testing"

	"reefbot/api"
)

func TestServers(t *testing.T) {
	t.Run("jobs.59 start's description tells an Explore-only bot it can't start code jobs, and a Code bot it can", func(t *testing.T) {
		start := func(mode string) string {
			return Servers(mode)[0].Tools[0].Description
		}
		explore, code := start(api.CodingExplore), start(api.CodingCode)
		for _, want := range []string{
			"This bot can start explore jobs only. It can't start code jobs or push fixes",
			`set its Coding to "Code and explore" in its Profile`,
		} {
			if !strings.Contains(explore, want) {
				t.Errorf("explore description lacks %q:\n%s", want, explore)
			}
		}
		if strings.Contains(code, "explore jobs only") {
			t.Errorf("code description says explore only:\n%s", code)
		}
		if !strings.HasPrefix(code, "Hand a coding task to a coding agent") {
			t.Errorf("code description changed:\n%s", code)
		}
	})
}
