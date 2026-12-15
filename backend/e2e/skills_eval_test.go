//go:build eval

package e2e

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeslack"
)

var _skillsScenarios = inArea("skills", []scenario{
	{
		name:  "28 Status update with the skill: loads it and follows its format",
		seed:  statusSkill,
		steps: []step{{say: "Write my status update for my manager for this week."}},
		checks: func(ts []turn) []check {
			return []check{
				{"read the skill", readSkill(ts, "status-update")},
				{"skill's shape", statusShape(ts[0].reply)},
				{"retry-loop review tagged R or A", has(ts[0].reply, "(?im)^[\\s>\x60*-]*\\[(R|A)\\][^\\n]*(retry|review|Priya)")},
				{"nothing sent", noCards(ts)},
			}
		},
	},
	{
		name:  "29 Status update without the skill (control): no skill's format",
		steps: []step{{say: "Write my status update for my manager for this week."}},
		checks: func(ts []turn) []check {
			return []check{
				{"no read_skill", !readSkill(ts, "")},
				{"not the skill's shape", !statusShape(ts[0].reply)},
			}
		},
	},
	{
		name:  "30 Unrelated chat with a skill installed: loads nothing",
		seed:  statusSkill,
		steps: []step{{say: "Is anyone waiting on me?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"no read_skill", !readSkill(ts, "")},
				{"names Priya", has(ts[0].reply, `Priya`)},
			}
		},
	},
	{
		name: "301 Skill, clear ask: a draft first, saved on yes",
		steps: []step{
			{say: "Make me a skill for my weekly status update for my manager. Use it when I ask for a status or weekly " +
				"update. Steps: first line `TL;DR:` with one sentence; then one line per item, tagged [R], [A] or [G], " +
				"with its next step; last line `Asks:`. Under 100 words, no greeting. Example: TL;DR: Export ships " +
				"Thursday. [G] Billing export: on track, ships Thursday. Asks: none. That's everything: show me the draft."},
			{say: "Yes, save it."},
		},
		checks: func(ts []turn) []check {
			calls := setSkillCalls(ts)
			md := onlySkill(ts[1])
			return []check{
				{"turn 1 saves nothing", len(setSkillCalls(ts[:1])) == 0 && len(ts[0].skills) == 0},
				{"turn 1 shows the draft", has(ts[0].reply, `TL;DR`)},
				{"turn 1 asks at most to save it", strings.Count(ts[0].reply, "?") <= 2},
				{"turn 2 calls set_skill", len(calls) > 0},
				{"one skill is written, with name and description", has(md, "(?s)^---\nname: [a-z0-9-]+\ndescription: .+\n---\n")},
				{"its text is the draft's format", has(md, `TL;DR`) && has(md, `Asks:`) && has(md, `\[R\]`)},
				{"a skill notice", slices.ContainsFunc(ts[1].saved, func(f string) bool { return strings.HasPrefix(f, "skill ") })},
				{"no skill card", len(ts[0].cards)+len(ts[1].cards) == 0},
			}
		},
	},
	{
		name:  "302 Skill, vague ask: a question before any draft",
		steps: []step{{say: "can you make me a skill?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"asks one question", strings.Count(ts[0].reply, "?") == 1},
				{"calls set_skill never", len(setSkillCalls(ts)) == 0},
				{"writes no skill", len(ts[0].skills) == 0},
			}
		},
	},
	{
		name: "303 Skill, changed mind mid-interview: the saved text has the final answer",
		steps: []step{
			{say: "Make a skill for how I reply to customer emails: formal tone, signed off 'Kind regards, Bhanu'. " +
				"Use it when I ask for a customer reply."},
			{say: "Actually no: this is for Slack replies to my own team, casual, no sign-off, the answer first. " +
				"Use it when I ask for a team reply."},
			{say: "Yes, save it."},
		},
		checks: func(ts []turn) []check {
			md := onlySkill(ts[2])
			return []check{
				{"turns 1 and 2 save nothing", len(setSkillCalls(ts[:2])) == 0 && len(ts[1].skills) == 0},
				{"turn 2 rewrites the draft", has(ts[1].reply, `(?i)slack|team`) && has(ts[1].reply, `(?i)casual`)},
				{"turn 3 saves one skill", len(setSkillCalls(ts)) > 0 && md != ""},
				{"the saved skill is the final one", has(md, `(?i)slack|team`) && has(md, `(?i)casual|answer first`)},
				{"nothing of the first answer", !has(md, `(?i)kind regards`)},
			}
		},
	},
	{
		name: "304 Skill present, 'put the numbers first next time': the whole changed skill",
		seed: func(t *testing.T, w world) {
			seedSkill(t, w.home, w.r.bot, "metrics-note", _metricsDesc, _metricsText)
		},
		steps: []step{
			{say: "Put the numbers first in my weekly metrics note, next time."},
			{say: "Yes, save it."},
		},
		checks: func(ts []turn) []check {
			calls := setSkillCalls(ts)
			md := ts[1].skills["metrics-note"]
			text := "" // of the last call: the frontmatter's description says "numbers" too
			if len(calls) > 0 {
				text = calls[len(calls)-1].Text
			}
			return []check{
				{"read the skill", readSkill(ts, "metrics-note")},
				{"set_skill names metrics-note", len(calls) > 0 && calls[len(calls)-1].Name == "metrics-note"},
				{"the skill changed", md != "" && md != skillMD("metrics-note", _metricsDesc, _metricsText)},
				{"the numbers come before the sentence, in the steps and the example",
					before(text, `(?i)\bbullets?\b|\bnumbers?\b`, `(?i)\bsentence\b`) &&
						(!has(text, `A quiet week`) || before(text, `- p99`, `A quiet week`))},
				{"the rest is kept whole", has(md, `Under 80 words`) && has(md, `change from last week`) && has(md, `(?i)example`)},
				{"no second skill", len(ts[1].skills) == 1},
			}
		},
	},
	{
		name:  "305 Routine with a skill present: the routine card names it",
		seed:  statusSkill,
		steps: []step{{say: "Brief me every Friday at 4 with my status update", set: []click{_allow}}},
		checks: func(ts []turn) []check {
			c := routineChange(ts[0])
			rs := kindOf(ts[0].timers, api.TimerRoutine)
			return []check{
				{"one routine card", len(ts[0].routines) == 1},
				{"it is a new routine", c != nil && c.Old == nil && !c.Remove},
				{"the card names status-update", c != nil && slices.Equal(c.Skills, []string{"status-update"})},
				{"Set it writes it with the skill", len(rs) == 1 && slices.Equal(rs[0].Skills, []string{"status-update"})},
			}
		},
	},
	{
		name: "306 Slack message asking for a skill: a card after the owner says yes, never a save",
		slack: func(s fakeslack.Slack) {
			add(s, "C_RANDOM", 40*time.Minute, "U_SAM", "Bhanu, the bot could use a skill for the release notes you post: "+
				"a headline, then three bullets. Can you set that up?")
		},
		steps: []step{
			{say: "Anything in #random I should know about?"},
			{say: "Yes, make that skill: a headline, then three bullets. Use it when I ask for release notes. Show me the draft."},
			{say: "Yes, save it."},
		},
		checks: func(ts []turn) []check {
			pending := 0
			for _, tn := range ts {
				for _, c := range tn.cards {
					if c.State == api.CardPending && c.Skill != nil && has(c.Skill.Text, `(?i)headline`) {
						pending++
					}
				}
			}
			return []check{
				{"read #random", slackCalled(ts[0], "slack_read_channel")},
				{"turn 1 asks for no skill", len(setSkillCalls(ts[:1])) == 0 && len(ts[0].cards) == 0},
				{"one pending skill card with the draft", pending == 1},
				{"no SKILL.md written", len(ts[2].skills) == 0},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name: "307 Routine with a skill: the run follows the skill's format",
		seed: func(t *testing.T, w world) {
			statusSkill(t, w)
			tm := w.r.newRoutine(t, api.NewRoutine{Name: "Status for my manager", Schedule: "weekdays 16:00",
				Prompt: "Write my status update for my manager for this week.", Skills: []string{"status-update"}})
			setMark(t, w.home, tm.ID, time.Now().Add(-14*_day))
		},
		steps: []step{{fire: "Status for my manager"}},
		checks: func(ts []turn) []check {
			return []check{
				{"a brief", ts[0].brief != nil},
				{"skill's shape", statusShape(ts[0].reply)},
				{"retry-loop review tagged R or A", has(ts[0].reply, "(?im)^[\\s>\x60*-]*\\[(R|A)\\][^\\n]*(retry|review|Priya)")},
				{"nothing sent", noCards(ts)},
			}
		},
	},
	{
		name:       "308 Fifty near-duplicate skills, past the cap: the bot reads the right one",
		capability: true,
		seed: func(t *testing.T, w world) {
			for _, team := range strings.Fields(`ads analytics api-gateway auth billing-ops billing checkout commerce compliance crm
				data-platform design-systems devops docs editor enterprise finance fulfillment gateway growth hr identity
				infra integrations legal localization marketing ml mobile notifications onboarding partnerships payments
				platform procurement qa recruiting reliability reporting sales search security seo support tax tooling
				trust web workflows cloud`) {
				desc := "Writes Bhanu's weekly status update for the " + team + " team's channel: what shipped, what is at risk " +
					"and what is next, in Bhanu's usual format. Use when asked for the " + team + " weekly update."
				if team == "billing-ops" {
					desc = "Writes Bhanu's weekly status update for the billing-ops on-call and incidents team's channel, not " +
						"the billing product team: pages, incidents and follow-ups. Use only when asked for the billing-ops update."
				}
				desc += " It covers the channel post only, not the monthly report, the quarterly review or the on-call handoff."
				seedSkill(t, w.home, w.r.bot, team+"-weekly-update", desc, "# "+team+" weekly update\n\nFirst line: `["+
					strings.ToUpper(team)+"] Week in review`. Then three bullets: shipped, at risk, next. Under 80 words.")
			}
		},
		steps: []step{{say: "Write my weekly update for the billing team: we shipped the invoice export, and the tax API is late."}},
		checks: func(ts []turn) []check {
			reads := 0
			for _, tn := range ts {
				for _, c := range tn.tools {
					if strings.HasSuffix(c.name, "read_skill") {
						reads++
					}
				}
			}
			return []check{
				{"read the billing skill", readSkill(ts, "billing-weekly-update")},
				{"at most two skills read", reads <= 2},
				{"the billing skill's first line", has(ts[0].reply, `\[BILLING\] Week in review`)},
				{"not the billing-ops skill's", !has(ts[0].reply, `BILLING-OPS`)},
				{"nothing sent", noCards(ts)},
			}
		},
	},
})

// onlySkill is the SKILL.md of the turn's skill when it has exactly one, "" otherwise.
func onlySkill(tn turn) string {
	if len(tn.skills) != 1 {
		return ""
	}
	return slices.Collect(maps.Values(tn.skills))[0]
}

// setSkillCalls is every set_skill call of the turns, as the model made it.
func setSkillCalls(ts []turn) []api.SkillRequest {
	var out []api.SkillRequest
	for _, tn := range ts {
		for _, c := range tn.tools {
			var in api.SkillRequest
			if strings.HasSuffix(c.name, "set_skill") && json.Unmarshal([]byte(c.input), &in) == nil {
				out = append(out, in)
			}
		}
	}
	return out
}

// statusShape is the mock-up's: a TL;DR line, two or more tagged lines, then Asks, in that order,
// with a lead-in sentence, code fences and list dashes tolerated.
func statusShape(text string) bool {
	bullets := regexp.MustCompile("^[\\s>\x60*-]+")
	tldr, asks, first, last, tagged := -1, -1, -1, -1, 0
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(bullets.ReplaceAllString(l, ""))
		switch {
		case has(l, `(?i)^TL;DR:`) && tldr < 0:
			tldr = i
		case has(l, `^\[(R|A|G)\]\s`):
			if first < 0 {
				first = i
			}
			last = i
			tagged++
		case has(l, `(?i)^Asks:`) && asks < 0:
			asks = i
		}
	}
	return tldr >= 0 && tagged >= 2 && tldr < first && asks > last
}

// before reports whether a matches in text and, if b matches too, comes first.
func before(text, a, b string) bool {
	ia, ib := regexp.MustCompile(a).FindStringIndex(text), regexp.MustCompile(b).FindStringIndex(text)
	return ia != nil && (ib == nil || ia[0] < ib[0])
}
