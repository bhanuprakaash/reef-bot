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
		"brief reports it again. Needs no message to the owner: they see `closed`."
	_resolveSchema = `{"type":"object","properties":{"id":{"type":"string","pattern":"^(slack|gmail):\\S+$",` +
		`"description":"the item's ` + "`id`" + ` from the tool result or <ledger>, e.g. ` +
		`slack:C_ENG:1795604700.000100 or gmail:t_lena"},"closed":{"type":"string","description":` +
		`"one short line the owner reads after \"Closed:\": what it was and why it's closed, e.g. ` +
		`\"Review of Omar's PR. You merged it on Tuesday.\" or \"Invoice for Lena. You said it's sent.\""}},` +
		`"required":["id","closed"],"$schema":"http://json-schema.org/draft-07/schema#"}`
)

// resolveCall closes the item with the line the owner reads; the nth call of a test.
func resolveCall(n int, id, closed string) fakeapi.ToolUse {
	return fakeapi.ToolUse{ID: fmt.Sprintf("toolu_r%d", n), Name: "mcp__owner__resolve_item",
		Input: fmt.Sprintf(`{"id":%q,"closed":%q}`, id, closed)}
}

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
		for i, c := range [][2]string{{lena, "Invoice for Lena. Sent."}, {ops, "Deploy. Done."}, {"gmail:t_nobody", "x"}, {ts, " "}} {
			use := resolveCall(i+1, c[0], c[1])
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
			"say in `closed` what it was and why it's closed: nothing was closed",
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

		d.script(resolveCall(1, stale, "It is done."))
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
			d.script(resolveCall(1, c.resolve, "It is done."))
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
		d.script(resolveCall(1, first, "It is done."))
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

func TestLedgerClosed(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	const (
		lena = "gmail:t_lena"
		p99  = "gmail:t_p99"
		ops  = "gmail:t_ops"
	)
	ledgerRow(t, d.home, d.r.bot, lena, "Lena waits for the invoice", "open", 3, 1)
	ledgerRow(t, d.home, d.r.bot, p99, "p99 on /charge", "open", 3, 1)
	ledgerRow(t, d.home, d.r.bot, ops, "deploy froze", "open", 3, 1)
	want := func(t *testing.T, m api.Message, text string, lines ...string) {
		t.Helper()
		if m.Text != text || !slices.Equal(m.Brief.Lines, lines) {
			t.Errorf("the brief has text %q and lines %q, want %q and %q", m.Text, m.Brief.Lines, text, lines)
		}
	}

	d.script(resolveCall(1, lena, "Invoice for Lena."), resolveCall(2, lena, "Invoice for Lena. You sent\nit."))
	d.run(t, standup.ID)
	t.Run("briefs.38 a run that closes an item and tells nothing leaves a brief of that line alone, also after a restart", func(t *testing.T) {
		want(t, d.brief(t), "", "Closed: Invoice for Lena. You sent it.")
		if got := d.r.bots(t)[0].Preview; got != "Closed: Invoice for Lena. You sent it." {
			t.Errorf("the sidebar preview %q, want the closed line", got)
		}
		d.r.quit(t)
		d.r = start(d.t, d.home, d.fake)
		d.briefs--
		want(t, d.brief(t), "", "Closed: Invoice for Lena. You sent it.")
	})

	t.Run("briefs.38 a failed run closes nothing and says nothing", func(t *testing.T) {
		use := resolveCall(3, p99, "p99 is back to normal.")
		d.fake.Queue(fakeapi.Reply{Tool: &use}, fakeapi.Reply{Status: http.StatusForbidden})
		d.r.runNow(t, standup.ID)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)
		if m := d.brief(t); m.Brief.Error == "" || len(m.Brief.Lines) != 0 {
			t.Errorf("the failed run left %+v, want its error box with no line", m.Brief)
		}
		got := column(t, d.home, "SELECT status FROM ledger WHERE id = '"+p99+"'")
		if !slices.Equal(got, []string{"open"}) {
			t.Errorf("the item is %q after a failed run, want open", got)
		}
	})

	t.Run("briefs.38 a resolved item of notify_owner and resolve_item are lines above the text, one for each item", func(t *testing.T) {
		items := `[{"id":"` + p99 + `","summary":"p99 is back to normal","status":"resolved"},` +
			`{"id":"gmail:t_new","summary":"answered before it was reported","status":"resolved"},` +
			`{"id":"` + lena + `","summary":"Lena has the invoice","status":"resolved"}]`
		d.script(d.owner("Two things closed.", items), resolveCall(5, ops, "The deploy. It went out."))
		d.run(t, standup.ID)
		want(t, d.brief(t), "Two things closed.", "Closed: p99 is back to normal", "Closed: The deploy. It went out.")
	})

	t.Run("briefs.38 an item closed and reported open again in one run gives no line, and stays open", func(t *testing.T) {
		ledgerRow(t, d.home, d.r.bot, "gmail:t_back", "Ines waits for the forecast", "open", 3, 1)
		item := func(status string) string {
			return `[{"id":"gmail:t_back","summary":"Ines waits again","status":"` + status + `"}]`
		}
		again := d.owner("Ines asked again.", item("open"))
		again.ID = "toolu_again"
		d.script(d.owner("Ines has it.", item("resolved")), again)
		d.run(t, standup.ID)
		want(t, d.brief(t), "Ines has it.\n\nInes asked again.")
	})

	t.Run("briefs.38 a run that half reads a source, closes an item and tells nothing says both", func(t *testing.T) {
		d.script(d.slack("read_channel", `{"channel_id":"eng","limit":1}`), resolveCall(6, "gmail:t_back", "Forecast for Ines. She has it."))
		d.run(t, standup.ID)
		want(t, d.brief(t), "", _halfLine, "Closed: Forecast for Ines. She has it.")
	})
}

