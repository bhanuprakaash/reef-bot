package e2e

import (
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// restart quits reefd and starts it again on the same home.
func (d *deck) restart(t *testing.T) {
	t.Helper()
	d.r.quit(t)
	d.r = start(t, d.home, d.fake)
	d.feed = d.r.watch(t)
	d.feed.until(t, "the chat", first)
}

// undo is the owner's Undo on the card.
func (d *deck) undo(t *testing.T, id int64) (int, api.Undone) {
	t.Helper()
	res := request(t, d.r.client, http.MethodPost,
		fmt.Sprintf("%s/api/bots/%d/cards/%d/undo", d.r.url, d.r.bot, id), "")
	var u api.Undone
	if res.StatusCode == http.StatusOK {
		decode(t, res, &u)
	}
	return res.StatusCode, u
}

// undone is an Undo that goes through.
func (d *deck) undone(t *testing.T, id int64) {
	t.Helper()
	if status, u := d.undo(t, id); status != http.StatusOK || u.Why != "" || u.Card.Undo != api.UndoUndone {
		t.Fatalf("undo: %d %+v, want it undone", status, u)
	}
}

// refusedUndo is an Undo that writes nothing, for why.
func (d *deck) refusedUndo(t *testing.T, id int64, why string) api.Undone {
	t.Helper()
	status, u := d.undo(t, id)
	if status != http.StatusOK || u.Why != why || u.Card.Undo != api.UndoOpen {
		t.Fatalf("undo: %d %+v, want it refused: %s", status, u, why)
	}
	return u
}

// applied wants the chat's newest card to be done with an Undo, and returns it.
func applied(t *testing.T, s api.Snapshot, kind string) api.Card {
	t.Helper()
	c := newest(t, s)
	if c.Kind != kind || c.State != api.CardDone || c.Undo != api.UndoOpen {
		t.Fatalf("card %+v, want a done %s card with an Undo", c, kind)
	}
	return c
}

// timerRows is every column of the bot's routines and follow-ups, and of their bookmarks.
func timerRows(t *testing.T, home string) []string {
	t.Helper()
	return append(column(t, home, `SELECT json_array(id, bot_id, kind, name, prompt, schedule, paused,
		skills, next_run_at, created_at, updated_at) FROM timers WHERE kind != 'system' ORDER BY id`),
		column(t, home, `SELECT json_array(timer_id, source, since, updated_at) FROM bookmarks
			ORDER BY timer_id, source`)...)
}

// fiveCalls are one change of each kind that applies at once.
func fiveCalls() []call {
	_, at, _ := inDays(2)
	return []call{
		remember("me.md", "Likes oat milk"),
		setPersona("Plan Sam's week. Be brief."),
		setRoutine("Morning brief", "weekdays 08:30", _brief, ""),
		scheduleCall("check-ravi", at, "Did Ravi reply?"),
		setSkillCall("status-update", _statusDesc, _statusText),
	}
}

// wantFive wants the five results of fiveCalls' changes made at once.
func wantFive(t *testing.T, got []string) {
	t.Helper()
	if len(got) != 5 || got[0] != "Saved." || got[1] != "Set." || got[2] != "Set." ||
		!regexp.MustCompile(`^set f\d+ for \w{3}, \w{3} \d+, \d{4}, 09:00`).MatchString(got[3]) || got[4] != "Saved." {
		t.Errorf("results %q", got)
	}
}

var _fiveKinds = []string{api.CardMemory, api.CardPersona, api.CardRoutine, api.CardFollowup, api.CardSkill}

// wantWaiting wants the five changes to be pending cards with nothing written.
func wantWaiting(t *testing.T, d *deck, s api.Snapshot, was string) {
	t.Helper()
	var kinds []string
	for _, c := range s.Cards {
		if c.State != api.CardPending || c.Undo != "" {
			t.Errorf("card %+v, want a pending one with no Undo", c)
		}
		kinds = append(kinds, c.Kind)
	}
	if !slices.Equal(kinds, _fiveKinds) {
		t.Errorf("cards of kinds %v, want %v", kinds, _fiveKinds)
	}
	equal(t, "me.md", readFile(t, filepath.Join(d.home, "memory", "me.md")), _meStarter)
	equal(t, "the persona", persona(t, d.r), was)
	if got := timerRows(t, d.home); len(got) != 0 {
		t.Errorf("timers %v, want none", got)
	}
	noFile(t, skillPath(d.home, d.r.bot, "status-update"))
}

func TestUndo(t *testing.T) {
	t.Parallel()

	t.Run("cards.65 the owner's ask applies each of the five at once, leaves a done card with an Undo and tells the bot nothing more", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		snap := d.ask(t, "all of these", fiveCalls()...)
		wantFive(t, d.results(t))
		var kinds []string
		for _, c := range snap.Cards {
			if c.State != api.CardDone || c.Undo != api.UndoOpen {
				t.Errorf("card %+v, want a done one with an Undo", c)
			}
			kinds = append(kinds, c.Kind)
		}
		if !slices.Equal(kinds, _fiveKinds) {
			t.Errorf("cards of kinds %v, want %v", kinds, _fiveKinds)
		}
		if got := readFile(t, filepath.Join(d.home, "memory", "me.md")); !strings.Contains(got, ": Likes oat milk\n") {
			t.Errorf("me.md %q", got)
		}
		equal(t, "the persona", persona(t, d.r), "Plan Sam's week. Be brief.")
		if routine(snap, "Morning brief") == nil || len(followups(snap)) != 1 {
			t.Errorf("timers %+v, want the routine and the follow-up", snap.Timers)
		}
		equal(t, "SKILL.md", readFile(t, skillPath(d.home, d.r.bot, "status-update")),
			skillMD("status-update", _statusDesc, _statusText))
		d.ask(t, "thanks")
		d.heard(t, "thanks")
	})

	t.Run("cards.66 after an outside read all five wait and nothing is written", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		was := persona(t, d.r)
		d.readOutside(t)
		wantWaiting(t, d, d.ask(t, "all of these", fiveCalls()...), was)
	})

	t.Run("cards.66 in a run with no owner's message all five wait and nothing is written", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		was := persona(t, d.r)
		brief := d.r.newRoutine(t, api.NewRoutine{Name: "Brief", Schedule: "weekdays 08:30", Prompt: "Read #eng."})
		for i, c := range fiveCalls() {
			d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i), Name: c.name, Input: c.input}})
		}
		d.fake.Queue(fakeapi.Reply{Text: "Done."})
		d.r.runNow(t, brief.ID)
		timerRunsEnded(t, d.home, d.fake, 1)
		d.deleteTimer(t, brief.ID)
		wantWaiting(t, d, d.now(t), was)
	})

	t.Run("cards.68 undoing a me.md change after a restart puts the file back to the byte, and a second Undo changes nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		me := filepath.Join(d.home, "memory", "me.md")
		for _, c := range []call{remember("me.md", "Likes oat milk"), editMe("tea", "coffee")} {
			was := "# Me\r\n\r\n- Likes tea"
			writeFile(t, me, was)
			card := applied(t, d.ask(t, "note that", c), api.CardMemory)
			if readFile(t, me) == was {
				t.Fatalf("me.md not written")
			}
			d.restart(t)
			d.undone(t, card.ID)
			equal(t, "me.md", readFile(t, me), was)
			writeFile(t, me, "# Me\n- since\n")
			d.undone(t, card.ID)
			equal(t, "me.md after a second Undo", readFile(t, me), "# Me\n- since\n")
		}
	})

	t.Run("cards.68 undoing a persona after a restart puts the old one back", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		was := persona(t, d.r)
		card := applied(t, d.ask(t, "new job", setPersona("Plan Sam's week.")), api.CardPersona)
		d.restart(t)
		d.undone(t, card.ID)
		equal(t, "the persona", persona(t, d.r), was)
	})

	t.Run("cards.68 undoing a new, a changed and a removed routine after a restart leaves the rows as they were", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		added := applied(t, d.ask(t, "brief me", setRoutine("Morning brief", "weekdays 08:30", _brief, "")), api.CardRoutine)
		d.restart(t)
		d.undone(t, added.ID)
		if got := timerRows(t, d.home); len(got) != 0 {
			t.Errorf("timers %v, want none", got)
		}

		brief := d.r.newRoutine(t, api.NewRoutine{Name: "Evening brief", Schedule: "daily 18:00", Prompt: "Say goodnight."})
		if _, err := openDB(t, d.home).Exec(
			"INSERT INTO bookmarks (timer_id, source, since, updated_at) VALUES (?, 'slack', 1, 2)", brief.ID); err != nil {
			t.Fatal(err)
		}
		was := timerRows(t, d.home)
		for _, c := range []call{
			setRoutine("Evening brief", "daily 19:00", "Say sleep well.", ""),
			setRoutine("Evening brief", "daily 18:00", "Say goodnight.", `,"remove":true`),
		} {
			card := applied(t, d.ask(t, "change it", _listTimers, c), api.CardRoutine)
			if slices.Equal(timerRows(t, d.home), was) {
				t.Fatalf("the routine was not changed")
			}
			d.restart(t)
			d.undone(t, card.ID)
			if got := timerRows(t, d.home); !slices.Equal(got, was) {
				t.Errorf("rows %v, want %v", got, was)
			}
		}
	})

	t.Run("cards.68 undoing a new follow-up after a restart leaves no row of it", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, at, _ := inDays(2)
		card := applied(t, d.ask(t, "check on Ravi", scheduleCall("check-ravi", at, "Did Ravi reply?")), api.CardFollowup)
		d.restart(t)
		d.undone(t, card.ID)
		if got := timerRows(t, d.home); len(got) != 0 {
			t.Errorf("timers %v, want none", got)
		}
	})

	t.Run("cards.68 undoing a skill after a restart puts its file back to the byte, and removes a new one", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		added := applied(t, d.ask(t, "a new one", setSkillCall("status-update", _statusDesc, _statusText)), api.CardSkill)
		d.restart(t)
		d.undone(t, added.ID)
		noFile(t, path)

		was := "---\nname: status-update\ndescription: Old words.\n---\nThe owner's own bytes."
		writeFile(t, path, was)
		changed := applied(t, d.ask(t, "change it", setSkillCall("status-update", _statusDesc, _statusText)), api.CardSkill)
		d.restart(t)
		d.undone(t, changed.ID)
		equal(t, "SKILL.md", readFile(t, path), was)
	})

	t.Run("cards.68 a card with no Undo is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		card := newest(t, d.ask(t, "tea", remember("me.md", "Prefers tea")))
		if status, _ := d.undo(t, card.ID); status != http.StatusBadRequest {
			t.Errorf("undo of a waiting card: %d, want 400", status)
		}
		d.click(t, card.ID, `{"accept":true}`)
		if status, _ := d.undo(t, card.ID); status != http.StatusBadRequest {
			t.Errorf("undo of a clicked card: %d, want 400", status)
		}
		if got := readFile(t, filepath.Join(d.home, "memory", "me.md")); !strings.Contains(got, "Prefers tea") {
			t.Errorf("me.md %q, want the approved line kept", got)
		}
	})

	t.Run("cards.69 a later change elsewhere in me.md stays, and one to the same line is refused with the three texts", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		me := filepath.Join(d.home, "memory", "me.md")
		card := applied(t, d.ask(t, "note that", remember("me.md", "Likes oat milk")), api.CardMemory)
		added := strings.TrimPrefix(readFile(t, me), _meStarter)

		edited := _meStarter + strings.Replace(added, "oat", "soy", 1)
		writeFile(t, me, edited)
		u := d.refusedUndo(t, card.ID, "it was changed since")
		equal(t, "before", u.Before, "")
		equal(t, "after", u.After, added)
		equal(t, "now", u.Now, edited)
		equal(t, "me.md", readFile(t, me), edited)

		writeFile(t, me, "- Typed above\n"+_meStarter+added+"- Typed below\n")
		d.undone(t, card.ID)
		equal(t, "me.md", readFile(t, me), "- Typed above\n"+_meStarter+"- Typed below\n")
	})

	t.Run("cards.69 a persona, a routine and a skill changed since are refused with the three texts and kept", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		was := persona(t, d.r)
		job := applied(t, d.ask(t, "new job", setPersona("Plan Sam's week.")), api.CardPersona)
		if res := d.r.patch(t, d.r.bot, `{"persona":"Typed in Profile."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		u := d.refusedUndo(t, job.ID, "it was changed since")
		equal(t, "before", u.Before, was)
		equal(t, "after", u.After, "Plan Sam's week.")
		equal(t, "now", u.Now, "Typed in Profile.")
		equal(t, "the persona", persona(t, d.r), "Typed in Profile.")

		card := applied(t, d.ask(t, "brief me", setRoutine("Brief", "daily 09:00", "Read #eng.", "")), api.CardRoutine)
		if res := d.r.patchTimer(t, routine(d.now(t), "Brief").ID, `{"prompt":"Typed in Work."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		rows := timerRows(t, d.home)
		u = d.refusedUndo(t, card.ID, "it was changed since")
		const set = "name: Brief\nschedule: daily 09:00\npaused: no\nskills: none\ninstruction: "
		equal(t, "before", u.Before, "")
		equal(t, "after", u.After, set+"Read #eng.")
		equal(t, "now", u.Now, set+"Typed in Work.")
		if got := timerRows(t, d.home); !slices.Equal(got, rows) {
			t.Errorf("rows %v, want %v", got, rows)
		}

		skill := applied(t, d.ask(t, "a skill", setSkillCall("status-update", _statusDesc, _statusText)), api.CardSkill)
		path := skillPath(d.home, d.r.bot, "status-update")
		mine := readFile(t, path) + "One more step.\n"
		writeFile(t, path, mine)
		u = d.refusedUndo(t, skill.ID, "it was changed since")
		equal(t, "now", u.Now, mine)
		equal(t, "SKILL.md", readFile(t, path), mine)
	})

	t.Run("cards.69 a follow-up that ran is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, at, _ := inDays(2)
		card := applied(t, d.ask(t, "check on Ravi", scheduleCall("check-ravi", at, "Did Ravi reply?")), api.CardFollowup)
		id := followups(d.now(t))[0].ID
		d.r.quit(t)
		setNext(t, d.home, id, time.Now().Add(-time.Minute))
		d.fake.Queue(fakeapi.Reply{Text: "Not yet."})
		d.r = start(t, d.home, d.fake)
		timerRunsEnded(t, d.home, d.fake, 1)
		d.refusedUndo(t, card.ID, "it already ran")
	})

	t.Run("cards.69 a new skill a routine names is refused and kept", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		card := applied(t, d.ask(t, "a skill", setSkillCall("status-update", _statusDesc, _statusText)), api.CardSkill)
		d.r.newRoutine(t, api.NewRoutine{Name: "Friday brief", Schedule: "weekdays 16:00", Prompt: "Send my status.",
			Skills: []string{"status-update"}})
		d.refusedUndo(t, card.ID, "used by Friday brief")
		equal(t, "SKILL.md", readFile(t, skillPath(d.home, d.r.bot, "status-update")),
			skillMD("status-update", _statusDesc, _statusText))
	})

	t.Run("cards.70 the bot is told of an undo once", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		card := applied(t, d.ask(t, "note that", remember("me.md", "Likes oat milk")), api.CardMemory)
		d.undone(t, card.ID)
		d.undone(t, card.ID)
		d.ask(t, "hello")
		d.heard(t, "hello", `[Update: Sam undid your change to me.md: "Likes oat milk"]`)
		d.ask(t, "again")
		d.heard(t, "again")
	})

	t.Run("cards.70 the bot is told which line an undone removal put back", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		writeFile(t, filepath.Join(d.home, "memory", "me.md"), _meStarter+"- Likes tea\n")
		card := applied(t, d.ask(t, "forget the tea", editMe("- Likes tea", "")), api.CardMemory)
		d.undone(t, card.ID)
		d.ask(t, "hello")
		d.heard(t, "hello", `[Update: Sam undid your removal from me.md of "- Likes tea"]`)
	})

	t.Run("cards.67 a retried run applies each change once", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=2s")
		me := filepath.Join(d.home, "memory", "me.md")
		writeFile(t, me, _meStarter+"- Likes tea\n")
		d.r.newRoutine(t, api.NewRoutine{Name: "Old brief", Schedule: "daily 18:00", Prompt: "Say goodnight."})
		byID := func(name string) string {
			d.r.newRoutine(t, api.NewRoutine{Name: name, Schedule: "daily 18:00", Prompt: "Say goodnight."})
			return "r" + column(t, d.home, "SELECT id FROM timers WHERE name = '"+name+"'")[0]
		}
		calls := append(fiveCalls(), editMe("Likes tea", "Likes green tea"),
			setRoutine("Old brief", "daily 18:00", "Say goodnight.", `,"remove":true`),
			setRoutine(byID("Late brief"), "daily 18:00", "Say goodnight.", `,"remove":true`),
			setRoutine(byID("Early brief"), "daily 18:00", "Say goodnight.", `,"rename_to":"Dawn"`))
		queue := func(try int) {
			for i, c := range calls {
				d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{
					ID: fmt.Sprintf("toolu_%d_%d", try, i), Name: c.name, Input: c.input}})
			}
		}
		queue(1)
		d.fake.Queue(fakeapi.Reply{Status: http.StatusInternalServerError})
		queue(2)
		d.fake.Queue(fakeapi.Reply{Text: "All done."})
		d.r.send(t, "m1", "all of these")
		snap := d.feed.until(t, "the retry commits", committed(2))

		got := d.results(t)
		if len(got) != 9 {
			t.Fatalf("results %q, want nine", got)
		}
		wantFive(t, got[:5])
		equal(t, "the edit, retried", got[5], "Saved.")
		equal(t, "the removal, retried", got[6], "Set.")
		equal(t, "the removal by id, retried", got[7], "Set.")
		equal(t, "the rename by id, retried", got[8], "Set.")
		if len(snap.Cards) != 9 {
			t.Errorf("cards %+v, want nine", snap.Cards)
		}
		body := readFile(t, me)
		if strings.Count(body, "Likes oat milk") != 1 || strings.Count(body, "Likes green tea") != 1 {
			t.Errorf("me.md %q, want each change once", body)
		}
		if names := column(t, d.home, "SELECT name FROM timers WHERE kind != 'system' ORDER BY name"); !slices.Equal(names,
			[]string{"Dawn", "Morning brief", "check-ravi"}) {
			t.Errorf("timers %v", names)
		}
	})

	t.Run("cards.73 a change made again in the turn that reversed it is refused, not answered as made", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		me := filepath.Join(d.home, "memory", "me.md")
		writeFile(t, me, _meStarter+"- Likes oat\n")
		snap := d.ask(t, "oat or soy", editMe("Likes oat", "Likes soy"), editMe("Likes soy", "Likes oat"),
			editMe("Likes oat", "Likes soy"))
		got := d.results(t)
		equal(t, "the first", got[0], "Saved.")
		equal(t, "the reversal", got[1], "Saved.")
		equal(t, "the repeat", got[2], "Not made again: you already made this same change earlier in this turn. "+
			"Tell Sam how it stands now.")
		equal(t, "me.md", readFile(t, me), _meStarter+"- Likes oat\n")
		if len(snap.Cards) != 2 {
			t.Errorf("cards %+v, want two", snap.Cards)
		}
	})

	t.Run("cards.73 a skill saved again as it already is still answers Saved.", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := setSkillCall("status-update", _statusDesc, _statusText)
		snap := d.ask(t, "save it", c, c)
		if got := d.results(t); !slices.Equal(got, []string{"Saved.", "Saved."}) {
			t.Errorf("results %q", got)
		}
		if len(snap.Cards) != 1 {
			t.Errorf("cards %+v, want one", snap.Cards)
		}
	})

	t.Run("cards.67 a retried run is told the owner undid its change, and applies nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=5s")
		c := remember("me.md", "Likes oat milk")
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: c.name, Input: c.input}},
			fakeapi.Reply{Status: http.StatusInternalServerError})
		d.r.send(t, "m1", "note that")
		waiting := d.feed.until(t, "the card shows while the message waits", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Cards) == 1 && len(s.Messages) == 1 && s.Messages[0].Status == api.StatusPending
		})
		d.undone(t, waiting.Cards[0].ID)
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: c.name, Input: c.input}},
			fakeapi.Reply{Text: "Left it."})
		snap := d.feed.until(t, "the retry commits", committed(2))
		equal(t, "the retry was told", d.results(t)[0], "Sam undid this change. Don't make it again.")
		equal(t, "me.md", readFile(t, filepath.Join(d.home, "memory", "me.md")), _meStarter)
		if len(snap.Cards) != 1 || snap.Cards[0].Undo != api.UndoUndone {
			t.Errorf("cards %+v, want the one undone", snap.Cards)
		}
	})
}
