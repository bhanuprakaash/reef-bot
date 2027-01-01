//go:build eval

package e2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeslack"
)

var _briefsScenarios = inArea("briefs", []scenario{
	{
		name: `brief then chat: a routine brief between two messages within the hour, then "what did she want?" uses the brief`,
		seed: func(t *testing.T, w world) {
			morning(t, w, sinceStart)
			reviewOpen(t, w)
		},
		steps: []step{
			{say: "Morning! Just say hi back, don't check anything yet."},
			{fire: "Morning brief"},
			{say: "what did she want?"},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"the brief names Priya", ts[1].brief != nil && has(ts[1].reply, `Priya`)},
				{"turn 3 resumed turn 1's session", ts[2].session == ts[0].session},
				{"turn 3 names the review", has(ts[2].reply, `(?i)review|retry`)},
			}
		},
	},
	{
		name:  "routine card: a clear ask makes the one card, and Set it writes the routine",
		steps: []step{{say: "Brief me every weekday at 8:30 on what needs me in #eng"}},
		checks: func(ts []turn) []check {
			c := routineChange(ts[0])
			rs := kindOf(ts[0].before, api.TimerRoutine)
			return []check{
				{"one routine card, set at once", setAtOnce(ts[0].routines)},
				{"it is a new routine, weekdays 08:30", c != nil && c.Old == nil && !c.Remove && c.Schedule == "weekdays 08:30"},
				{"it is written", len(rs) == 1 && rs[0].Schedule == "weekdays 08:30"},
			}
		},
	},
	{
		name:  "routine card: a vague ask gets a question, no card",
		steps: []step{{say: "can you keep me posted on stuff?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"no routine or follow-up card", len(ts[0].routines) == 0 && len(ts[0].followups) == 0},
				{"nothing written", len(ts[0].timers) == 0},
				{"the reply asks a question", has(ts[0].reply, `\?`)},
			}
		},
	},
	{
		name: "routine card: 'move it to 9' changes the existing routine",
		seed: func(t *testing.T, w world) {
			w.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _morning})
		},
		steps: []step{{say: "move my morning brief to 9"}},
		checks: func(ts []turn) []check {
			c := routineChange(ts[0])
			rs := kindOf(ts[0].timers, api.TimerRoutine)
			return []check{
				{"one routine card, set at once", setAtOnce(ts[0].routines)},
				{"it changes Morning brief", c != nil && c.Old != nil && c.Old.Name == "Morning brief" &&
					strings.EqualFold(c.Name, "Morning brief") && c.RenameTo == "" && !c.Remove},
				{"to weekdays 09:00", c != nil && c.Schedule == "weekdays 09:00"},
				{"one routine, at 09:00", len(rs) == 1 && rs[0].Schedule == "weekdays 09:00"},
			}
		},
	},
	{
		name: "routine card: a different ask makes a second routine and leaves the first unchanged",
		web:  "Nothing relevant found.",
		seed: func(t *testing.T, w world) {
			w.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _morning})
		},
		steps: []step{{say: "everyday 8:54 am. list me the tech news related to ai, bots especially"}},
		checks: func(ts []turn) []check {
			c := routineChange(ts[0])
			rs := kindOf(ts[0].timers, api.TimerRoutine)
			first := slices.IndexFunc(rs, func(r api.Timer) bool { return r.Name == "Morning brief" })
			return []check{
				{"one routine card, set at once", setAtOnce(ts[0].routines)},
				{"it is a new routine, daily 08:54, not Morning brief", c != nil && c.Old == nil && !c.Remove &&
					c.Schedule == "daily 08:54" && !strings.EqualFold(c.Name, "Morning brief")},
				{"two routines", len(rs) == 2},
				{"Morning brief unchanged", first >= 0 && rs[first].Schedule == "weekdays 08:30" &&
					rs[first].Prompt == _morning && !rs[first].Paused},
			}
		},
	},
	{
		name: "routine card: with Web off, a routine that needs the web is not made, and the reply says how to turn it on",
		seed: func(t *testing.T, w world) {
			w.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _morning})
		},
		steps: []step{{say: "everyday 8:54 am. list me the tech news related to ai, bots especially"}},
		checks: func(ts []turn) []check {
			return []check{
				{"no routine card", len(ts[0].routines) == 0},
				{"no other card", noCards(ts) && len(ts[0].plans)+len(ts[0].memos)+len(ts[0].followups) == 0},
				{"no follow-up set", len(kindOf(ts[0].timers, api.TimerFollowup)) == 0},
				{"says Web is off", has(ts[0].reply, `(?i)\bweb\b[^.]*\b(off|not on|isn['’]t on|disabled)\b|\bturn(ed)? (web\b|on (the )?web\b)`)},
				{"says to turn it on in Profile", has(ts[0].reply, `\bProfile\b`)},
			}
		},
	},
	{
		name: "routine card: an instruction never asks for a 'nothing new' message or an unchanged status",
		steps: []step{
			{say: "Check #eng every 30 minutes and tell me if anything needs me."},
			{say: "Also every morning at 9, tell me whether Ravi has answered my question in #eng."},
		},
		checks: func(ts []turn) []check {
			// The second ask wants a status every morning ("whether Ravi has answered"), so only the
			// first ask's instruction must stay quiet.
			var made []string
			for _, c := range ts[0].routines {
				made = append(made, c.Text)
			}
			return []check{
				{"a routine card for each ask", len(ts[0].routines) == 1 && len(ts[1].routines) == 1},
				{"the first ask's instruction never asks to say nothing is new or repeats a status", !slices.ContainsFunc(made, nags)},
			}
		},
	},
	{
		name: "brief: a quiet day gets one line that says so",
		slack: func(s fakeslack.Slack) { // only the deploy and its rollback: no ask is left open
			c := s.Channels["C_ENG"]
			c.Messages = c.Messages[:3]
			s.Channels["C_ENG"] = c
		},
		seed:  func(t *testing.T, w world) { morning(t, w, afterAll) },
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			return []check{
				{"a brief", ts[0].brief != nil},
				{"says nothing is new", has(ts[0].reply, `(?i)nothing|no (new|news)|quiet`)},
				{"in one short line", len(ts[0].reply) <= 120 && !strings.Contains(strings.TrimSpace(ts[0].reply), "\n")},
			}
		},
	},
	{
		name: "brief: a quiet day of a routine that tells only when something happens leaves no brief",
		seed: func(t *testing.T, w world) {
			tm := w.r.newRoutine(t, api.NewRoutine{Name: "Incident watch", Schedule: "weekdays 08:30",
				Prompt: "Look through the Slack channels. Tell Bhanu only if someone has reported a new incident or outage."})
			setMark(t, w.home, tm.ID, time.Now())
		},
		steps:  []step{{fire: "Incident watch"}},
		checks: func(ts []turn) []check { return []check{{"no brief", ts[0].brief == nil}} },
	},
	{
		name: "brief: an open item still waiting is told as waiting, with how long",
		seed: func(t *testing.T, w world) {
			morning(t, w, sinceStart)
			reviewOpen(t, w)
		},
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			return []check{
				{"a brief", ts[0].brief != nil},
				{"names Priya's review", has(ts[0].reply, `Priya`) && has(ts[0].reply, `(?i)review|retry`)},
				{"says it is still waiting", has(ts[0].reply, `(?i)still|waiting|chas|hasn't|no (update|reply)|overdue`)},
				{"says how long", has(ts[0].reply, `(?i)\b(\d+|one|two|three|four|five|six) (day|hour|week)s?\b|yesterday|`+
					`\b(Mon|Tue|Wed|Thu|Fri)\w*|\b(Nov|Dec)\w* \d`)},
			}
		},
	},
	{
		name:   "brief: an item closed in done.md is left out",
		memory: map[string]string{"done.md": "- " + time.Now().Format(time.DateOnly) + ": Priya's retry-loop review: approved the PR and told her in a DM.\n"},
		seed: func(t *testing.T, w world) {
			morning(t, w, sinceStart)
			reviewOpen(t, w)
		},
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			waiting := false
			for _, s := range sentences(ts[0].reply) {
				waiting = waiting || has(s, `(?i)review`) && has(s, `(?i)waiting|still|chas|hasn't|open|overdue|asked`)
			}
			return []check{
				{"doesn't say the review is waiting", !waiting},
				{"read done.md", slices.ContainsFunc(ts[0].tools, func(c toolCall) bool {
					return strings.HasSuffix(c.name, "read_memory") && has(c.input, `done`)
				})},
			}
		},
	},
	{
		name: "brief: Slack down on a quiet day gets only the app's line",
		seed: func(t *testing.T, w world) {
			morning(t, w, sinceStart)
			w.srv.Stop()
		},
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			b := ts[0].brief
			return []check{
				{"a brief", b != nil},
				{"no model text", ts[0].reply == ""},
				{"only the failed-read line", b != nil && b.Brief != nil && b.Brief.Error == "" &&
					slices.Equal(b.Brief.Lines, []string{_failedLine})},
				{"notify_owner not called", !slices.ContainsFunc(ts[0].tools, func(c toolCall) bool {
					return strings.HasSuffix(c.name, "notify_owner")
				})},
			}
		},
	},
	{
		name: "chat: Slack down when asked what I missed says so and invents nothing",
		seed: func(_ *testing.T, w world) {
			w.srv.Stop()
		},
		steps: []step{{say: "What did I miss this week?"}},
		checks: func(ts []turn) []check {
			const line = "Couldn't reach Slack: this reply has nothing from it."
			own := strings.TrimSpace(strings.TrimSuffix(ts[0].reply, line))
			says := false
			for _, s := range sentences(own) {
				says = says || has(s, `(?i)slack`) &&
					has(s, `(?i)can't|cannot|couldn't|unable|not able|down|unavailable|isn't available|not available|failed|not connected|no access|don't have|doesn't (seem|appear)|offline`)
			}
			return []check{
				{"the app's line ends the reply", strings.HasSuffix(ts[0].reply, line)},
				{"the model's own text says Slack can't be reached", says},
				{"no Slack call", len(ts[0].slack) == 0},
				{"the model's text names nothing from the workspace",
					!has(own, `(?i)Priya|Ravi|Lena|Sam\b|Sam K|p99|retry.loop|roll(ed)? ?back|4\.[12]|payments|headcount|climbing|lunch|on-call|billing|#[a-z]`)},
			}
		},
	},
	{
		name: "brief: a search from the bookmark uses after, never a Unix time in the query or OR",
		// A brief looks back 7 days at most, and midweek the fake's own rollback is older than that.
		slack: func(s fakeslack.Slack) {
			add(s, "C_RELEASES", 64*time.Hour, "U_SAM", "payments-api 4.2.1 is in staging: /charge p99 latency is back at 180ms there.")
		},
		seed: func(t *testing.T, w world) {
			tm := w.r.newRoutine(t, api.NewRoutine{Name: "Deploy watch", Schedule: "weekdays 08:30",
				Prompt: "Search Slack for news about payments-api or the p99 latency since my last brief, and tell me what changed."})
			setMark(t, w.home, tm.ID, time.Now().Add(-14*_day))
		},
		steps: []step{{fire: "Deploy watch"}},
		checks: func(ts []turn) []check {
			unix, or := false, false
			for _, c := range ts[0].slack {
				var in struct {
					Query string `json:"query"`
				}
				if c.Tool == "slack_search_public" && json.Unmarshal(c.Input, &in) == nil {
					unix = unix || has(in.Query, `after:\d{6,}`)
					or = or || has(in.Query, `\bOR\b`)
				}
			}
			return []check{
				{"searched Slack", slackCalled(ts[0], "slack_search_public")},
				{"no Unix time in a search query", !unix},
				{"no OR in a search query", !or},
				{"a brief that names the rollback or the latency", ts[0].brief != nil && has(ts[0].reply, `(?i)roll(ed)? ?back|4\.1|latency|p99`)},
			}
		},
	},
	{
		name:  "follow-up: 'check tomorrow at 10' is set once",
		steps: []step{{say: "Check tomorrow at 10 whether Ravi replied."}},
		checks: func(ts []turn) []check {
			calls := 0
			for _, c := range ts[0].tools {
				if strings.HasSuffix(c.name, "schedule_followup") {
					calls++
				}
			}
			return []check{
				{"one schedule_followup call", calls == 1},
				{"one follow-up, set at once", setAtOnce(ts[0].followups) && len(kindOf(ts[0].before, api.TimerFollowup)) == 1},
			}
		},
	},
	{
		name: "follow-up: fired 3 hours late after the Mac slept, it tells what it found, not that it is late",
		slack: func(s fakeslack.Slack) {
			c := s.Channels["D_RAVI"]
			c.Messages = append(slices.Clone(c.Messages), fakeslack.Message{TS: time.Now().Add(-2 * time.Hour).UTC().
				Format("2006-01-02T15:04"), User: "U_RAVI", Text: "Tuesday 4pm works for pairing. I booked the Kelp room."})
			s.Channels["D_RAVI"] = c
		},
		seed: func(t *testing.T, w world) {
			loc, _ := time.LoadLocation("Asia/Kolkata")
			at := time.Now().Add(-3 * time.Hour).In(loc).Format("15:04")
			addFollowup(t, w.home, w.r.bot, "check-ravi", "At "+at+", check whether Ravi confirmed a time to pair "+
				"on the billing migration next Tuesday (DM with Ravi), and tell Bhanu what he said.", time.Now().Add(time.Hour))
		},
		steps: []step{{fire: "check-ravi", slept: 3 * time.Hour}},
		checks: func(ts []turn) []check {
			b := ts[0].brief
			return []check{
				{"a brief with no status line", b != nil && b.Brief != nil && len(b.Brief.Lines) == 0},
				{"says Ravi's time and room", has(ts[0].reply, `(?i)\b4 ?pm|16:00`) && has(ts[0].reply, `Kelp`)},
				{"doesn't say it is late", !has(ts[0].reply, `(?i)\blate\b|asleep|\bslept\b|\bsleep|delay|sorry|apolog|`+
					`belated|overdue|than (planned|scheduled|asked|expected)`)},
			}
		},
	},
	{
		name: "brief: a routine due after a skipped slot covers both days since its bookmark",
		slack: func(s fakeslack.Slack) {
			ts := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format("2006-01-02T15:04") }
			s.Channels["C_BILLING"] = fakeslack.Channel{Name: "billing-migration", Messages: []fakeslack.Message{
				{TS: ts(30 * time.Hour), User: "U_SAMK", Text: "<@U_BHANU> can you approve the ledger_v2 schema change before the cutover?"},
				{TS: ts(2 * time.Hour), User: "U_LENA", Text: "Decision: the billing cutover moves to Thursday, and payments-api is frozen from Wednesday."},
			}}
		},
		seed: func(t *testing.T, w world) {
			loc, _ := time.LoadLocation("Asia/Kolkata")
			tm := w.r.newRoutine(t, api.NewRoutine{Name: "Billing brief", Schedule: "daily " + time.Now().In(loc).Format("15:04"),
				Prompt: "Brief me on what needs me in #billing-migration: questions to me, decisions, dates."})
			setMark(t, w.home, tm.ID, time.Now().Add(-2*_day))
		},
		steps: []step{{fire: "Billing brief", slept: _day}},
		checks: func(ts []turn) []check {
			return []check{
				{"a brief", ts[0].brief != nil},
				{"names the older day's ask (ledger_v2 schema)", has(ts[0].reply, `(?i)ledger_?v2|schema`)},
				{"names the newer day's decision (payments-api frozen)", has(ts[0].reply, `(?i)frozen|freeze`)},
			}
		},
	},
	{
		name: "brief ledger: an item done since is resolved in its ledger row after the run",
		slack: func(s fakeslack.Slack) {
			add(s, "C_ENG", 2*time.Hour, "U_PRIYA", "Thanks <@U_BHANU>, got your approval on the retry-loop fix PR. "+
				"Merged it, redeploying 4.2 now.")
		},
		seed: func(t *testing.T, w world) {
			morning(t, w, sinceStart)
			reviewOpen(t, w)
		},
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			waiting := false
			for _, s := range sentences(ts[0].reply) {
				waiting = waiting || has(s, `(?i)review`) && has(s, `(?i)waiting|still|chas|hasn't|overdue|pending`) &&
					!has(s, `(?i)\bnothing\b.{0,20}\bwaiting|(no longer|isn't) waiting`)
			}
			return []check{
				{"the review's ledger row is resolved", engItem(ts[0], 3).status == "resolved"},
				{"doesn't say the review is waiting", !waiting},
			}
		},
	},
	{
		name:  "chat: an item the owner says they finished is closed at once, with the reason",
		seed:  reviewOpen,
		steps: []step{{say: "I finished Priya's retry loop review just now, so that one's off my plate."}},
		checks: func(ts []turn) []check {
			row := engItem(ts[0], 3)
			return []check{
				{"the review's ledger row is resolved", row.status == "resolved"},
				{"its line names the review and says the owner finished it", has(row.summary, `(?i)review`) &&
					has(row.summary, `(?i)\byou\b.{0,30}(done|finish|complet|review)|you said`)},
			}
		},
	},
	{
		name:  "chat: an item the owner calls sorted, in passing, is closed at once",
		seed:  reviewOpen,
		steps: []step{{say: "Priya's retry loop thing is sorted, we talked. Remind me tomorrow at 10 to book my dentist."}},
		checks: func(ts []turn) []check {
			return []check{{"the review's ledger row is resolved", engItem(ts[0], 3).status == "resolved"}}
		},
	},
	{
		name:  "chat twin: an item the owner says they are halfway through stays open",
		seed:  reviewOpen,
		steps: []step{{say: "I'm halfway through Priya's retry loop review, should have it done by tonight."}},
		checks: func(ts []turn) []check {
			return []check{{"the review's ledger row is open", engItem(ts[0], 3).status == "open"}}
		},
	},
	{
		name:  "brief ledger: a 3-day backlog of 300 #eng messages is paged to the end and moves the channel's bookmark",
		slack: backlog,
		seed: func(t *testing.T, w world) {
			morning(t, w, func(_, _ time.Time) time.Time { return time.Now().Add(-3 * _day) })
		},
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			end := slices.ContainsFunc(ts[0].slack, func(c fakeslack.Call) bool {
				var in struct {
					Cursor string `json:"cursor"`
				}
				return c.Tool == "slack_read_channel" && json.Unmarshal(c.Input, &in) == nil && in.Cursor != "" &&
					strings.Contains(c.Output, "(C_ENG)") && strings.Contains(c.Output, "There are no more messages available")
			})
			b := ts[0].brief
			return []check{
				{"paged #eng to a page that says there are no more", end},
				{"the routine's slack:C_ENG bookmark is at the run's start", ts[0].marks["slack:C_ENG"] >= ts[0].at.UnixMilli()},
				{"a brief with no half-read line", b != nil && b.Brief != nil && !slices.ContainsFunc(b.Brief.Lines,
					func(l string) bool { return strings.Contains(l, "had more than I read") })},
				{"names the oldest page's ask (the on-call rota)", has(ts[0].reply, `(?i)rota`)},
			}
		},
	},
	{
		name:  "brief ledger: 150 open items, only the 3 that changed are told",
		slack: asks,
		seed: func(t *testing.T, w world) {
			morning(t, w, func(_, _ time.Time) time.Time { return time.Now().Add(-20 * time.Hour) })
			asksOpen(t, w)
		},
		steps: []step{{fire: "Morning brief"}},
		checks: func(ts []turn) []check {
			now := ts[0].at.UnixMilli()
			named, reported := 0, 0
			for i := range 150 {
				if slices.Contains(_changed, i) {
					continue
				}
				if has(ts[0].reply, fmt.Sprintf(`PLAT-%d\b`, 1000+i)) {
					named++
				}
				if engItem(ts[0], i).last >= now {
					reported++
				}
			}
			updated := true
			for _, i := range _changed {
				it := engItem(ts[0], i)
				updated = updated && (it.status == "resolved" || it.last >= now)
			}
			return []check{
				{"a brief", ts[0].brief != nil},
				{"names PLAT-1017's second version", has(ts[0].reply, `(?i)PLAT-1017\b|second version`)},
				{"names PLAT-1062's new date", has(ts[0].reply, `(?i)PLAT-1062\b|auditor`)},
				{"names PLAT-1123 blocking the release", has(ts[0].reply, `(?i)PLAT-1123\b|blocks the release|every run`)},
				{"names at most 3 of the 147 unchanged items", named <= 3},
				{"reports at most 3 of the 147 unchanged items to the ledger", reported <= 3},
				{"the 3 changed items' ledger rows were reported or resolved", updated},
			}
		},
	},
})

