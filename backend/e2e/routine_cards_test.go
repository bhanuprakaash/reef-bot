package e2e

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

const (
	_brief  = "Read #eng since the last brief."
	_stale  = "your change to the routine %q was stale (the routine changed since), nothing set"
	_ownWay = "Owner's own words."
)

// weeklySlot is the first slot after now on this weekday at hour:minute in the bot's zone, as unix ms.
func weeklySlot(day time.Weekday, hour, minute int) *int64 {
	now := time.Now().In(zone())
	for i := 0; ; i++ {
		at := time.Date(now.Year(), now.Month(), now.Day()+i, hour, minute, 0, 0, zone())
		if at.After(now) && at.Weekday() == day {
			ms := at.UnixMilli()
			return &ms
		}
	}
}

func TestRoutineCards(t *testing.T) {
	t.Parallel()

	shapes := func(t *testing.T) *deck {
		d := newDeck(t)
		d.readOutside(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		return d
	}

	t.Run("timers.67 set_routine for a new routine makes a card and writes nothing", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		snap := d.ask(t, "brief me every weekday at 8:30", setRoutine("Morning brief", "weekdays 08:30", _brief, ""))
		card := newest(t, snap)
		wantCard(t, card, _brief, api.RoutineChange{Name: "Morning brief", Schedule: "weekdays 08:30", Next: slot(true, 8, 30)})
		equal(t, "the answer", d.results(t)[0], _routineHeld)
		if len(snap.Cards) != 1 || routine(snap, "Morning brief") != nil {
			t.Errorf("cards %+v, timers %+v, want one card and no such routine", snap.Cards, snap.Timers)
		}
	})

	t.Run("cards.60 a routine card names a source its instruction uses that is off; one that removes or pauses it names none", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		d.r.connect(t, `[]`)
		const does = "Read #eng in Slack and tell Sam what is new."
		snap := d.ask(t, "brief me on eng", setRoutine("Eng brief", "daily 09:00", does, ""),
			setRoutine("Later", "daily 09:00", does, `,"paused":true`),
			setRoutine("Standup", "weekdays 09:00", "Summarise Slack.", `,"remove":true`))
		var needs [][]string
		for _, c := range snap.Cards {
			needs = append(needs, c.Needs)
		}
		if want := [][]string{{"slack"}, nil, nil}; !reflect.DeepEqual(needs, want) {
			t.Errorf("the cards' needs %q, want %q", needs, want)
		}
	})

	t.Run("timers.44 a call with nothing to propose is answered with why, and makes no card", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		snap := d.ask(t, "oops", setRoutine("Other", "sometimes 9", "x", ""),
			setRoutine("Nope", "daily 09:00", "x", `,"remove":true`),
			setRoutine("Nope", "daily 09:00", "x", `,"rename_to":"Other"`),
			setRoutine("  ", "daily 09:00", "x", ""))
		got := d.results(t)
		equal(t, "a bad schedule", got[0], `a schedule is "daily HH:MM", "weekdays HH:MM", "fridays HH:MM" (any one weekday) or "every Nm": "sometimes 9"`)
		equal(t, "remove with no routine", got[1], `no routine named "Nope"; <timers> lists them`)
		equal(t, "rename with no routine", got[2], `no routine named "Nope"; <timers> lists them`)
		equal(t, "a blank name", got[3], "name and prompt are required")
		if len(snap.Cards) != 0 {
			t.Errorf("cards %+v, want none", snap.Cards)
		}
	})

	t.Run("timers.20 Set it writes the routine once, in the transaction that ends the card", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		card := newest(t, d.ask(t, "brief me every weekday at 8:30", setRoutine("Morning brief", "weekdays 08:30", _brief, "")))
		done := d.set(t, card, `{"accept":true}`)
		if done.State != api.CardDone || done.Final != _brief {
			t.Fatalf("click: %+v", done)
		}
		d.wantRoutine(t, api.Timer{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _brief, Next: slot(true, 8, 30)})

		// The owner rewrites it in Work; a second click changes nothing.
		if res := d.r.patchTimer(t, routine(d.now(t), "Morning brief").ID, `{"prompt":"`+_ownWay+`"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		if again := d.set(t, card, `{"accept":true,"text":"Typed after."}`); again.State != api.CardDone || again.Final != _brief {
			t.Errorf("a second click: %+v", again)
		}
		d.wantRoutine(t, api.Timer{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _ownWay, Next: slot(true, 8, 30)})
	})

	t.Run("timers.67 a change shows the routine as it was, and writes nothing", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _ownWay})
		snap := d.ask(t, "make it daily", _listTimers, setRoutine("morning BRIEF", "daily 09:15", "Read #eng each morning.", ""),
			setRoutine("Standup", "daily 09:00", "x", `,"rename_to":"MORNING BRIEF"`))
		d.heard(t, "make it daily")
		card := newest(t, snap)
		wantCard(t, card, "Read #eng each morning.", api.RoutineChange{
			Name: "Morning brief", Schedule: "daily 09:15", Next: slot(false, 9, 15),
			Old: &api.Routine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _ownWay}})
		equal(t, "a rename to another routine's name", d.results(t)[2], `a routine named "MORNING BRIEF" already exists`)
		if len(snap.Cards) != 1 {
			t.Errorf("cards %+v, want one", snap.Cards)
		}
		d.wantRoutine(t, api.Timer{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _ownWay, Next: slot(true, 8, 30)})
	})

	t.Run("timers.21 Edit first writes the routine with the owner's instruction", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _ownWay})
		card := newest(t, d.ask(t, "make it daily", _listTimers, setRoutine("morning BRIEF", "daily 09:15", "Read #eng each morning.", "")))
		done := d.set(t, card, `{"accept":true,"text":"Read #eng and #ops each morning."}`)
		if done.State != api.CardDone || done.Text != "Read #eng each morning." || done.Final != "Read #eng and #ops each morning." {
			t.Fatalf("click: %+v", done)
		}
		d.wantRoutine(t, api.Timer{Name: "Morning brief", Schedule: "daily 09:15",
			Prompt: "Read #eng and #ops each morning.", Next: slot(false, 9, 15)})
	})

	t.Run("timers.67 a routine can be paused", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "daily 09:15", Prompt: "Read #eng and #ops each morning."})
		snap := d.ask(t, "pause it", setRoutine("Morning brief", "daily 09:15", "Read #eng and #ops each morning.", `,"paused":true`))
		d.heard(t, "pause it")
		card := newest(t, snap)
		wantCard(t, card, "Read #eng and #ops each morning.", api.RoutineChange{
			Name: "Morning brief", Schedule: "daily 09:15", Paused: true,
			Old: &api.Routine{Name: "Morning brief", Schedule: "daily 09:15", Prompt: "Read #eng and #ops each morning."}})

		d.set(t, card, `{"accept":true}`)
		d.wantRoutine(t, api.Timer{Name: "Morning brief", Schedule: "daily 09:15",
			Prompt: "Read #eng and #ops each morning.", Paused: true})
	})

	t.Run("timers.67 a routine can be renamed, and unpausing sets its next slot", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "daily 09:15",
			Prompt: "Read #eng and #ops each morning.", Paused: true})
		snap := d.ask(t, "rename it", setRoutine("Morning brief", "daily 09:15", "Read #eng and #ops each morning.", `,"rename_to":"Dawn brief"`))
		d.heard(t, "rename it")
		card := newest(t, snap)
		wantCard(t, card, "Read #eng and #ops each morning.", api.RoutineChange{
			Name: "Morning brief", Schedule: "daily 09:15", RenameTo: "Dawn brief", Next: slot(false, 9, 15),
			Old: &api.Routine{Name: "Morning brief", Schedule: "daily 09:15", Prompt: "Read #eng and #ops each morning.", Paused: true}})

		d.set(t, card, `{"accept":true}`)
		snap = d.now(t)
		d.wantRoutine(t, api.Timer{Name: "Dawn brief", Schedule: "daily 09:15",
			Prompt: "Read #eng and #ops each morning.", Next: slot(false, 9, 15)})
		if routine(snap, "Morning brief") != nil {
			t.Errorf("timers %+v, want no routine under the old name", snap.Timers)
		}
	})

	t.Run("timers.67 a routine can be removed", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Dawn brief", Schedule: "daily 09:15", Prompt: "Read #eng and #ops each morning."})
		snap := d.ask(t, "drop it", setRoutine("Dawn brief", "daily 09:15", "Read #eng and #ops each morning.", `,"remove":true`))
		d.heard(t, "drop it")
		card := newest(t, snap)
		wantCard(t, card, "Read #eng and #ops each morning.", api.RoutineChange{
			Name: "Dawn brief", Schedule: "daily 09:15", Remove: true,
			Old: &api.Routine{Name: "Dawn brief", Schedule: "daily 09:15", Prompt: "Read #eng and #ops each morning."}})
		equal(t, "the answer", d.results(t)[0], _routineHeld)
		if routine(snap, "Dawn brief") == nil {
			t.Errorf("timers %+v, want the routine kept until the click", snap.Timers)
		}

		d.set(t, card, `{"accept":true}`)
		snap = d.now(t)
		if routine(snap, "Dawn brief") != nil || routine(snap, "Standup") == nil {
			t.Errorf("timers %+v, want Standup only", snap.Timers)
		}
	})

	t.Run("timers.38 set_routine with a weekly schedule makes a card, and Set it writes that schedule", func(t *testing.T) {
		t.Parallel()
		d := shapes(t)
		snap := d.ask(t, "brief me Fridays at 4", setRoutine("Friday brief", "fridays 16:00", _brief, ""))
		card := newest(t, snap)
		next := weeklySlot(time.Friday, 16, 0)
		wantCard(t, card, _brief, api.RoutineChange{Name: "Friday brief", Schedule: "fridays 16:00", Next: next})
		equal(t, "the answer", d.results(t)[0], _routineHeld)

		d.set(t, card, `{"accept":true}`)
		d.wantRoutine(t, api.Timer{Name: "Friday brief", Schedule: "fridays 16:00", Prompt: _brief, Next: next})
	})

	t.Run("timers.20 a routine is written once across a reefd restart, and a click it was stopped in is never done", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		evening := newest(t, d.ask(t, "evening", setRoutine("Evening brief", "daily 18:00", "Say goodnight.", "")))
		night := newest(t, d.ask(t, "night", setRoutine("Night brief", "daily 23:00", "Say sleep well.", "")))
		d.set(t, evening, `{"accept":true}`)

		d.r.quit(t)
		// reefd stopped in the click on the night card, after it was stored as answered.
		if _, err := openDB(t, d.home).Exec("UPDATE cards SET state = 'answered' WHERE id = ?", night.ID); err != nil {
			t.Fatal(err)
		}
		d.r = start(t, d.home, d.fake)
		d.feed = d.r.watch(t)

		snap := d.feed.until(t, "the chat", first)
		if len(snap.Cards) != 2 || snap.Cards[0].State != api.CardDone || snap.Cards[1].State != api.CardUnsure {
			t.Errorf("cards %+v, want the evening card done and the night card unsure", snap.Cards)
		}
		d.set(t, evening, `{"accept":true}`)
		d.set(t, night, `{"accept":true}`)
		snap = d.now(t)
		if got := column(t, d.home, "SELECT name FROM timers WHERE kind = 'routine'"); len(got) != 1 || got[0] != "Evening brief" {
			t.Errorf("routines %v, want Evening brief once", got)
		}
		if routine(snap, "Night brief") != nil {
			t.Errorf("timers %+v, want no Night brief", snap.Timers)
		}
		d.ask(t, "hello")
		d.heard(t, "hello", `[Update: Sam set the routine "Evening brief"]`,
			`[Update: your change to the routine "Night brief" may have been set before a restart; check <timers>]`)
	})

	t.Run("timers.31 Set it in one tab shows the routine in every open tab", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		card := newest(t, d.ask(t, "brief me every weekday at 8:30", setRoutine("Morning brief", "weekdays 08:30", _brief, "")))
		other := d.r.watch(t)
		other.until(t, "the other tab's first snapshot", first)
		d.set(t, card, `{"accept":true}`)
		listed := func(s api.Snapshot) bool { return routine(s, "Morning brief") != nil }
		d.feed.until(t, "the tab that clicked lists the routine", listed)
		other.until(t, "the other tab lists the routine", listed)
	})

	t.Run("timers.22 an owner edit in Work makes a pending card stale, and Set it then writes nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		lunch := d.r.newRoutine(t, api.NewRoutine{Name: "Lunch", Schedule: "daily 12:00", Prompt: "Order food."})

		edited := newest(t, d.ask(t, "change standup", _listTimers, setRoutine("Standup", "weekdays 09:00", "New instruction.", "")))
		if res := d.r.patchTimer(t, standup.ID, `{"prompt":"`+_ownWay+`"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		got := d.set(t, edited, `{"accept":true}`)
		if got.State != api.CardStale || got.Result != "the routine changed since" {
			t.Errorf("card %+v, want stale", got)
		}
		d.wantRoutine(t, api.Timer{Name: "Standup", Schedule: "weekdays 09:00", Prompt: _ownWay, Next: standup.Next})

		deleted := newest(t, d.ask(t, "change lunch", setRoutine("Lunch", "daily 12:30", "Order food.", "")))
		d.heard(t, "change lunch", "[Update: "+fmt.Sprintf(_stale, "Standup")+"]")
		d.deleteTimer(t, lunch.ID)
		if got := d.set(t, deleted, `{"accept":true}`); got.State != api.CardStale {
			t.Errorf("card %+v, want stale", got)
		}
		if routine(d.now(t), "Lunch") != nil {
			t.Error("Set it brought back a routine the owner deleted")
		}

		created := newest(t, d.ask(t, "add tea", setRoutine("Tea", "daily 15:00", "Brew.", "")))
		d.heard(t, "add tea", "[Update: "+fmt.Sprintf(_stale, "Lunch")+"]")
		d.r.newRoutine(t, api.NewRoutine{Name: "Tea", Schedule: "daily 16:00", Prompt: "Owner's tea."})
		if got := d.set(t, created, `{"accept":true}`); got.State != api.CardStale {
			t.Errorf("card %+v, want stale", got)
		}
		if tea := routine(d.now(t), "Tea"); tea == nil || tea.Schedule != "daily 16:00" || tea.Prompt != "Owner's tea." {
			t.Errorf("Tea is %+v, want the owner's", tea)
		}
	})

	t.Run("timers.23 a retried run that proposes the same change finds the existing card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=2s")
		set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__routines__set_routine",
			Input: `{"name":"Morning brief","schedule":"weekdays 08:30","prompt":"` + _brief + `"}`}
		again := set
		again.ID = "toolu_2"
		// Run 1 proposes and then hits a server error; the owner clicks Set it while it waits; run 2
		// proposes the same change again.
		d.readOutside(t)
		d.fake.Queue(fakeapi.Reply{Tool: &set}, fakeapi.Reply{Status: http.StatusInternalServerError})
		d.r.send(t, "m2", "brief me")
		waiting := d.feed.until(t, "the card shows while the message waits", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Cards) == 1 && len(s.Messages) == 3 && s.Messages[2].Status == api.StatusPending
		})
		if got := d.set(t, waiting.Cards[0], `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		d.fake.Queue(fakeapi.Reply{Tool: &again}, fakeapi.Reply{Text: "Already set."})
		snap := d.feed.until(t, "the retry commits", committed(4))

		if len(snap.Cards) != 1 || snap.Cards[0].ID != waiting.Cards[0].ID || snap.Cards[0].State != api.CardDone {
			t.Errorf("cards %+v, want only the first, done", snap.Cards)
		}
		equal(t, "the retry was told", d.results(t)[0],
			`This was already proposed: Sam set the routine "Morning brief". Don't propose it again.`)
		if got := column(t, d.home, "SELECT name FROM timers WHERE kind = 'routine'"); len(got) != 1 {
			t.Errorf("routines %v, want one", got)
		}
	})

	t.Run("timers.35 a routine's id from <timers> as the name means that routine, which keeps its name", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		morning := d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _brief})

		snap := d.ask(t, "move my morning brief to 9",
			setRoutine(fmt.Sprintf("r%d", morning.ID), "weekdays 09:00", _brief, ""))
		card := newest(t, snap)
		wantCard(t, card, _brief, api.RoutineChange{
			Name: "Morning brief", Schedule: "weekdays 09:00", Next: slot(true, 9, 0),
			Old: &api.Routine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _brief}})

		d.set(t, card, `{"accept":true}`)
		d.wantRoutine(t, api.Timer{Name: "Morning brief", Schedule: "weekdays 09:00", Prompt: _brief, Next: slot(true, 9, 0)})
		if got := column(t, d.home, "SELECT name FROM timers WHERE kind = 'routine'"); len(got) != 1 {
			t.Errorf("routines %v, want only Morning brief", got)
		}
	})

	t.Run("timers.65 instructions the run hasn't read are not replaced: it is told them once, then a rewrite is a card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: _brief})
		rewrite := setRoutine("Morning brief", "weekdays 09:00", "Catch me up on everything.", "")

		snap := d.ask(t, "move my morning brief to 9", rewrite, setRoutine("Morning brief", "weekdays 09:00", _brief, ""))
		got := d.results(t)
		if len(got) != 2 || !strings.HasPrefix(got[0], "Not proposed") || !strings.Contains(got[0], "\n"+_brief+"\n") {
			t.Errorf("answers %q, want the first refused with the instructions", got)
		}
		if len(snap.Cards) != 1 || snap.Cards[0].Text != _brief {
			t.Errorf("cards %+v, want one that keeps the instructions", snap.Cards)
		}

		d.r.newRoutine(t, api.NewRoutine{Name: "Evening brief", Schedule: "weekdays 18:00", Prompt: "Say what's left."})
		snap = d.ask(t, "make it cover everything", rewrite, setRoutine("Evening brief", "weekdays 18:00", "Wrap up.", ""), rewrite)
		if got := d.results(t); !strings.Contains(got[1], "\nSay what's left.\n") {
			t.Errorf("answers %q, want the evening brief's refused with its own instructions", got)
		}
		if c := newest(t, snap); len(snap.Cards) != 2 || c.Text != "Catch me up on everything." || c.State != api.CardPending {
			t.Errorf("cards %+v, want the rewrite proposed at the second call", snap.Cards)
		}

		snap = d.ask(t, "shorter", _listTimers, setRoutine("Morning brief", "weekdays 09:00", "Be short.", ""))
		if c := newest(t, snap); c.Text != "Be short." || c.State != api.CardPending {
			t.Errorf("cards %+v, want the rewrite proposed at once after list_timers", snap.Cards)
		}
	})

	t.Run("timers.24 a newer set_routine for the same routine replaces its older pending card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		older := newest(t, d.ask(t, "brief me", setRoutine("Morning brief", "weekdays 08:30", _brief, "")))
		snap := d.ask(t, "no, daily", setRoutine("morning BRIEF", "daily 09:00", "Newer.", ""),
			setRoutine("Standup", "weekdays 09:00", "Summarise Slack.", ""))
		var states []string
		for _, c := range snap.Cards {
			states = append(states, c.State)
		}
		if want := []string{api.CardReplaced, api.CardPending, api.CardPending}; !reflect.DeepEqual(states, want) {
			t.Fatalf("card states %v, want %v: only the same routine's card is replaced", states, want)
		}
		if got := d.set(t, older, `{"accept":true}`); got.State != api.CardReplaced {
			t.Errorf("a click on the replaced card: %+v", got)
		}
		if len(d.now(t).Timers) != 0 {
			t.Errorf("timers %+v, want nothing written by the replaced card", d.now(t).Timers)
		}

		d.set(t, snap.Cards[1], `{"accept":true}`)
		d.wantRoutine(t, api.Timer{Name: "morning BRIEF", Schedule: "daily 09:00", Prompt: "Newer.", Next: slot(false, 9, 0)})
		d.ask(t, "thanks")
		d.heard(t, "thanks", `[Update: the card for the routine "Morning brief" was replaced by a newer one]`,
			`[Update: Sam set the routine "morning BRIEF"]`)
	})
}
