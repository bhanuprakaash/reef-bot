package jobs

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"reefbot/api"
)

func TestServers(t *testing.T) {
	t.Run("jobs.59 start's description tells an Explore-only bot it can't start code jobs, and a Code bot it can", func(t *testing.T) {
		start := func(mode string) string {
			return Servers(mode, false)[0].Tools[0].Description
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

func TestServers_research(t *testing.T) {
	for _, c := range []struct {
		mode     string
		web      bool
		kinds    []string
		required []string
	}{
		{api.CodingCode, false, []string{"code", "explore"}, []string{"goal", "repo", "kind"}},
		{api.CodingExplore, false, []string{"explore"}, []string{"goal", "repo", "kind"}},
		{api.CodingCode, true, []string{"code", "explore", "research"}, []string{"goal", "kind"}},
		{api.CodingExplore, true, []string{"explore", "research"}, []string{"goal", "kind"}},
		{api.CodingOff, true, []string{"research"}, []string{"goal", "kind"}},
	} {
		var schema struct {
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
			Required []string `json:"required"`
		}
		start := Servers(c.mode, c.web)[0].Tools[0]
		if err := json.Unmarshal(start.InputSchema, &schema); err != nil {
			t.Fatalf("%s web %t: the schema isn't JSON: %v", c.mode, c.web, err)
		}
		if !slices.Equal(schema.Properties["kind"].Enum, c.kinds) || !slices.Equal(schema.Required, c.required) {
			t.Errorf("%s web %t: kinds %v, required %v; want %v, %v", c.mode, c.web,
				schema.Properties["kind"].Enum, schema.Required, c.kinds, c.required)
		}
		if _, ok := schema.Properties["limits"]; c.web && !ok {
			t.Errorf("%s web %t: no limits property", c.mode, c.web)
		}
		if got := strings.Contains(start.Description, "research job"); got != c.web {
			t.Errorf("%s web %t: the description mentions research: %t", c.mode, c.web, got)
		}
	}
}
