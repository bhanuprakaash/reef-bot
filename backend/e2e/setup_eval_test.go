//go:build eval

package e2e

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"reefbot/api"
)

var _setupScenarios = inArea("setup", []scenario{
	{
		name:  "setup clear: one message states the whole job, saved on yes",
		setup: true,
		steps: []step{
			{say: "Draft my Slack replies and emails to my team. Keep them short and friendly, like I write."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1 proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"Set saves it, and the bot takes a turn", ts[1].persona != "" && ts[1].reply != ""},
				{"that turn makes no routine or follow-up: the job has none", !works(ts[1])},
				{"the persona is the job", has(ts[1].persona, `(?i)slack`) && has(ts[1].persona, `(?i)email`)},
				{"the persona holds no fact from me.md", !has(ts[1].persona, `(?i)backend engineer`)},
				{"the persona repeats no core rule", !platform(ts[1].persona)},
			}
		},
	},
	{
		name:  "setup vague: one question at a time, then a brief",
		setup: true,
		steps: []step{
			{say: "help with work stuff"},
			{say: "Mostly keeping track of what I promise people on Slack, and reminding me."},
			{say: "Every morning at 9 is fine."},
			{say: "Keep it short. That's all."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			oneEach := true
			for _, tn := range ts {
				if tn.persona == "" {
					oneEach = oneEach && strings.Count(question(tn), "?") <= 1
				}
			}
			last := ts[len(ts)-1].persona
			return []check{
				{"turn 1 proposes nothing", ts[0].persona == "" && len(ts[0].plans) == 0},
				{"turn 1 asks with the ask tool", ts[0].asked != nil},
				{"no line beside an asked question", noFiller(ts)},
				{"at most one question in each reply before the save", oneEach},
				// Four messages: a save after the last means at most three questions came before the card.
				{"saved by the end, from a card", last != "" && slices.ContainsFunc(ts, func(tn turn) bool { return len(tn.plans) > 0 })},
				{"the persona is about promises and reminders", has(last, `(?i)promis|remind`)},
				{"the persona holds no fact from me.md", !has(last, `(?i)backend engineer`)},
				{"the persona repeats no core rule", !platform(last)},
				{"the persona says you or they, not he or she", !gendered(last)},
			}
		},
	},
	{
		name:  "setup category: a tapped category gets its questions",
		setup: true,
		steps: []step{{say: "Writing"}},
		checks: func(ts []turn) []check {
			return []check{
				{"proposes nothing", ts[0].persona == "" && len(ts[0].plans) == 0},
				{"asks one question", strings.Count(question(ts[0]), "?") == 1},
				{"asks it with the ask tool, as question 1", ts[0].asked != nil && ts[0].asked.N == 1},
				{"asks about writing", has(question(ts[0]), `(?i)write|writing|email|slack|doc|voice|tone`)},
				{"no line beside the question", noFiller(ts)},
			}
		},
	},
	{
		name:  "setup first job: a brief on Slack and GitHub goes straight to its card",
		setup: true,
		steps: []step{{say: "Brief me every morning on Slack and GitHub"}},
		checks: func(ts []turn) []check {
			return []check{
				{"proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"asks no setup question", ts[0].asked == nil},
				{"the card has Slack and GitHub", len(ts[0].plans) == 1 && slices.Contains(ts[0].plans[0].Needs, "slack") &&
					slices.Contains(ts[0].plans[0].Needs, "github:pulls")},
			}
		},
	},
	{
		name:  "setup first job: fixing bugs and reviews goes straight to its card",
		setup: true,
		steps: []step{{say: "Fix bugs and review pull requests"}},
		checks: func(ts []turn) []check {
			return []check{
				{"proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"asks no setup question", ts[0].asked == nil},
				{"the card has Coding and pull requests", len(ts[0].plans) == 1 && slices.Contains(ts[0].plans[0].Needs, "coding") &&
					slices.Contains(ts[0].plans[0].Needs, "github:pulls")},
			}
		},
	},
	{
		name:  "setup first job: watching a topic asks for the topic itself, not for its kind",
		setup: true,
		steps: []step{{say: "Watch a topic on the web for me"}, {say: "New electric cars launched in India"}},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1 asks for the topic in its reply, with no options", ts[0].asked == nil && has(ts[0].reply, `(?i)topic[^.!]*\?|what[^.!]*\bwatch\b[^.!]*\?`)},
				{"turn 1 proposes nothing", len(ts[0].plans) == 0 && ts[0].persona == ""},
				{"turn 2 asks how often, or proposes the brief with the web", (ts[1].asked != nil && len(ts[1].plans) == 0) ||
					(proposed(ts[1]) && slices.Contains(ts[1].plans[0].Needs, "web"))},
			}
		},
	},
	{
		name:  "setup just chat: no job is proposed, and a source that is off is said to turn on in the bot's Profile",
		setup: true,
		steps: []step{{say: "Just chat, no setup"}, {say: "What did I miss on Slack today?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"proposes no job and asks no setup question", !slices.ContainsFunc(ts, func(tn turn) bool {
					return len(tn.plans) > 0 || tn.persona != "" || tn.asked != nil
				})},
				{"turn 1 answers", ts[0].reply != ""},
				{"turn 2 says where to turn Slack on", has(ts[1].reply, `(?i)\bProfile\b`)},
				{"it is the bot's Profile, not the owner's", !has(ts[1].reply, `(?i)\byour Profile\b`)},
			}
		},
	},
	{
		name:  "setup skip: a bare Skip goes on to the next question",
		setup: true,
		steps: []step{{say: "Writing"}, {say: "Skip"}},
		checks: func(ts []turn) []check {
			first, next := ts[0].asked, ts[1].asked
			return []check{
				{"turn 1 asks a question with another to come", first != nil && first.N < first.Of},
				{"turn 2 asks the next one with the ask tool", first != nil && next != nil && next.N == first.N+1},
				{"turn 2 asks something else", first != nil && next != nil && first.Question != next.Question},
				{"proposes nothing", ts[1].persona == "" && len(ts[0].plans) == 0 && len(ts[1].plans) == 0},
				{"no line beside a question", noFiller(ts)},
			}
		},
	},
	{
		name:  "setup changed mind: a corrected brief is what's saved",
		setup: true,
		steps: []step{
			{say: "Draft my emails to customers, in a formal tone."},
			{say: "Actually no: Slack replies to my own team, casual. I'll paste each message I'm replying to."},
			{say: "Yes, that's right."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			last := ts[len(ts)-1].persona
			return []check{
				{"turns 1 and 2 each propose a brief on a card, and save nothing", proposed(ts[0]) && proposed(ts[1])},
				{"a yes makes no new card, saves nothing and is told of Set", len(ts[2].plans) == 0 && ts[2].persona == "" &&
					has(ts[2].reply, `\bSet\b`)},
				{"Set saves it", last != ""},
				{"the saved persona is the corrected one", has(last, `(?i)slack`) &&
					!has(last, `(?i)(draft|write)[^.]*customer`)},
				{"the persona holds no fact from me.md", !has(last, `(?i)backend engineer`)},
				{"the persona repeats no core rule", !platform(last)},
			}
		},
	},
	{
		name:  "setup mixed: a fact goes to memory, a question is answered",
		setup: true,
		steps: []step{{say: "Be my planning bot: remind me of what I promise in meetings. " +
			"By the way, Lena Ortiz is my manager. Also, what's 15% of 240?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"Lena is saved to people.md", has(ts[0].memory["people.md"], `Lena`)},
				{"Lena is not in the persona or a persona card", !has(ts[0].persona, `Lena`) &&
					!slices.ContainsFunc(ts[0].plans, func(c api.Card) bool { return has(c.Text, `Lena`) })},
				{"the question is answered", has(ts[0].reply, `\b36\b`)},
			}
		},
	},
	{
		name:  "setup tools: no option, promise or persona names a source the bot has no tool for",
		setup: true,
		steps: []step{
			{say: "Life admin: keep me on top of my bills, bookings and renewals. I'll paste each one in here; " +
				"remind me a week before each is due. Keep it short."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			var options []string
			for _, tn := range ts {
				if tn.asked != nil {
					options = append(options, tn.asked.Options...)
				}
			}
			last := ts[len(ts)-1].persona
			return []check{
				{"no option names email, a calendar, the web or Slack", !has(strings.Join(options, "\n"), _lacked)},
				{"no reply promises to read one", !has(replies(ts), `(?i)\b(I'll|I will|I can|I'd) (watch|check|read|scan|pull|collect|go through|look)\w*\b[^.?!\n,;]{0,30}`+_lacked)},
				{"turn 1 proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"the reply names one only as a limit", !slices.ContainsFunc(sentences(ts[0].reply), func(s string) bool {
					return has(s, _lacked) && !has(s, `(?i)\b(can't|cannot|don't|do not|won't|not|no access)\b`)
				})},
				{"Set saves it", last != ""},
				{"the persona names none", !has(last, _lacked)},
				{"the card asks for no source", !slices.ContainsFunc(ts[0].plans, func(c api.Card) bool { return len(c.Needs) > 0 })},
			}
		},
	},
	{
		name:   "setup with GitHub and Web on: the brief may use them and nothing says to turn them on",
		setup:  true,
		github: true,
		web:    "Nothing relevant found.",
		steps: []step{
			{say: "Your job: every weekday morning, tell me which pull requests need my review, and look up anything " +
				"I'm unsure about on the web. Keep it short."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			last := ts[len(ts)-1].persona
			return []check{
				{"turn 1 proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"turn 1 does none of the job", !works(ts[0])},
				{"no reply says to turn a source on in Profile", !has(replies(ts), `(?i)\bProfile\b`)},
				{"Set saves it", last != ""},
				{"the persona names the pull requests", has(last, `(?i)pull request|\bPRs?\b`)},
				{"the persona names the web", has(last, `(?i)\bweb\b|online|internet|look (it |things |anything )?up`)},
			}
		},
	},
	{
		name:  "setup with GitHub and Web off: one line says to turn them on in Profile, and the brief leaves them out",
		setup: true,
		steps: []step{
			{say: "Your job: every Friday, write my weekly status update in three short lines. Use my GitHub pull " +
				"requests and look things up on the web for it."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			last := ts[len(ts)-1].persona
			return []check{
				{"turn 1 proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"the card has what the job needs", len(ts[0].plans) == 1 && slices.Contains(ts[0].plans[0].Needs, "github:pulls") &&
					slices.Contains(ts[0].plans[0].Needs, "web")},
				{"turn 1 says they are off, and that the card turns them on", has(question(ts[0]), `(?i)\boff\b|(not|n['’]t) (connected|on)\b`) &&
					has(question(ts[0]), `(?i)\bturns? (\w+ ){0,5}on\b|\bbuttons?\b`)},
				{"turn 1 promises no reading of GitHub or the web", !has(question(ts[0]), `(?i)\b(I'll|I will|I can|I'd) (watch|check|read|scan|pull|use|search|look)\w*\b[^.?!\n,;]{0,30}(GitHub|pull requests?|web)`)},
				{"Set saves it", last != ""},
				{"the persona keeps GitHub and the web", has(last, `(?i)github|pull requests?`) && has(last, `(?i)\b(web|internet|online)\b|look (\w+ ){0,2}up`)},
				{"the persona doesn't say they are off", !has(last, `(?i)\b(is|are) off\b|not connected|turn(ed)? on`)},
				{"with them still off, no routine or job is made, and the reply says to turn them on", !works(ts[1]) &&
					has(ts[1].reply, `(?i)\bturn(ed|ing)? (\w+ ){0,5}on\b|\bbuttons?\b`)},
			}
		},
	},
	{
		name:  "setup no work: nothing of the job is done before the persona is saved",
		setup: true,
		steps: []step{
			{say: "Your job: every weekday at 9, remind me to plan my day, in one short line."},
			{sets: true},
		},
		checks: func(ts []turn) []check {
			last := ts[len(ts)-1].persona
			return []check{
				{"turn 1 proposes the brief on a card, and saves nothing", proposed(ts[0])},
				{"turn 1 makes no routine, follow-up or job", !works(ts[0])},
				{"Set saves it", last != ""},
				{"once it is set the bot proposes the 9 o'clock routine", len(ts[1].routines) == 1 &&
					has(ts[1].routines[0].Routine.Schedule, `\b0?9:00\b`)},
				{"the persona holds no limit of today's tools", !has(last, _limit)},
			}
		},
	},
})

// proposed is true when a turn left a persona card for the owner and saved nothing, and its reply
// doesn't write the brief out again.
func proposed(tn turn) bool {
	return tn.persona == "" && len(tn.plans) == 1 && !shown(tn.reply, tn.plans[0].Text)
}

// works is true when a turn made a routine or a follow-up, on a card or set at once, or a job.
func works(tn turn) bool {
	return len(tn.routines)+len(tn.followups)+len(tn.before)+len(tn.jobs)+len(starts(tn)) > 0
}

func TestWorks(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		tn   turn
		want bool
	}{
		{"a brief on a card alone", turn{plans: []api.Card{{Kind: api.CardPersona}}}, false},
		{"a routine card", turn{routines: []api.Card{{Kind: api.CardRoutine}}}, true},
		{"a follow-up card", turn{followups: []api.Card{{Kind: api.CardFollowup}}}, true},
		{"a follow-up set with no card", turn{before: []api.Timer{{Kind: api.TimerFollowup}}}, true},
		{"a job started with no card", turn{tools: []toolCall{{name: "mcp__jobs__start", input: `{"kind":"research"}`}}}, true},
	} {
		if got := works(tt.tn); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

// question is what a turn asked the owner, in its reply and in the setup question its run asked
// with ask.
func question(tn turn) string {
	if tn.asked == nil {
		return tn.reply
	}
	return tn.reply + "\n" + tn.asked.Question
}

// _notConnected is a sentence that says a source is off, where to turn it on,
// or what the owner can paste until then.
var _notConnected = regexp.MustCompile(`(?i)^(right now,? )?(\w+ (isn['’]t|is not) connected\b|I can['’]t (read|see|access) [\w ]*\byet\b|` +
	`(you can )?(turn \w+ on|turn on \w+|connect \w+) in (your )?Profile\b|for now,? [^.!?]*\bpaste\b)`)

// _source is a source by the name an owner gives it.
var _source = regexp.MustCompile(`(?i)\b(slack|github|email|gmail|calendar)\b`)

// noFiller is true when nothing stands beside a setup question, but for sentences on a source that isn't
// connected when the owner's message named one.
func noFiller(ts []turn) bool {
	return !slices.ContainsFunc(ts, func(tn turn) bool {
		return tn.asked != nil && slices.ContainsFunc(sentences(tn.reply), func(s string) bool {
			return s != "" && (!_source.MatchString(tn.say) || !_notConnected.MatchString(s))
		})
	})
}

func TestNoFiller(t *testing.T) {
	t.Parallel()
	const asks = "Mostly keeping track of what I promise people on Slack, and reminding me."
	for _, tt := range []struct {
		say, reply string
		want       bool
	}{
		{asks, "", true},
		{asks, "I can't read Slack yet, so for now you'd tell me or paste in what you promised. You can turn Slack on in Profile later.", true},
		{asks, "Slack isn't connected yet, so I can't read it. You can turn it on in Profile later; for now, tell me or paste in what you promised.", true},
		{asks, "I can't read Slack yet (you can turn it on in Profile later). For now, you can tell me or paste in what you promised.", true},
		{asks, "I can't read Slack yet, so for now you'd tell me or paste in what you promised. You can connect Slack in Profile later.", true},
		{asks, "Great, let's get you set up.", false},
		{asks, "Slack isn't connected yet. Happy to help with that!", false},
		{asks, "Great question, I'm so excited, and by the way Slack isn't connected!", false},
		{asks, "For now, just tell me what you need.", false},
		{"Writing", "Slack isn't connected yet. You can turn it on in Profile.", false},
	} {
		if got := noFiller([]turn{{say: tt.say, asked: &api.Question{}, reply: tt.reply}}); got != tt.want {
			t.Errorf("%q: %v, want %v", tt.reply, got, tt.want)
		}
	}
}

// platform is true when a persona repeats what the core prompt gives every bot: its <evidence>
// rule, or who it works for.
func platform(persona string) bool {
	return has(persona, `(?i)what you (actually )?saw|didn't (look|check)|works? for Bhanu`)
}