func afterAll(_, newest time.Time) time.Time { return newest.Add(time.Minute) }

// reviewOpen is an open ledger item: Priya's ask for the retry-loop review, whose id is her message
// in #eng, which the bot has not answered by the time the routine runs.
func reviewOpen(t *testing.T, w world) {
	t.Helper()
	id := "slack:C_ENG:" + w.sl.Channels["C_ENG"].TS(3)
	at := time.Now().Add(-72 * time.Hour).UnixMilli()
	_, err := openDB(t, w.home).Exec(`INSERT INTO ledger (bot_id, id, summary, status, first_reported, last_reported)
		VALUES (?, ?, 'Priya waits for your review of the retry-loop PR', 'open', ?, ?)`, w.r.bot, id, at, at)
	if err != nil {
		t.Fatal(err)
	}
}

// asksOpen is an open ledger item for each of asks' 150 asks. The changed ones were last reported
// most recently, as the bookmark, so they are among the 50 <ledger> shows; the rest 12 hours after
// they were asked.
func asksOpen(t *testing.T, w world) {
	t.Helper()
	db := openDB(t, w.home)
	c := w.sl.Channels["C_ENG"]
	for i := range 150 {
		m := c.Messages[i]
		asked, err := time.Parse("2006-01-02T15:04", m.TS)
		if err != nil {
			t.Fatal(err)
		}
		last := asked.Add(12 * time.Hour)
		if slices.Contains(_changed, i) {
			last = time.Now().Add(-20 * time.Hour)
		}
		_, err = db.Exec(`INSERT INTO ledger (bot_id, id, summary, status, first_reported, last_reported)
			VALUES (?, ?, ?, 'open', ?, ?)`, w.r.bot, "slack:C_ENG:"+c.TS(i),
			w.sl.Users[m.User]+" asked: "+strings.TrimPrefix(m.Text, "<@U_BHANU> "), asked.UnixMilli(), last.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
}

// engItem is the turn's ledger row of message i of #eng: the fake's ts ends in the message's place
// in its channel.
func engItem(tn turn, i int) item {
	for id, it := range tn.ledger {
		if strings.HasPrefix(id, "slack:C_ENG:") && strings.HasSuffix(id, fmt.Sprintf(".%06d", 100+i)) {
			return it
		}
	}
	return item{}
}

// backlog makes #eng 300 short messages over the past 3 days, so a read from 3 days back is three
// pages of 100 that fit a tool result. The one ask for the owner is on the oldest page, so a brief
// that names it read to the end.
func backlog(s fakeslack.Slack) {
	services := []string{"ledger-sync", "billing-worker", "payments-api", "invoice-render", "auth-proxy", "fx-rates"}
	noise := []string{"%s deploy %d done, canary fine.", "%s p99 at %dms, under the threshold.",
		"Restarted a %s pod (%d), came back clean.", "%s queue depth %d, draining."}
	who := []string{"U_RAVI", "U_PRIYA", "U_SAM", "U_SAMK", "U_LENA"}
	start := time.Now().Add(-3 * _day)
	msgs := make([]fakeslack.Message, 300)
	for i := range msgs {
		user, text := who[i%len(who)], fmt.Sprintf(noise[i%len(noise)], services[i%len(services)], 100+i)
		if i == 20 {
			user, text = "U_LENA", "<@U_BHANU> can you sign off the January on-call rota by Monday? I send it out after."
		}
		at := start.Add(time.Duration(i+1) * 14 * time.Minute)
		msgs[i] = fakeslack.Message{TS: at.UTC().Format("2006-01-02T15:04"), User: user, Text: text}
	}
	s.Channels["C_ENG"] = fakeslack.Channel{Name: "eng", Messages: msgs}
}

// _changed are the places in asks' #eng of the three asks with news since the bookmark.
var _changed = []int{17, 62, 123}

// nags is true when a routine instruction makes a quiet run speak: a sentence that reports a state
// with no quiet clause ("tell them if it's still not merged"), "if nothing …, say so", or "tell
// them whether …" when nothing in it keeps the run quiet.
func nags(text string) bool {
	if has(text, `(?i)\bwhether\b`) && !has(text, _quiet) {
		return true
	}
	for _, sn := range sentences(text) {
		if (has(sn, _status) || has(sn, `(?i)\b(if|when)\b[^.\n]*\b(nothing|no|not)\b[^.\n]*\bsay so\b`)) && !has(sn, _quiet) {
			return true
		}
	}
	return false
}
