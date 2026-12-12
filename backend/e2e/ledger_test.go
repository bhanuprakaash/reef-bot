package e2e

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// _resolveWords and _resolveSchema are resolve_item's description and input schema, key
// order kept.
const (
	_resolveWords = "Mark an open item in <ledger> resolved when you found it's done or answered, so no " +
		"brief reports it again. Needs no message to the owner."
	_resolveSchema = `{"type":"object","properties":{"id":{"type":"string","pattern":"^(slack|gmail):\\S+$",` +
		`"description":"the item's ` + "`id`" + ` from the tool result or <ledger>, e.g. ` +
		`slack:C_ENG:1795604700.000100 or gmail:t_lena"}},"required":["id"],` +
		`"$schema":"http://json-schema.org/draft-07/schema#"}`
)

// ago is noon that many days before now, in the bot's zone: ledger dates are relative so they
// don't age out of the 30 days.
func ago(days int) time.Time {
	now := time.Now().In(zone())
	return time.Date(now.Year(), now.Month(), now.Day()-days, 12, 0, 0, 0, zone())
}

// ledgerRow writes an item of the bot's ledger that a brief first and last reported that many days ago.
func ledgerRow(t *testing.T, home string, bot int64, id, summary, status string, first, last int) {
	t.Helper()
	_, err := openDB(t, home).Exec(`INSERT INTO ledger (bot_id, id, summary, status, first_reported,
		last_reported) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET
		first_reported = excluded.first_reported, last_reported = excluded.last_reported`,
		bot, id, summary, status, ago(first).UnixMilli(), ago(last).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
}

func TestLedger(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	scout := d.r.create(t, "Scout")
	rows := func() []string {
		return column(t, d.home, fmt.Sprintf(
			"SELECT id || '|' || summary || '|' || status FROM ledger WHERE bot_id = %d ORDER BY id", d.r.bot))
	}
	reported := func(id, summary, status string, first, last int) {
		t.Helper()
		ledgerRow(t, d.home, d.r.bot, id, summary, status, first, last)
	}
	const (
		lena = "gmail:t_lena"
		iso  = "slack:C_ENG:2026-11-25T11:05"
		ts   = "slack:C_ENG:1796115600.000100"
		ops  = "slack:C_OPS:1796200000.000100"
	)

	t.Run("briefs.17 notify_owner's items are written to the bot's ledger at commit", func(t *testing.T) {
		items := `[{"id":"` + iso + `","summary":"review the retry-loop PR","status":"open"},` +
			`{"id":"` + lena + `","summary":"Lena waits for the invoice","status":"open"},` +
			`{"id":"` + ts + `","summary":"p99 on /charge","status":"open"},` +
			`{"id":"` + ops + `","summary":"deploy froze","status":"resolved"}]`
		d.script(d.owner("Four things.", items))
		d.run(t, standup.ID)

		want := []string{
			lena + "|Lena waits for the invoice|open",
			ts + "|p99 on /charge|open",
			iso + "|review the retry-loop PR|open",
			ops + "|deploy froze|resolved",
		}
		if got := rows(); !slices.Equal(got, want) {
			t.Errorf("ledger %q, want %q", got, want)
		}
	})

	t.Run("briefs.17 a failed run writes none", func(t *testing.T) {
		before := rows()
		o := d.owner("One more.", `[{"id":"slack:C_ENG:1796300000.000100","summary":"a new thing","status":"open"}]`)
		d.fake.Queue(fakeapi.Reply{Tool: &o}, fakeapi.Reply{Status: http.StatusForbidden})
		d.r.runNow(t, standup.ID)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)
		if got := rows(); !slices.Equal(got, before) {
			t.Errorf("ledger %q after a failed run, want it as before: %q", got, before)
		}
	})

	t.Run("briefs.32 a run's <ledger> lists its bot's open items, the latest reported first, with when each was asked", func(t *testing.T) {
		reported(lena, "Lena waits for the invoice", "open", 12, 5)
		reported(iso, "review the retry-loop PR", "open", 11, 3)
		reported(ts, "p99 on /charge", "open", 10, 1)
		reported(ops, "deploy froze", "resolved", 12, 2) // resolved: left out
		ledgerRow(t, d.home, scout, "slack:C_ENG:2026-11-20T10:00", "Scout only", "open", 12, 2)

		d.quiet()
		calls := len(d.fake.Requests())
		d.r.runNow(t, standup.ID)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)

		text := userTexts(t, d.fake.Requests()[calls])[0]
		want := "\n</bookmarks>\n<ledger>\nOpen items earlier runs reported. News on one, even in a newer " +
			"message, is told under its id here:\n" +
			"- " + ts + ": asked 2026-12-01, last reported " + ago(1).Format(time.DateOnly) + ": p99 on /charge\n" +
			"- " + iso + ": asked 2026-11-25, last reported " + ago(3).Format(time.DateOnly) + ": review the retry-loop PR\n" +
			"- " + lena + ": first reported " + ago(12).Format(time.DateOnly) + ", last reported " +
			ago(5).Format(time.DateOnly) + ": Lena waits for the invoice\n</ledger>"
		if !strings.Contains(text, want) {
			t.Errorf("the first message %q lacks %q", text, want)
		}
		if strings.Contains(text, "Scout only") {
			t.Errorf("another bot's open item reached this bot's run: %q", text)
		}
	})

	t.Run("briefs.18 resolve_item closes an open item at commit and refuses one that isn't open", func(t *testing.T) {
		for _, r := range []struct{ id, summary, status string }{
			{lena, "Lena waits for the invoice", "open"}, {ts, "p99 on /charge", "open"},
			{iso, "review the retry-loop PR", "open"}, {ops, "deploy froze", "resolved"},
		} {
			_, err := openDB(t, d.home).Exec(`INSERT INTO ledger (bot_id, id, summary, status, first_reported,
				last_reported) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				d.r.bot, r.id, r.summary, r.status, ago(11).UnixMilli(), ago(9).UnixMilli())
			if err != nil {
				t.Fatal(err)
			}
		}
		for i, id := range []string{lena, ops, "gmail:t_nobody"} {
			use := fakeapi.ToolUse{ID: fmt.Sprintf("toolu_x%d", i+1), Name: "mcp__owner__resolve_item", Input: `{"id":"` + id + `"}`}
			d.fake.Queue(fakeapi.Reply{Tool: &use})
		}
		d.quiet()
		calls := len(d.fake.Requests())
		d.r.runNow(t, standup.ID)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)

		reqs := d.fake.Requests()[calls:]
		words, schema := toolDef(t, reqs[0], "mcp__owner__resolve_item")
		if words != _resolveWords || schema != _resolveSchema {
			t.Errorf("resolve_item is %q with schema %s, want %q with %s", words, schema, _resolveWords, _resolveSchema)
		}
		want := []string{
			lena + " is marked resolved when this run ends.",
			"no open item " + ops + ": use an id from <ledger>",
			"no open item gmail:t_nobody: use an id from <ledger>",
		}
		if got := toolResults(t, reqs[len(reqs)-1]); !slices.Equal(got, want) {
			t.Errorf("resolve_item answered %q, want %q", got, want)
		}
		status := column(t, d.home, fmt.Sprintf(
			"SELECT id || '|' || status FROM ledger WHERE bot_id = %d ORDER BY id", d.r.bot))
		wantStatus := []string{lena + "|resolved", ts + "|open", iso + "|open", ops + "|resolved"}
		if !slices.Equal(status, wantStatus) {
			t.Errorf("statuses %q, want %q", status, wantStatus)
		}
	})

	t.Run("briefs.20 an item reported again keeps its first-reported date and updates its last-reported date", func(t *testing.T) {
		reported(iso, "review the retry-loop PR", "open", 11, 9)
		d.script(d.owner("Still waiting on the review.", `[{"id":"`+iso+`","summary":"review the retry-loop PR, due Thursday","status":"open"}]`))
		d.run(t, standup.ID)

		var first, last int64
		var summary string
		err := openDB(t, d.home).QueryRow("SELECT first_reported, last_reported, summary FROM ledger WHERE id = ?", iso).
			Scan(&first, &last, &summary)
		if err != nil {
			t.Fatal(err)
		}
		if first != ago(11).UnixMilli() || last < lastStart(t, d.home) {
			t.Errorf("first reported %d, last reported %d, want first %d and last at the run", first, last, ago(11).UnixMilli())
		}
		if summary != "review the retry-loop PR, due Thursday" {
			t.Errorf("summary %q, want the new one", summary)
		}
	})
}

func TestLedgerBounds(t *testing.T) {
	t.Parallel()
	const (
		fresh = "slack:C_ENG:1796115600.000100"
		stale = "slack:C_ENG:1796200000.000100"
	)
	t.Run("briefs.34 an open item last reported over 30 days ago leaves the ledger and resolve_item's open list, and its row stays", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		ledgerRow(t, d.home, d.r.bot, fresh, "p99 on /charge", "open", 40, 29)
		ledgerRow(t, d.home, d.r.bot, stale, "deploy froze", "open", 40, 31)

		d.script(fakeapi.ToolUse{ID: "toolu_x1", Name: "mcp__owner__resolve_item", Input: `{"id":"` + stale + `"}`})
		calls := len(d.fake.Requests())
		text := d.run(t, standup.ID)

		if !strings.Contains(text, "- "+fresh+": ") || strings.Contains(text, stale) {
			t.Errorf("the first message %q, want the item reported 29 days ago and not the one 31 days ago", text)
		}
		reqs := d.fake.Requests()[calls:]
		want := []string{"no open item " + stale + ": use an id from <ledger>"}
		if got := toolResults(t, reqs[len(reqs)-1]); !slices.Equal(got, want) {
			t.Errorf("resolve_item answered %q, want %q", got, want)
		}
		got := column(t, d.home, fmt.Sprintf("SELECT id || '|' || status FROM ledger WHERE bot_id = %d ORDER BY id", d.r.bot))
		if wantRows := []string{fresh + "|open", stale + "|open"}; !slices.Equal(got, wantRows) {
			t.Errorf("rows %q, want %q", got, wantRows)
		}
	})

	t.Run("briefs.32 a run's <ledger> lists at most 50 items", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		for i := range 51 {
			ledgerRow(t, d.home, d.r.bot, fmt.Sprintf("gmail:t_%02d", i), "waits", "open", 5, 2)
		}
		d.quiet()
		text := d.run(t, standup.ID)
		if n := strings.Count(text, "\n- gmail:t_"); n != 50 || strings.Contains(text, "gmail:t_50") {
			t.Errorf("the first message lists %d items, want 50 without the last by id: %q", n, text)
		}
	})
}

func TestLedgerIDs(t *testing.T) {
	t.Parallel()
	const (
		stamp = "slack:C1:2026-11-25T11:05"
		ts    = "slack:C1:1795604730.000200" // 11:05:30 UTC the same day
	)
	item := func(id string) string { return `[{"id":"` + id + `","summary":"review the PR","status":"open"}]` }
	ledger := func(t *testing.T, d *diary) []string {
		return column(t, d.home, fmt.Sprintf("SELECT id || '|' || status FROM ledger WHERE bot_id = %d ORDER BY id", d.r.bot))
	}

	for _, c := range []struct{ name, first, second string }{
		{"a stamp id written first keeps the row for a ts id of its minute", stamp, ts},
		{"a ts id written first keeps the row for a stamp id of its minute", ts, stamp},
	} {
		t.Run("briefs.35 "+c.name, func(t *testing.T) {
			t.Parallel()
			d := newDiary(t)
			standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
			d.script(d.owner("Review waits.", item(c.first)))
			d.run(t, standup.ID)
			d.script(d.owner("Review still waits.", item(c.second)))
			d.run(t, standup.ID)
			if got, want := ledger(t, d), []string{c.first + "|open"}; !slices.Equal(got, want) {
				t.Errorf("ledger %q, want %q", got, want)
			}
		})
	}

	for _, c := range []struct{ name, open, resolve string }{
		{"resolve_item closes a stamp item given its ts id", stamp, ts},
		{"resolve_item closes a ts item given its stamp id", ts, stamp},
	} {
		t.Run("briefs.35 "+c.name, func(t *testing.T) {
			t.Parallel()
			d := newDiary(t)
			standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
			ledgerRow(t, d.home, d.r.bot, c.open, "review the PR", "open", 3, 1)
			d.script(fakeapi.ToolUse{ID: "toolu_x1", Name: "mcp__owner__resolve_item", Input: `{"id":"` + c.resolve + `"}`})
			d.run(t, standup.ID)
			if got, want := ledger(t, d), []string{c.open + "|resolved"}; !slices.Equal(got, want) {
				t.Errorf("ledger %q, want %q", got, want)
			}
		})
	}

	t.Run("briefs.35 two ts ids of one minute are two items, and resolve_item closes only the one it names", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		first, second := "slack:C1:1795604710.000100", "slack:C1:1795604750.000200" // 11:05:10 and 11:05:50 UTC
		ledgerRow(t, d.home, d.r.bot, first, "review the PR", "open", 3, 1)
		d.script(d.owner("Another waits.", item(second)))
		d.run(t, standup.ID)
		if got, want := ledger(t, d), []string{first + "|open", second + "|open"}; !slices.Equal(got, want) {
			t.Errorf("ledger %q, want %q", got, want)
		}
		d.script(fakeapi.ToolUse{ID: "toolu_x1", Name: "mcp__owner__resolve_item", Input: `{"id":"` + first + `"}`})
		d.run(t, standup.ID)
		if got, want := ledger(t, d), []string{first + "|resolved", second + "|open"}; !slices.Equal(got, want) {
			t.Errorf("ledger %q, want %q", got, want)
		}
	})

	t.Run("briefs.35 an id with no open item of its channel and minute, and a gmail id, are kept as given", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		ledgerRow(t, d.home, d.r.bot, stamp, "review the PR", "open", 3, 1)
		later, other, mail := "slack:C1:1795604760.000100", "slack:C2:1795604700.000100", "gmail:t_lena"
		d.script(d.owner("Three things.", `[{"id":"`+later+`","summary":"a","status":"open"},`+
			`{"id":"`+other+`","summary":"b","status":"open"},{"id":"`+mail+`","summary":"c","status":"open"}]`))
		d.run(t, standup.ID)
		want := []string{mail + "|open", later + "|open", stamp + "|open", other + "|open"}
		if got := ledger(t, d); !slices.Equal(got, want) {
			t.Errorf("ledger %q, want %q", got, want)
		}
	})
}

func TestFollowupLedger(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	ledgerRow(t, d.home, d.r.bot, "slack:C_ENG:1796115600.000100", "p99 on /charge", "open", 3, 1)

	t.Run("briefs.37 a routine run has the ledger and resolve_item", func(t *testing.T) {
		d.quiet()
		calls := len(d.fake.Requests())
		text := d.run(t, standup.ID)
		if !strings.Contains(text, "<ledger>") {
			t.Errorf("a routine's first message %q has no <ledger>", text)
		}
		if tools := toolNames(t, d.fake.Requests()[calls]); !slices.Contains(tools, "mcp__owner__resolve_item") {
			t.Errorf("a routine's tools %q lack resolve_item", tools)
		}
	})

	t.Run("briefs.37 a follow-up run's first message has no ledger and it has no resolve_item", func(t *testing.T) {
		d.quiet()
		calls := len(d.fake.Requests())
		d.r.quit(t)
		addFollowup(t, d.home, d.r.bot, "again", "Check Slack again.", time.Now().Add(-time.Minute))
		d.r = start(d.t, d.home, d.fake)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)

		req := d.fake.Requests()[calls]
		if text := userTexts(t, req)[0]; strings.Contains(text, "<ledger>") {
			t.Errorf("a follow-up's first message has a ledger: %q", text)
		}
		tools := toolNames(t, req)
		if !slices.Contains(tools, "mcp__owner__notify_owner") || slices.Contains(tools, "mcp__owner__resolve_item") {
			t.Errorf("a follow-up's tools %q, want notify_owner and no resolve_item", tools)
		}
	})
}
