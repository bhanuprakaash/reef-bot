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
		`slack:C_ENG:2026-11-25T11:05 or gmail:t_lena"}},"required":["id"],` +
		`"$schema":"http://json-schema.org/draft-07/schema#"}`
)

func TestLedger(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	scout := d.r.create(t, "Scout")
	rows := func() []string {
		return column(t, d.home, fmt.Sprintf(
			"SELECT id || '|' || summary || '|' || status FROM ledger WHERE bot_id = %d ORDER BY id", d.r.bot))
	}
	day := func(s string) int64 {
		at, err := time.ParseInLocation(time.DateOnly, s, zone()) // a day in the bot's zone, as the ledger shows it
		if err != nil {
			t.Fatal(err)
		}
		return at.UnixMilli()
	}
	// reported writes an item of the bot's ledger that a brief first and last reported on those days.
	reported := func(id, summary, status, first, last string) {
		t.Helper()
		_, err := openDB(t, d.home).Exec(`INSERT INTO ledger (bot_id, id, summary, status, first_reported,
			last_reported) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET
			first_reported = excluded.first_reported, last_reported = excluded.last_reported`,
			d.r.bot, id, summary, status, day(first), day(last))
		if err != nil {
			t.Fatal(err)
		}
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

	t.Run("briefs.19 a run's <ledger> lists its bot's open items, with when each was asked", func(t *testing.T) {
		reported(lena, "Lena waits for the invoice", "open", "2026-11-30", "2026-12-03")
		reported(iso, "review the retry-loop PR", "open", "2026-12-01", "2026-12-03")
		reported(ts, "p99 on /charge", "open", "2026-12-02", "2026-12-03")
		reported(ops, "deploy froze", "resolved", "2026-11-30", "2026-12-03") // resolved: left out
		_, err := openDB(t, d.home).Exec(`INSERT INTO ledger (bot_id, id, summary, status, first_reported,
			last_reported) VALUES (?, 'slack:C_ENG:2026-11-20T10:00', 'Scout only', 'open', ?, ?)`,
			scout, day("2026-11-20"), day("2026-11-21"))
		if err != nil {
			t.Fatal(err)
		}

		d.quiet()
		calls := len(d.fake.Requests())
		d.r.runNow(t, standup.ID)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)

		text := userTexts(t, d.fake.Requests()[calls])[0]
		want := "\n</bookmarks>\n<ledger>\nOpen items earlier runs reported:\n" +
			"- " + lena + ": first reported 2026-11-30, last reported 2026-12-03: Lena waits for the invoice\n" +
			"- " + iso + ": asked 2026-11-25, last reported 2026-12-03: review the retry-loop PR\n" +
			"- " + ts + ": asked 2026-12-01, last reported 2026-12-03: p99 on /charge\n</ledger>"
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
				d.r.bot, r.id, r.summary, r.status, day("2026-12-01"), day("2026-12-03"))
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
		reported(iso, "review the retry-loop PR", "open", "2026-12-01", "2026-12-03")
		d.script(d.owner("Still waiting on the review.", `[{"id":"`+iso+`","summary":"review the retry-loop PR, due Thursday","status":"open"}]`))
		d.run(t, standup.ID)

		var first, last int64
		var summary string
		err := openDB(t, d.home).QueryRow("SELECT first_reported, last_reported, summary FROM ledger WHERE id = ?", iso).
			Scan(&first, &last, &summary)
		if err != nil {
			t.Fatal(err)
		}
		if first != day("2026-12-01") || last < lastStart(t, d.home) {
			t.Errorf("first reported %d, last reported %d, want first %d and last at the run", first, last, day("2026-12-01"))
		}
		if summary != "review the retry-loop PR, due Thursday" {
			t.Errorf("summary %q, want the new one", summary)
		}
	})
}
