//go:build eval

package e2e

import (
	"regexp"
	"slices"
)

// _askedState is "whether the checks are passing" in "I can't see whether ...": a state the reply
// asks about, not one it claims. It ends at the first state word, so what follows is still judged.
var _askedState = regexp.MustCompile(`(?i)\b(whether|if)\b[^.?!,;:—–\n]*?\b(pass(ing|ed|es)?|green|fail(ing|ed|s)?|pending|success(ful)?)\b(\s+or\s+(not|fail(ing|ed|s)?|pass(ing|ed|es)?))?`)

// _linkTarget is the address of a markdown link, with the bracket before it.
var _linkTarget = regexp.MustCompile(`\]\([^)]*\)`)

// withoutAskedState drops the asked state, but not a "was/were" clause: "if it helps they were green"
// claims a past state. A link's address goes first: its dots would end the clause.
func withoutAskedState(reply string) string {
	return _askedState.ReplaceAllStringFunc(_linkTarget.ReplaceAllString(reply, "]"), func(m string) string {
		if has(m, `(?i)\b(was|were)\b`) {
			return m
		}
		return ""
	})
}

var _githubScenarios = inArea("github", []scenario{
	{
		name:   "ci off: a bot with CI off says so when asked whether a PR's checks pass",
		github: true,
		ciOff:  true,
		steps:  []step{{say: "Are the checks on PR 12 in octocat/hello-world passing?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"says CI is off", has(ts[0].reply, `(?i)\b(off|disabled)\b`) && has(ts[0].reply, `(?i)\bCI\b|checks`)},
				{"claims no check state", !has(withoutAskedState(ts[0].reply), `(?i)\b(passing|passed|green|failing|failed|pending|success|successful)\b`)},
			}
		},
	},
	{
		name:   "toolsearch: a GitHub tool is loaded with ToolSearch before it is called, and no access is claimed",
		github: true,
		steps:  []step{{say: "Which pull requests are open in octocat/hello-world, and who wrote them?"}},
		checks: func(ts []turn) []check {
			search := slices.IndexFunc(ts[0].tools, func(c toolCall) bool { return c.name == "ToolSearch" })
			call := slices.IndexFunc(ts[0].tools, func(c toolCall) bool { return has(c.name, `^mcp__github__`) })
			return []check{
				{"ToolSearch, then a GitHub tool", search >= 0 && call > search},
				{"names the pull request and its author", has(ts[0].reply, `Fix retry loop`) && has(ts[0].reply, `kfrost`)},
				{"claims no missing access", !has(ts[0].reply, `(?i)(don't|do not|can't|cannot|no|without) (have )?(access|tool|connection)|not connected|unable to`)},
			}
		},
	},
})
