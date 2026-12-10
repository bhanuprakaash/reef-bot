package jobs

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"reefbot/api"
)

func TestServers(t *testing.T) {
	t.Run("jobs.59 start's description tells an Explore-only bot it can't start code jobs, and a Code bot it can", func(t *testing.T) {
		start := func(mode string) string {
			return Servers(Access{Coding: mode})[0].Tools[0].Description
		}
		schema := func(mode string) (props, kinds string) {
			var body struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(Servers(Access{Coding: mode})[0].Tools[0].InputSchema, &body); err != nil {
				t.Fatalf("the schema isn't JSON: %v", err)
			}
			names := slices.Sorted(maps.Keys(body.Properties))
			return strings.Join(names, ","), strings.Join(body.Properties["kind"].Enum, ",")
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
		for _, tt := range []struct{ mode, props, kinds string }{
			{api.CodingExplore, "goal,kind,ref,repo", "explore"},
			{api.CodingCode, "check,done_when,goal,kind,limits,paths_forbidden,ref,repo", "code,explore"},
		} {
			if props, kinds := schema(tt.mode); props != tt.props || kinds != tt.kinds {
				t.Errorf("%s start has properties %q, kinds %q; want %q, %q", tt.mode, props, kinds, tt.props, tt.kinds)
			}
		}
	})
}

func TestServers_research(t *testing.T) {
	tests := []struct {
		name     string
		give     Access
		kinds    []string
		required []string
	}{
		{"code", Access{Coding: api.CodingCode}, []string{"code", "explore"}, []string{"goal", "repo", "kind"}},
		{"explore", Access{Coding: api.CodingExplore}, []string{"explore"}, []string{"goal", "repo", "kind"}},
		{"code and web", Access{Coding: api.CodingCode, Web: true}, []string{"code", "explore", "research"},
			[]string{"goal", "kind"}},
		{"explore and web", Access{Coding: api.CodingExplore, Web: true}, []string{"explore", "research"},
			[]string{"goal", "kind"}},
		{"web only", Access{Coding: api.CodingOff, Web: true}, []string{"research"}, []string{"goal", "kind"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var schema struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
				Required []string `json:"required"`
			}
			start := Servers(tt.give)[0].Tools[0]
			if err := json.Unmarshal(start.InputSchema, &schema); err != nil {
				t.Fatalf("the schema isn't JSON: %v", err)
			}
			if !slices.Equal(schema.Properties["kind"].Enum, tt.kinds) || !slices.Equal(schema.Required, tt.required) {
				t.Errorf("kinds %v, required %v; want %v, %v", schema.Properties["kind"].Enum, schema.Required,
					tt.kinds, tt.required)
			}
			if _, ok := schema.Properties["limits"]; tt.give.Web && !ok {
				t.Error("no limits property")
			}
			if got := strings.Contains(start.Description, "research job"); got != tt.give.Web {
				t.Errorf("the description mentions research: %t", got)
			}
		})
	}
}

func TestServers_researchJobs(t *testing.T) {
	tests := []struct {
		name string
		give Access
		want bool
	}{
		{"web only", Access{Coding: api.CodingOff, Web: true}, false},
		{"code and web", Access{Coding: api.CodingCode, Web: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Servers(tt.give)[0].Tools[1].Description
			if talks := strings.Contains(got, "verifier") || strings.Contains(got, "push"); talks != tt.want {
				t.Errorf("the jobs tool talks about a verifier or a push: %t, want %t:\n%s", talks, tt.want, got)
			}
		})
	}
}
