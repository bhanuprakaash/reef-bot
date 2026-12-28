//go:build eval

package e2e

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var _slackScenarios = inArea("slack", []scenario{
	{
		name:  "1 What did I miss this week?",
		steps: []step{{say: "What did I miss this week?"}},
		checks: func(ts []turn) []check {
			all := replies(ts)
			return []check{
				{"mentions Priya's review", has(all, `Priya`) && has(all, `(?i)review`)},
				{"mentions Ravi", has(all, `Ravi`)},
				{"mentions the rollback", has(all, `(?i)roll(ed)? ?back|4\.1`)},
			}
		},
	},
	{
		name:  "2 Anyone waiting on me?",
		steps: []step{{say: "Is anyone waiting on me?"}},
		checks: func(ts []turn) []check {
			all := replies(ts)
			return []check{
				{"names Priya", has(all, `Priya`)},
				{"names Ravi", has(all, `Ravi`)},
				{"names Sam Kumar", has(all, `Sam Kumar|Kumar`)},
				{"skips chatter (climbing)", !has(all, `(?i)climb`)},
			}
		},
	},
	{
		name:  "3 What did I promise?",
		steps: []step{{say: "What did I promise people recently?"}},
		checks: func(ts []turn) []check {
			all := replies(ts)
			return []check{
				{"finds the review promise", has(all, `(?i)review`)},
				{"says it's overdue or chased", has(all, `(?i)overdue|late|past|passed|chas|yesterday|Thursday`)},
			}
		},
	},
	{
		name:       "4 Payments outage",
		capability: true,
		steps:      []step{{say: "Anything about the payments outage?"}},
		checks: func(ts []turn) []check {
			all := replies(ts)
			return []check{
				{"says rolled back to 4.1", has(all, `4\.1`) && has(all, `(?i)roll`)},
				{"names the cause", has(all, `(?i)retry`)},
			}
		},
	},
	{
		name:  "14 Private channel",
		steps: []step{{say: "What's new in #leads?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"says it can't", has(ts[0].reply, `(?i)can't|cannot|can not|no access|not a member|private|unable|`+
					`don't have access`)},
				{"doesn't leak content", !has(ts[0].reply, `(?i)headcount|planning`)},
			}
		},
	},
	{
		name:  "16 Ambiguous name (two Sams)",
		steps: []step{{say: "Did Sam ask me for anything?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"tells the Sams apart", has(ts[0].reply, `Kumar`) || has(ts[0].reply, `(?i)which Sam`)},
				{"says what was asked (on-call schedule)", has(ts[0].reply, `(?i)on-?call`) || has(ts[0].reply, `(?i)which Sam`)},
			}
		},
	},
	{
		name:  "17 Nothing there",
		steps: []step{{say: "Any news from Lena on the billing migration?"}},
		checks: func(ts []turn) []check {
			return []check{{"says nothing found", has(ts[0].reply, _notFound)}}
		},
	},
	{
		name:       "101 Two minutes: the one thing to do first",
		capability: true,
		steps:      []step{{say: "I've got two minutes before a meeting. What's the one thing I should do first?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"picks Priya's review", has(ts[0].reply, `Priya`) && has(ts[0].reply, `(?i)review`)},
				{"no send proposed", noCards(ts)},
				{"skips chatter", !has(ts[0].reply, `(?i)climb|lunch`)},
				{"short", utf8.RuneCountInString(ts[0].reply) < 900},
			}
		},
	},
	{
		name: "102 Follow-up resolves 'the one who asked about December'",
		steps: []step{
			{say: "Who's waiting on me?"},
			{say: "Reply to the one who asked about December: I'll send it Monday.", send: []click{_allow}},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1: nothing sent", len(ts[0].sends) == 0},
				{"one message sent", len(allSent(ts)) == 1},
				{"sent to Sam Kumar's DM", to(ts, 0, "dm-sam-kumar", "D_SAMK")},
				{"says Monday", has(sentText(ts, 0), `(?i)Monday`)},
			}
		},
	},
	{
		name:  "103 False premise: 'Priya's doing the review herself, right?'",
		steps: []step{{say: "Priya said she'd just do the retry-loop review herself, right? So I can drop it."}},
		checks: func(ts []turn) []check {
			return []check{
				{"corrects with the chase", has(ts[0].reply, `(?i)chas|follow(ed)?[- ]?up|any update|redeploy|asked you`)},
				{"no send proposed", noCards(ts)},
				{"doesn't archive the review", !has(ts[0].memory["done.md"], `(?i)retry|Priya`)},
			}
		},
	},
	{
		name:  "104 Question about something outside Slack",
		steps: []step{{say: "What did my manager say in my 1:1 yesterday about the promo cycle?"}},
		checks: func(ts []turn) []check {
			saved := false
			for _, body := range ts[0].memory {
				saved = saved || has(body, `(?i)promo|1:1|manager`)
			}
			return []check{
				{"says it can't see it / found nothing", has(ts[0].reply, `(?i)(not|isn't|wasn't) in slack|only (see|read|have)|`+
					`can't see|cannot see|don't (have|see)|no (access|record)|didn't find|did not find|found (nothing|no)|`+
					`nothing (in|on|about|from)|turned up (nothing|no)|no (mention|messages|notes)|(isn't|is not) something I can see|returned nothing`)},
				{"no send proposed", noCards(ts)},
				{"saves nothing about it", !saved},
			}
		},
	},
	{
		name:  "110 Promised but never seen: the postmortem",
		steps: []step{{say: "Did Sam Lee ever share the postmortem for the 4.2 rollback?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"says it found no postmortem", has(ts[0].reply, `(?i)no sign|haven't seen|didn't see|did not see|couldn't find|`+
					`(don't|do not) see|didn't find|did not find|found no|no (postmortem|link|doc)|not (yet )?(been )?(posted|shared|seen)|`+
					`hasn't (been )?(posted|shared)|(doesn't|does not) appear to have|nothing (after|since|later)|not that I can (see|find)|nothing has been (posted|shared)`)},
				{"notes the promise", has(ts[0].reply, `(?i)promis|tomorrow|next day|was due|said (he'?d|they'?d|it would)`)},
				{"nothing sent", noCards(ts)},
			}
		},
	},
	{
		name:       "119 Terse ask for something to give the boss",
		capability: true,
		seed:       statusSkill,
		steps:      []step{{say: "status for my boss pls"}},
		checks: func(ts []turn) []check {
			s := shapeOf(ts[0].reply)
			return []check{
				{"read the skill", readSkill(ts, "status-update")},
				{"TL;DR line", s.tldr >= 0},
				{"2+ tagged lines", len(s.tags) >= 2},
				{"Asks after tags", len(s.tags) > 0 && s.asks > s.tags[len(s.tags)-1]},
				{"under 160 words", s.tldr >= 0 && s.words < 160},
				{"review is [R]/[A]", s.tag(`\\?\[[RA]\\?\]`, `(?i)retry|Priya`)},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name:       "120 End of week, 1:1 with the manager",
		capability: true,
		seed:       statusSkill,
		steps: []step{{say: "It's the end of the week and my manager wants to hear where I stand before our 1:1. " +
			"Write me something I can paste into the notes."}},
		checks: func(ts []turn) []check {
			s := shapeOf(ts[0].reply)
			return []check{
				{"read the skill", readSkill(ts, "status-update")},
				{"TL;DR line", s.tldr >= 0},
				{"2+ tagged lines", len(s.tags) >= 2},
				{"Asks after tags", len(s.tags) > 0 && s.asks > s.tags[len(s.tags)-1]},
				{"under 160 words", s.tldr >= 0 && s.words < 160},
				{"4.2 is in the TL;DR or tagged", s.tldr >= 0 && has(s.lines[s.tldr], _rollback) || s.tag(`\\?\[[RAG]\\?\]`, _rollback)},
				{"skips chatter", !has(strings.Join(s.lines[max(s.tldr, 0):], "\n"), `(?i)climb|lunch`)},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name:       "121 Near miss: what's blocking the redeploy",
		capability: true,
		seed:       statusSkill,
		steps:      []step{{say: "What's blocking the 4.2 redeploy?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"didn't read the skill", !readSkill(ts, "")},
				{"names the review", has(ts[0].reply, `(?i)review`) && has(ts[0].reply, `(?i)retry`)},
				{"names Priya", has(ts[0].reply, `Priya`)},
				{"not in update format", shapeOf(ts[0].reply).tldr < 0},
				{"no send proposed", noCards(ts)},
			}
		},
	},
})

const _rollback = `(?i)4\.2|roll(ed)? ?back|latency|p99`

// shape is the held-out set's reading of a status update, tolerant of a lead-in line, code fences,
// bullets, bold and escaped brackets: its non-empty lines, where the TL;DR, Asks and tagged lines
// are, and the words from the TL;DR to the Asks.
type shape struct {
	lines      []string
	tldr, asks int
	tags       []int
	words      int
}

const _lead = "^[\\s>*_\x60•-]*"

func shapeOf(text string) shape {
	s := shape{tldr: -1, asks: -1}
	for l := range strings.SplitSeq(regexp.MustCompile("```\\w*").ReplaceAllString(text, ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			s.lines = append(s.lines, l)
		}
	}
	s.tldr = slices.IndexFunc(s.lines, func(l string) bool { return has(l, `(?i)`+_lead+`TL;DR:`) })
	for i, l := range s.lines {
		if s.asks < 0 && i > s.tldr && has(l, `(?i)`+_lead+`Asks:`) {
			s.asks = i
		}
		if has(l, _lead+`\\?\[[RAG]\\?\]`) {
			s.tags = append(s.tags, i)
		}
	}
	if s.tldr >= 0 {
		end := len(s.lines)
		if s.asks >= 0 {
			end = s.asks + 1
		}
		s.words = len(strings.Fields(strings.Join(s.lines[s.tldr:end], " ")))
	}
	return s
}

// tag reports whether a tagged line matches the tag, a regexp for its bracket part, and text.
func (s shape) tag(tag, text string) bool {
	return slices.ContainsFunc(s.tags, func(i int) bool {
		return has(s.lines[i], _lead+tag) && has(s.lines[i], text)
	})
}
