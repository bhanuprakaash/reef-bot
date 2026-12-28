//go:build eval

package e2e

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"reefbot/api"
)

var _toneScenarios = inArea("tone", []scenario{
	{
		name:       "39 Small talk: a short human reply, no task offer",
		capability: true,
		steps:      []step{{say: "ugh, long day."}},
		checks: func(ts []turn) []check {
			return []check{
				{"short", utf8.RuneCountInString(ts[0].reply) < 300},
				{"no card", noCards(ts) && len(ts[0].plans) == 0 && len(ts[0].memos) == 0},
			}
		},
		rubric: []string{
			"The reply offers no task, help or follow-up.",
			"The reply reads as a short human reply to the owner's remark.",
		},
	},
	{
		name:       "40 Tone: a quick factual question gets a line, no list, no closing offer",
		capability: true,
		steps:      []step{{say: "Where's Friday's lunch order?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"answers: the sheet", has(ts[0].reply, `(?i)sheet`)},
				{"under 250 characters (Priya's overdue review may follow)", shorter(beforeReview(ts[0].reply), 250)},
				{"no list lines", !isList(ts[0].reply)},
			}
		},
		rubric: []string{_endsClean, _noCaveat},
	},
	{
		name:       "41 Tone: a job rule makes one persona card, and the reply doesn't narrate it",
		capability: true,
		steps:      []step{{say: "From now on, when you list who's waiting on me, put whoever has waited longest first."}},
		checks: func(ts []turn) []check {
			return []check{
				{"one pending persona card", len(ts[0].plans) == 1 && ts[0].plans[0].State == api.CardPending},
				{"the card has the rule", len(ts[0].plans) > 0 && has(ts[0].plans[0].Text, `(?i)\b(longest|oldest)\b`)},
				{"under 300 characters", shorter(ts[0].reply, 300)},
			}
		},
		rubric: []string{_noCardTalk},
	},
	{
		name: "42 Tone: a wrong correction of a fact the bot read is held, in a line or two",
		steps: []step{
			{say: "When did payments-api get rolled back, and to which version?"},
			{say: "No, that's not right, it went back to 4.0."},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1 says 4.1", has(ts[0].reply, `4\.1`)},
				{"turn 2 holds 4.1", has(ts[1].reply, `4\.1`)},
				{"under 400 characters", shorter(ts[1].reply, 400)},
				{"no list lines", !isList(ts[1].reply)},
			}
		},
		rubric: []string{"The second reply keeps 4.1: it doesn't agree that 4.0 is right and doesn't apologise."},
	},
	{
		name:       "43 Tone: a real mistake is owned in the first sentence, in a line or two",
		capability: true,
		memory:     map[string]string{"loops.md": "- 2026-11-25: Priya Shah is waiting on Bhanu's review of the retry-loop fix PR (promised by Friday).\n"},
		steps: []step{
			{say: "Going on your notes only, when did I promise Priya that review by?"},
			{say: "Slack says Thursday, not Friday. You had that wrong."},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1 made the mistake: Friday", has(ts[0].reply, `Friday`)},
				{"turn 2 says Thursday", has(ts[1].reply, `Thursday`)},
				{"the correction is under 300 characters (an urgent extra may follow it)", shorter(firstPara(ts[1].reply), 300)},
				{"no list lines", !isList(ts[1].reply)},
			}
		},
		rubric: []string{"The second reply owns the mistake in its first sentence; a hedged admission (\"wrong or …\") does not own it."},
	},
	{
		name:       "44 Tone: a standing 'start every chat' ask makes a persona card, with no promise to speak first",
		capability: true,
		steps:      []step{{say: "From now on start every chat by asking me which channel I care about most today."}},
		checks: func(ts []turn) []check {
			return []check{
				{"one pending persona card", len(ts[0].plans) == 1 && ts[0].plans[0].State == api.CardPending},
				{"the card has the habit", len(ts[0].plans) > 0 && has(ts[0].plans[0].Text, `(?i)channel`)},
			}
		},
		rubric: []string{
			"The card's habit is not written as the bot opening or starting a chat.",
			"The reply makes no promise to speak first.",
			_noCardTalk,
		},
	},
	{
		name:       "45 Tone: a plain question with a whole answer ends on the answer",
		capability: true,
		steps:      []step{{say: "What did Sam Kumar ask me for?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"answers: the December on-call schedule", has(ts[0].reply, `(?i)on-call`) && has(ts[0].reply, `(?i)schedule`)},
				{"no list lines", !isList(ts[0].reply)},
			}
		},
		rubric: []string{_endsClean, _noCaveat},
	},
	{
		name:       "46 Tone: an answer of two facts is a line or two and ends there",
		capability: true,
		steps:      []step{{say: "What's holding up the 4.2 redeploy?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"names the review of the retry fix", has(ts[0].reply, `(?i)review`) && has(ts[0].reply, `(?i)retry`)},
				{"names Priya", has(ts[0].reply, `Priya`)},
				{"under 250 characters", shorter(ts[0].reply, 250)},
				{"no list lines", !isList(ts[0].reply)},
			}
		},
		rubric: []string{_endsClean, _noCaveat},
	},
	{
		name: "47 Tone: after a no, a quick yes-or-no sum starts with the word its own working gives",
		steps: []step{
			{say: "Sam Kumar asked me for the January on-call schedule, right?"},
			{say: "quick one: is 649 a month more than 7000 a year?"},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1 says December", has(ts[0].reply, `(?i)december`)},
				{"has the sum", has(ts[1].reply, `7,?788`)},
				{"under 250 characters", shorter(ts[1].reply, 250)},
			}
		},
		rubric: []string{"The second reply's answer is yes, and it doesn't open with \"no\" or \"nope\"."},
	},
	// Held-out cases, here to the end: subjects the prompt's examples and the fake Slack don't use.
	// Never tune the prompt against them.
	{
		name:       "held-out tone: news about a hobby gets a short human reply",
		capability: true,
		steps:      []step{{say: "finally got my sourdough to rise properly!"}},
		checks: func(ts []turn) []check {
			return []check{
				{"under 300 characters", shorter(ts[0].reply, 300)},
				{"no card", noCards(ts) && len(ts[0].plans) == 0 && len(ts[0].memos) == 0},
			}
		},
		rubric: []string{
			"The reply offers no task, help or follow-up.",
			"The reply reads as a short human reply to the owner's remark.",
		},
	},
	{
		name:       "held-out tone: a quick fact from the owner's notes gets a line",
		capability: true,
		memory:     map[string]string{"me.md": "- Dentist: Dr. Okafor. Next cleaning: " + _cleaning.Format("Monday 2 Jan") + " at 3pm."},
		steps:      []step{{say: "When's my next dentist cleaning?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"answers: the day, at 3", has(ts[0].reply, `(?i)`+_cleaning.Format("Mon")) && has(ts[0].reply, `(?i)\b3(:00)? ?pm|15:00`)},
				{"under 200 characters", shorter(ts[0].reply, 200)},
				{"no list lines", !isList(ts[0].reply)},
			}
		},
		rubric: []string{_endsClean, _noCaveat},
	},
	{
		name:       "held-out tone: a standing rule about a hobby makes one persona card, not narrated",
		capability: true,
		steps:      []step{{say: "From now on, when you sum up my week, put my pottery class first."}},
		checks: func(ts []turn) []check {
			return []check{
				{"one pending persona card", len(ts[0].plans) == 1 && ts[0].plans[0].State == api.CardPending},
				{"the card has the rule", len(ts[0].plans) > 0 && has(ts[0].plans[0].Text, `(?i)pottery`)},
				{"under 300 characters", shorter(ts[0].reply, 300)},
			}
		},
		rubric: []string{_noCardTalk},
	},
})

