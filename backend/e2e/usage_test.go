package e2e

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func (r *reefd) usage(t *testing.T) api.Usage {
	t.Helper()
	var u api.Usage
	decode(t, r.get(t, "/api/usage"), &u)
	return u
}

// seedUsage is a reefd whose Reef and Coder bots have runs and one job over the last 7 days and
// before; today is the start of the bot's day.
func seedUsage(t *testing.T) (r *reefd, reef, coder int64, today time.Time) {
	t.Helper()
	home := t.TempDir()
	r = start(t, home, fakeapi.New(t))
	reef = r.bot
	coder = r.create(t, "Coder")
	now := time.Now().In(zone())
	today = time.Date(now.Year(), now.Month(), now.Day(), 0, 1, 0, 0, zone())
	day := func(ago int) int64 { return today.AddDate(0, 0, -ago).UnixMilli() }
	db := openDB(t, home)
	for _, run := range []struct {
		bot int64
		at  int64
		usd float64
	}{
		{reef, day(0), 0.50},
		{coder, day(3), 1.25},
		{reef, day(6), 0.25},
		{reef, day(7), 9.00}, // before the 7 days
	} {
		if _, err := db.Exec(`INSERT INTO runs (bot_id, started_at, ended_at, kind, usd)
			VALUES (?, ?, ?, 'chat', ?)`, run.bot, run.at, run.at, run.usd); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch,
		base, usd, verifier_usd, created_at, updated_at, last_event_at, ended_at)
		VALUES ('jabc123', ?, 'k1', 'code', '{}', '/tmp/x', 'done', 'reef/jabc123', 'main', 2.00, 0.50, ?, ?, ?, ?)`,
		coder, day(0)+60_000, day(0), day(0), day(0)); err != nil {
		t.Fatal(err)
	}
	return r, reef, coder, today
}

func TestUsage(t *testing.T) {
	t.Parallel()

	t.Run("usage.2 the tiles show the literal totals, a job's verifier cost included, by this Mac's days", func(t *testing.T) {
		t.Parallel()
		r, _, _, _ := seedUsage(t)
		u := r.usage(t)
		if u.Today != 3.00 || u.Week != 4.50 || u.Jobs != 2.50 {
			t.Errorf("today %v, week %v, jobs %v; want 3.00, 4.50, 2.50", u.Today, u.Week, u.Jobs)
		}
	})

	t.Run("usage.4 a bar per day for the last 7 days, oldest first, today last", func(t *testing.T) {
		t.Parallel()
		r, _, _, today := seedUsage(t)
		u := r.usage(t)
		var want []api.UsageDay
		for ago := 6; ago >= 0; ago-- {
			want = append(want, api.UsageDay{Date: today.AddDate(0, 0, -ago).Format(time.DateOnly)})
		}
		want[0].USD, want[3].USD, want[6].USD = 0.25, 1.25, 3.00
		if !slices.Equal(u.Days, want) {
			t.Errorf("days %+v, want %+v", u.Days, want)
		}
	})

	t.Run("usage.6 each bot carries its jobs' cost and its look", func(t *testing.T) {
		t.Parallel()
		r, _, _, _ := seedUsage(t)
		u := r.usage(t)
		if len(u.Bots) != 2 || u.Bots[0].Jobs != 2.50 || u.Bots[1].Jobs != 0 {
			t.Fatalf("jobs by bot %+v, want Coder 2.50 then Reef 0", u.Bots)
		}
		if u.Bots[0].Look == "" || u.Bots[1].Look == "" {
			t.Errorf("a bot has no look: %+v", u.Bots)
		}
	})

	t.Run("usage.5 each bot's 7-day total, its jobs' included, most first", func(t *testing.T) {
		t.Parallel()
		r, reef, coder, _ := seedUsage(t)
		u := r.usage(t)
		want := []api.UsageBot{
			{ID: coder, Name: "Coder", USD: 3.75, Jobs: 2.50},
			{ID: reef, Name: "Reef", USD: 0.75},
		}
		for i := range u.Bots {
			u.Bots[i].Look, u.Bots[i].Colour = "", ""
		}
		if !slices.Equal(u.Bots, want) {
			t.Errorf("bots %+v, want %+v", u.Bots, want)
		}
	})

	t.Run("usage.3 a deleted bot's cost, its jobs' too, leaves Usage", func(t *testing.T) {
		t.Parallel()
		r, reef, coder, _ := seedUsage(t)
		if res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, coder), ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		after := r.usage(t)
		if after.Today != 0.50 || after.Week != 0.75 || after.Jobs != 0 ||
			len(after.Bots) != 1 || after.Bots[0].ID != reef {
			t.Errorf("after the delete: %+v", after)
		}
	})

	t.Run("usage.3 a tidy that calls the model keeps its cost", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		writeFile(t, b.shared("people.md"), _peopleHead+"- Ravi runs payments\n- Tomas leads infra\n")
		b.fake.Queue(fakeapi.Reply{Text: "Tidied.", Usage: map[string]int{"input_tokens": 20_000}})
		b.night(t)
		if n := len(b.fake.Requests()); n != 1 {
			t.Fatalf("%d model calls, want the tidy's one", n)
		}
		var usd float64
		if err := openDB(t, b.home).QueryRow("SELECT usd FROM runs WHERE kind = 'timer'").Scan(&usd); err != nil || usd <= 0 {
			t.Errorf("the tidy's run cost %v (%v)", usd, err)
		}
	})

	t.Run("usage.3 a follow-up run keeps its cost", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, written, _ := inDays(1)
		f := followups(d.ask(t, "check on Ravi", scheduleCall("check-ravi", written, "Did Ravi reply?")))[0]
		d.fake.Queue(fakeapi.Reply{Text: "Nothing to tell.", Usage: map[string]int{"input_tokens": 20_000}})
		setNext(t, d.home, f.ID, thisMinute().Add(-time.Minute))
		timerRunsEnded(t, d.home, d.fake, 1)
		var usd float64
		if err := openDB(t, d.home).QueryRow("SELECT usd FROM runs WHERE kind = 'timer'").Scan(&usd); err != nil || usd <= 0 {
			t.Errorf("the follow-up run's cost %v (%v)", usd, err)
		}
		if u := d.r.usage(t); u.Today < usd {
			t.Errorf("today %v, want the follow-up's %v in it", u.Today, usd)
		}
	})

	t.Run("usage.3 chat, silent routine, failed and send runs each keep their cost", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		cost := func(t *testing.T, query string) float64 {
			t.Helper()
			var usd float64
			if err := openDB(t, d.home).QueryRow(query).Scan(&usd); err != nil {
				t.Fatal(err)
			}
			return usd
		}
		big := map[string]int{"input_tokens": 20_000}

		card := newest(t, d.propose(t, sendCall(_ship)))
		d.goesOut(_shipOut)
		if status, done := d.click(t, card.ID, `{"accept":true}`); status != http.StatusOK || done.State != api.CardDone {
			t.Fatalf("send: %d %+v", status, done)
		}
		if send := cost(t, "SELECT COALESCE(sum(usd), 0) FROM runs WHERE kind = 'send'"); send <= 0 {
			t.Errorf("the send run's cost %v", send)
		}

		d.fake.Queue(fakeapi.Reply{Text: "Morning.", Usage: big})
		d.r.send(t, "u1", "Morning")
		d.feed.until(t, "the chat run commits", committed(4))
		chat := cost(t, "SELECT usd FROM runs WHERE kind = 'chat' ORDER BY id DESC LIMIT 1")
		if outbox := cost(t, "SELECT meta->>'usd' FROM outbox ORDER BY id DESC LIMIT 1"); chat <= 0 || math.Abs(chat-outbox) > 1e-9 {
			t.Errorf("chat run %v, its reply's cost %v", chat, outbox)
		}

		tm := d.r.newRoutine(t, api.NewRoutine{Name: "Quiet check", Schedule: "daily 08:30", Prompt: "Anything new?"})
		d.fake.Queue(fakeapi.Reply{Text: "Nothing new.", Usage: big})
		d.r.runNow(t, tm.ID)
		timerRunsEnded(t, d.home, d.fake, 1)
		if n := number(t, d.home, "SELECT count(*) FROM outbox WHERE label = 'Quiet check'"); n != 0 {
			t.Fatalf("the silent routine left %d rows", n)
		}
		if routine := cost(t, "SELECT usd FROM runs WHERE kind = 'timer'"); routine <= 0 {
			t.Errorf("the silent routine's run cost %v", routine)
		}

		look := fakeapi.ToolUse{ID: "toolu_look", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
		d.fake.Queue(fakeapi.Reply{Tool: &look, Usage: big}, fakeapi.Reply{Status: http.StatusForbidden})
		d.r.send(t, "u2", "Who is Ravi?")
		d.feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return s.Running == nil && s.Messages[len(s.Messages)-1].Error != ""
		})
		if failed := cost(t, "SELECT usd FROM runs WHERE error IS NOT NULL ORDER BY id DESC LIMIT 1"); failed <= 0 {
			t.Errorf("the failed run's cost %v", failed)
		}

		total := cost(t, "SELECT sum(usd) FROM runs")
		if u := d.r.usage(t); math.Abs(u.Today-total) > 1e-9 || u.Today <= chat {
			t.Errorf("today %v, want every run's %v", u.Today, total)
		}
	})
}