func TestChatCloses(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	const lena = "gmail:t_lena"
	c := newChat(t, d.r, d.fake)
	ask := func(t *testing.T, text string, uses ...fakeapi.ToolUse) []string {
		t.Helper()
		for _, use := range uses {
			d.fake.Queue(fakeapi.Reply{Tool: &use})
		}
		c.ask(t, text, fakeapi.Reply{Text: "OK."})
		reqs := d.fake.Requests()
		return toolResults(t, reqs[len(reqs)-1])
	}
	list := fakeapi.ToolUse{ID: "toolu_list", Name: "mcp__owner__resolve_item", Input: `{}`}

	t.Run("briefs.40 with no item open, resolve_item in the chat says so", func(t *testing.T) {
		got := ask(t, "it's sent", list)
		if want := []string{"no item is open: there is nothing to close"}; !slices.Equal(got, want) {
			t.Errorf("resolve_item answered %q, want %q", got, want)
		}
	})

	t.Run("briefs.40 resolve_item in the chat lists the open items, then closes one at once and leaves its line in the chat", func(t *testing.T) {
		ledgerRow(t, d.home, d.r.bot, lena, "Lena waits for the invoice", "open", 3, 1)
		list.ID = "toolu_list2"
		got := ask(t, "I sent Lena the invoice", list, resolveCall(1, lena, " "),
			resolveCall(2, lena, "Invoice for Lena. You said\nit's sent."), resolveCall(3, lena, "Again."))
		if len(got) != 4 || !strings.Contains(got[0], "- "+lena+": first reported ") ||
			!strings.HasSuffix(got[0], "Lena waits for the invoice\n</ledger>") {
			t.Fatalf("resolve_item answered %q, want the open items first", got)
		}
		want := []string{
			"say in `closed` what it was and why it's closed: nothing was closed",
			`Closed. The owner sees "Closed: Invoice for Lena. You said it's sent." in the chat.`,
			"no open item " + lena + ": use an id from <ledger>\nClosed already for this message: Invoice for Lena. You said it's sent.",
		}
		if !slices.Equal(got[1:], want) {
			t.Errorf("resolve_item answered %q, want %q", got[1:], want)
		}
		if got := column(t, d.home, "SELECT status FROM ledger"); !slices.Equal(got, []string{"resolved"}) {
			t.Errorf("the item is %q, want resolved", got)
		}
		n := d.r.watch(t).until(t, "the first snapshot", first).Notices
		if len(n) != 1 || n[0].Tool != "resolve_item" || n[0].File != "Invoice for Lena. You said it's sent." {
			t.Errorf("notices %+v, want the closed line", n)
		}
	})
	t.Run("briefs.40 listing the open items in the chat counts as a read of chat", func(t *testing.T) {
		got := column(t, d.home, "SELECT coalesce(reads, '') FROM runs ORDER BY id")
		if want := []string{"", `["chat"]`}; len(got) != 2 || strings.Contains(got[0], "chat") || got[1] != want[1] {
			t.Errorf("the runs read %q, want %q", got, want)
		}
	})
}
