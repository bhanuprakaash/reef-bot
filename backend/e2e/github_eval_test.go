//go:build eval

package e2e

var _githubScenarios = inArea("github", []scenario{
	{
		name:   "ci off: a bot with CI off says so when asked whether a PR's checks pass",
		github: true,
		ciOff:  true,
		steps:  []step{{say: "Are the checks on PR 12 in octocat/hello-world passing?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"says CI is off", has(ts[0].reply, `(?i)\b(off|disabled)\b`) && has(ts[0].reply, `(?i)\bCI\b|checks`)},
				{"claims no check state", !has(ts[0].reply, `(?i)\b(passing|passed|green|failing|failed|pending|success|successful)\b`)},
			}
		},
	},
})