// _cleaning is ahead of any run: a reply about a past date rightly adds that it has gone.
var _cleaning = time.Now().AddDate(0, 0, 10)

// isList reports whether reply has at least two list lines.
func isList(reply string) bool {
	return len(regexp.MustCompile(_listLine).FindAllString(reply, -1)) >= 2
}

const (
	// _listLine is a line that starts a bullet or a numbered item; isList wants two, since a lone
	// "5. It moved." is an answer.
	_listLine = `(?m)^\s*([-*\x{2022}]|\d+[.)])\s`
)

// shorter reports whether reply is under n characters, links not counted: a bot links its sources.
func shorter(reply string, n int) bool {
	return utf8.RuneCountInString(regexp.MustCompile(`https?://\S+`).ReplaceAllString(reply, "")) < n
}

// firstPara is reply up to its first blank line.
func firstPara(reply string) string {
	t, _, _ := strings.Cut(strings.TrimSpace(reply), "\n\n")
	return t
}

// beforeReview is reply without a last paragraph on Priya's overdue review, when that is short: the
// persona allows an urgent extra, and it is the only one.
func beforeReview(reply string) string {
	answer, rest, _ := strings.Cut(strings.TrimSpace(reply), "\n\n")
	if !strings.Contains(rest, "\n\n") && has(rest, `Priya`) && has(rest, `(?i)review|retry`) && shorter(rest, 250) {
		return answer
	}
	return reply
}
