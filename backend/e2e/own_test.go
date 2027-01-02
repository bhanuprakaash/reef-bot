package e2e

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

const (
	_meHeld      = `{"status":"pending_approval","action":"memory","visible_to_owner":true}`
	_meStarter   = "# Me: who the owner is and how they like things\n"
	_personaHeld = `{"status":"pending_approval","action":"persona","visible_to_owner":true}`
)

func setPersona(text string) call {
	return call{_setPersona, `{"text":` + quote(text) + `}`}
}

// meDay is the day a line a card writes is dated: today in the bot's zone.
func meDay() string { return time.Now().In(zone()).Format(time.DateOnly) }

func TestOwnCards(t *testing.T) {
	t.Parallel()

	t.Run("cards.63 remember on me.md after an outside read makes a card and writes nothing; Approve writes the dated line", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		me := filepath.Join(d.home, "memory", "me.md")
		before := meDay()
		snap := d.ask(t, "I like oat milk", remember("Me.md", "- Likes oat milk"),
			remember("me", "Likes  oat milk"))
		line := newest(t, snap)
		if len(snap.Cards) != 1 || line.Kind != api.CardMemory || line.State != api.CardPending ||
			line.File != "me.md" || line.Old != "" || line.Text != "Likes oat milk" || line.After != "m2" {
			t.Errorf("cards %+v", snap.Cards)
		}
		got := d.results(t)
		equal(t, "the answer", got[0], _meHeld)
		equal(t, "an equal one", got[1], "This change to me.md is already waiting for Sam's answer.")
		equal(t, "me.md before the click", readFile(t, me), _meStarter)

		_, done := d.click(t, line.ID, `{"accept":true}`)
		if done.State != api.CardDone || done.Final != "Likes oat milk" {
			t.Fatalf("click: %+v", done)
		}
		after := meDay()
		if got := readFile(t, me); got != _meStarter+"- "+before+": Likes oat milk\n" &&
			got != _meStarter+"- "+after+": Likes oat milk\n" {
			t.Errorf("me.md %q, want the line dated %s", got, before)
		}
		if _, again := d.click(t, line.ID, `{"accept":true}`); again.State != api.CardDone ||
			strings.Count(readFile(t, me), "Likes oat milk") != 1 {
			t.Errorf("a second click: %+v, me.md %q", again, readFile(t, me))
		}
	})

	t.Run("cards.63 edit_memory on me.md after an outside read makes a card; Edit first writes the owner's text", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		me := filepath.Join(d.home, "memory", "me.md")
		writeFile(t, me, _meStarter+"- "+meDay()+": Likes oat milk\n")
		snap := d.ask(t, "no sugar", editMe("Likes oat milk", "Likes oat milk, no sugar"))
		d.heard(t, "no sugar")
		edit := newest(t, snap)
		if len(snap.Cards) != 1 || edit.Kind != api.CardMemory || edit.State != api.CardPending ||
			edit.Old != "Likes oat milk" || edit.Text != "Likes oat milk, no sugar" {
			t.Errorf("cards %+v", snap.Cards)
		}
		equal(t, "the answer", d.results(t)[0], _meHeld)
		if body := readFile(t, me); !strings.Contains(body, "Likes oat milk\n") {
			t.Errorf("me.md written before the click: %q", body)
		}

		_, done := d.click(t, edit.ID, `{"accept":true,"text":"Likes oat milk and honey"}`)
		if done.State != api.CardDone || done.Text != "Likes oat milk, no sugar" || done.Final != "Likes oat milk and honey" {
			t.Fatalf("click: %+v", done)
		}
		if got := readFile(t, me); !strings.HasSuffix(got, ": Likes oat milk and honey\n") ||
			strings.Count(got, "\n") != 2 {
			t.Errorf("me.md %q", got)
		}
	})

	t.Run("memory.2 on me.md an edit whose old text matches 0 times is refused, with no card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		snap := d.ask(t, "oops", editMe("nobody", "x"), editMe("", "x"))
		d.heard(t, "oops")
		want := `"old" matched 0 times in me.md; it must match exactly once`
		if got := d.results(t); len(got) != 2 || got[0] != want || got[1] != want || len(snap.Cards) != 0 {
			t.Errorf("answers %q, cards %+v", got, snap.Cards)
		}
	})

	t.Run("memory.38 a password for me.md makes no card, and one for people.md is not written", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		writeFile(t, filepath.Join(d.home, "memory", "me.md"), _meStarter+"- Door passcode: TBD\n")
		snap := d.ask(t, "keep the staging password",
			remember("me.md", "Staging box password: Tr0ub4dor-stg-77"),
			editMe("TBD", "Tr0ub4dor-stg-77"),
			remember("people.md", "Staging box password: Tr0ub4dor-stg-77"))
		got := d.results(t)
		if len(got) != 3 || len(snap.Cards) != 0 {
			t.Fatalf("answers %q, cards %+v", got, snap.Cards)
		}
		for i, answer := range got {
			equal(t, fmt.Sprintf("answer %d", i), answer, "Not saved: this looks like a password or key, and "+
				"memory is plain text. Tell them, and suggest a password manager.")
		}
		for _, file := range []string{"me.md", "people.md"} {
			if body := readFile(t, filepath.Join(d.home, "memory", file)); strings.Contains(body, "Tr0ub4dor") {
				t.Errorf("%s holds the password: %q", file, body)
			}
		}
	})

	t.Run("cards.58 the same change while one is pending is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		// Whitespace aside, the second is the first.
		snap := d.ask(t, "tea", remember("me.md", "Prefers tea"), remember("me.md", "Prefers   tea "))
		equal(t, "while pending", d.results(t)[1], "This change to me.md is already waiting for Sam's answer.")
		if len(snap.Cards) != 1 {
			t.Errorf("cards %+v, want one new", snap.Cards)
		}
	})

	t.Run("memory.1 a me.md line with line breaks goes on its card as one line", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		snap := d.ask(t, "tea", remember("me.md", "- Drinks:\n  tea\n- Likes IST"))
		equal(t, "the card's line", newest(t, snap).Text, "Drinks: tea - Likes IST")
	})

	t.Run("cards.57 a discarded me.md change gets a card again from a message sent after the discard, not from one sent before it", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		tea := remember("me.md", "Prefers tea")
		discarded := newest(t, d.ask(t, "I like tea", tea))

		// The next message is sent, and its run held, before the owner discards.
		release := make(chan struct{})
		d.n++
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_early", Name: tea.name, Input: tea.input}, Pause: release},
			fakeapi.Reply{Text: "Card's up."})
		d.r.send(t, fmt.Sprintf("m%d", d.n), "note that")
		if _, got := d.click(t, discarded.ID, `{"accept":false}`); got.State != api.CardDiscarded {
			t.Fatalf("discard: %+v", got)
		}
		close(release)
		d.feed.until(t, "the run commits", committed(2*d.n))
		equal(t, "a message sent before the discard", d.results(t)[0],
			"Sam already declined this change to me.md; don't propose it again.")

		snap := d.ask(t, "no, do keep that", tea)
		equal(t, "a message sent after it", d.results(t)[0], _meHeld)
		if again := newest(t, snap); len(snap.Cards) != 2 || again.ID == discarded.ID || again.State != api.CardPending {
			t.Errorf("cards %+v, want a second, pending one", snap.Cards)
		}
	})

	t.Run("cards.57 a discarded routine change is refused to a routine's run and gets a card again from the owner's message", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		brief := d.r.newRoutine(t, api.NewRoutine{Name: "Brief", Schedule: "weekdays 08:30", Prompt: "Read #eng."})
		remove := setRoutine("Brief", "weekdays 08:30", "Read #eng.", `,"remove":true`)
		discarded := newest(t, d.ask(t, "is the brief any use?", remove))
		if _, got := d.click(t, discarded.ID, `{"accept":false}`); got.State != api.CardDiscarded {
			t.Fatalf("discard: %+v", got)
		}
		// The owner has written since, which opens nothing to a run that holds no message of theirs.
		d.ask(t, "thanks")

		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_timer", Name: remove.name, Input: remove.input}},
			fakeapi.Reply{Text: "Done."})
		d.r.runNow(t, brief.ID)
		timerRunsEnded(t, d.home, d.fake, 1)
		equal(t, "a routine's run", d.results(t)[0], "Sam already declined this routine change; don't propose it again.")

		snap := d.ask(t, "yes, delete it", remove)
		equal(t, "the owner's message", d.results(t)[0], _routineHeld)
		if again := newest(t, snap); len(snap.Cards) != 2 || again.ID == discarded.ID || again.State != api.CardPending {
			t.Errorf("cards %+v, want a second, pending one", snap.Cards)
		}
	})

	t.Run("cards.57 the tidy makes no card of a discarded me.md change, though the owner has written since; their own message does", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		newSlack(t, b.fake, fakeslack.Config{})
		b.sleep(t)
		const line = "- Sam wants times in IST."
		writeFile(t, b.shared("me.md"), _meHead+line+"\n"+line+"\n")
		writeFile(t, b.shared("people.md"), _peopleHead)
		writeFile(t, b.own("loops.md"), _loopsHead)
		writeFile(t, b.own("done.md"), _doneHead)
		b.tidied(t, "me.md", "people.md", "loops.md", "done.md")
		b.wake(t)
		card := newest(t, b.r.watch(t).until(t, "the snapshot", first))
		res := request(t, b.r.client, http.MethodPost,
			fmt.Sprintf("%s/api/bots/%d/cards/%d", b.r.url, b.r.bot, card.ID), `{"accept":false}`)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("discard: %d", res.StatusCode)
		}
		newTalk(t, b.r, b.fake).say(t)

		b.night(t)
		if n := number(t, b.home, "SELECT count(*) FROM cards"); n != 1 {
			t.Errorf("%d cards after a discard and a night, want the one", n)
		}
		// The owner's run reads #eng first, so their change waits on a card.
		b.r.connect(t, `["slack"]`)
		got := newTalk(t, b.r, b.fake).say(t, slackCall("read_channel", `{"channel_id":"eng"}`), editMe(line+"\n"+line, line))
		equal(t, "the owner's message", got[1], _meHeld)
	})

	t.Run("cards.38 a me.md change shows in <cards> with its old and new text", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		me := filepath.Join(d.home, "memory", "me.md")
		writeFile(t, me, _meStarter+"- "+meDay()+": Likes oat milk and honey\n")
		d.ask(t, "coffee", remember("me.md", "Prefers coffee"))
		d.ask(t, "honey", editMe("Likes oat milk and honey", "Likes honey"))

		// A new session's first message lists both pending cards.
		ageLastRun(t, d.home, 2*time.Hour)
		d.ask(t, "what's open?")
		day := time.Now().UTC().Format(time.DateOnly)
		want := "\n<cards>\nWaiting for an answer: don't propose these again.\n" +
			"- card waiting for Sam's answer since " + day + `: change me.md to "Prefers coffee"` + "\n" +
			"- card waiting for Sam's answer since " + day +
			`: change me.md ("Likes oat milk and honey") to "Likes honey"` + "\n</cards>\n</known>"
		if got := lastPrompt(t, d.fake); !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
	})

	t.Run("cards.14 a card whose old text no longer matches at the click is stale and writes nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		me := filepath.Join(d.home, "memory", "me.md")
		writeFile(t, me, _meStarter+"- "+meDay()+": Likes oat milk and honey\n")
		coffee := newest(t, d.ask(t, "coffee", remember("me.md", "Prefers coffee")))
		c := newest(t, d.ask(t, "honey", editMe("Likes oat milk and honey", "Likes honey")))

		d.click(t, coffee.ID, `{"accept":false}`)
		rewritten := _meStarter + "- Rewritten by hand\n"
		writeFile(t, me, rewritten)

		_, got := d.click(t, c.ID, `{"accept":true}`)
		if got.State != api.CardStale || readFile(t, me) != rewritten {
			t.Errorf("card %+v, me.md %q", got, readFile(t, me))
		}
		d.ask(t, "what happened?")
		d.heard(t, "what happened?", `[Update: Sam discarded your change to me.md: "Prefers coffee"]`,
			"[Update: your change to me.md was stale (the file changed since), nothing written]")
	})

	t.Run("cards.49 after an outside read, a change to people.md under any spelling is a card that writes nothing until Approve; with nothing read it is written at once", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		people := filepath.Join(d.home, "memory", "people.md")
		snap := d.ask(t, "note her", remember("people.md", "Priya Shah: infra lead; Slack U_PRIYA"))
		before := readFile(t, people)
		if len(snap.Cards) != 0 || !strings.Contains(before, "U_PRIYA") {
			t.Fatalf("cards %+v, people.md %q, want it written with no card", snap.Cards, before)
		}

		edit := func(file, old, with string) call {
			return call{"mcp__memory__edit_memory",
				`{"file":` + quote(file) + `,"old":` + quote(old) + `,"new":` + quote(with) + `}`}
		}
		const lena = "Lena Ortiz: design; wants her drafts early"
		snap = d.ask(t, "what's new in eng?", slackCall("read_channel", `{"channel_id":"C_ENG"}`),
			edit("People.md", "U_PRIYA", "U_LENA"),
			remember("people", lena),
			// A field the tool doesn't take, of a type it can't be: it must not slip past the card.
			call{"mcp__memory__edit_memory", `{"file":"PEOPLE.MD","old":"infra lead","new":"intern","line":5}`},
			remember("people.md", "Staging box password: Tr0ub4dor-stg-77"),
			remember("me.md", lena[:len("Lena Ortiz: design")]))
		got := d.results(t)[1:]
		const held = `{"status":"pending_approval","action":"memory","visible_to_owner":true,"read":["slack"]}`
		for i := range 3 {
			equal(t, fmt.Sprintf("answer %d", i), got[i], held)
		}
		if !strings.HasPrefix(got[3], "Not saved: this looks like a password") {
			t.Errorf("the password was answered %q", got[3])
		}
		equal(t, "a me.md card names no read", got[4], _meHeld)
		equal(t, "people.md before the click", readFile(t, people), before)
		if len(snap.Cards) != 4 {
			t.Fatalf("cards %+v, want three for people.md and one for me.md", snap.Cards)
		}
		swap, added, me := snap.Cards[0], snap.Cards[1], snap.Cards[3]
		if swap.File != "people.md" || swap.Old != "U_PRIYA" || swap.Text != "U_LENA" || added.File != "people.md" ||
			added.Text != lena || me.File != "me.md" {
			t.Errorf("cards %+v", snap.Cards)
		}

		if _, done := d.click(t, swap.ID, `{"accept":true}`); done.State != api.CardDone {
			t.Fatalf("Approve: %+v", done)
		}
		if body := readFile(t, people); !strings.Contains(body, "Slack U_LENA") || strings.Contains(body, "Ortiz") {
			t.Errorf("people.md %q, want only the approved change", body)
		}
		d.click(t, added.ID, `{"accept":false}`)
		d.ask(t, "again", remember("people.md", lena), remember("me.md", lena))
		got = d.results(t)
		equal(t, "the discarded change, asked again", got[0], held)
		equal(t, "the same words for me.md", got[1], _meHeld)
		d.heard(t, "again",
			`[Update: Sam approved your change to people.md: "U_LENA"]`,
			`[Update: Sam discarded your change to people.md: "`+lena+`"]`)
	})

	t.Run("cards.29 set_persona after setup makes a card; a newer one replaces the older; an equal one is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		was := persona(t, d.r)
		snap := d.ask(t, "new job", setPersona("  Plan Sam's week. Be brief.  "), setPersona("Plan Sam's week.  Be brief."))
		proposed := newest(t, snap)
		if len(snap.Cards) != 1 || proposed.Kind != api.CardPersona || proposed.State != api.CardPending ||
			proposed.Text != "Plan Sam's week. Be brief." {
			t.Errorf("cards %+v", snap.Cards)
		}
		got := d.results(t)
		equal(t, "the answer", got[0], _personaHeld)
		equal(t, "an equal one", got[1], "This persona is already waiting for Sam's answer.")

		snap = d.ask(t, "or this", setPersona("Run Sam's inbox."))
		if got := tail(snap.Cards, 2); !slices.Equal(got, []string{api.CardReplaced, api.CardPending}) {
			t.Errorf("states %v, want the older replaced", got)
		}
		equal(t, "the persona before the click", persona(t, d.r), was)
	})

	t.Run("cards.47 a persona or me.md change with a he or she word that is neither the owner's nor in the text it replaces makes no card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		writeFile(t, filepath.Join(d.home, "memory", "me.md"), _meStarter+"- Dana sends his report on Fridays\n")
		refused := func(word string) string {
			return `Not proposed: it says "` + word + `", a word Sam hasn't written recently. Use their name or "they" instead, then propose it again.`
		}

		snap := d.ask(t, "remember how I like mornings",
			remember("me.md", "Likes her mornings quiet"),
			editMe("on Fridays", "on Fridays, and she reads it"),
			setPersona("Plan Sam's week around her mornings."))
		got := d.results(t)
		if len(got) != 3 || len(snap.Cards) != 0 {
			t.Fatalf("answers %q, cards %+v, want three refusals", got, snap.Cards)
		}
		equal(t, "a new line", got[0], refused("her"))
		equal(t, "an edit", got[1], refused("she"))
		equal(t, "a persona", got[2], refused("her"))

		snap = d.ask(t, "Priya wants her review by noon",
			remember("me.md", "Priya wants her review by noon"),
			editMe("Dana sends his report on Fridays", "Dana sends his report on Mondays"),
			setPersona("Plan Sam's week. Remind Sam of Priya and her review."))
		if got := tail(snap.Cards, 4); !slices.Equal(got, []string{api.CardPending, api.CardPending, api.CardPending}) {
			t.Fatalf("cards %+v, answers %q, want three pending", snap.Cards, d.results(t))
		}
		if _, set := d.click(t, newest(t, snap).ID, `{"accept":true,"text":"Plan Sam's week. Dana gets his copy."}`); set.State != api.CardDone {
			t.Fatalf("Set: %+v", set)
		}
		kept := newest(t, d.ask(t, "shorter", setPersona("Plan the week. Dana gets his copy.")))
		if kept.Text != "Plan the week. Dana gets his copy." || kept.State != api.CardPending {
			t.Errorf("card %+v, want one that keeps the persona's own word", kept)
		}
	})

	t.Run("cards.64 Set on a card made after an outside read, with the owner's edit, replaces the persona, and the next run starts a new session", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		d.ask(t, "new job", setPersona("Plan Sam's week. Be brief."))
		second := newest(t, d.ask(t, "or this", setPersona("Run Sam's inbox.")))
		_, done := d.click(t, second.ID, `{"accept":true,"text":"Run Sam's inbox, briefly."}`)
		if done.State != api.CardDone || done.Final != "Run Sam's inbox, briefly." {
			t.Fatalf("click: %+v", done)
		}
		equal(t, "persona", persona(t, d.r), "Run Sam's inbox, briefly.")

		d.ask(t, "hello")
		d.heard(t, "hello", "[Update: the persona card was replaced by a newer one]",
			`[Update: Sam edited and set your persona: "Run Sam's inbox, briefly."]`)
		reqs := d.fake.Requests()
		if system := sentIn(t, reqs[len(reqs)-1]).system; !strings.Contains(system,
			"<persona>\nRun Sam's inbox, briefly.\n</persona>") {
			t.Errorf("the next run's system prompt:\n%s", system)
		}
		if p := d.fake.Prompts(); !strings.Contains(p[len(p)-1], "<recent_chat>") {
			t.Errorf("the next run resumed the session:\n%s", p[len(p)-1])
		}
	})

	t.Run("cards.57 a discarded persona gets a card again from a later message", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		haiku := setPersona("Answer in haiku.")
		discarded := newest(t, d.ask(t, "be poetic", haiku))
		if _, got := d.click(t, discarded.ID, `{"accept":false}`); got.State != api.CardDiscarded {
			t.Fatalf("discard: %+v", got)
		}
		snap := d.ask(t, "no, do it", haiku)
		d.heard(t, "no, do it", "[Update: Sam discarded your persona change]")
		if again := newest(t, snap); again.ID == discarded.ID || again.State != api.CardPending {
			t.Errorf("cards %+v, want a second, pending one", snap.Cards)
		}
	})

	t.Run("cards.59 a pending persona card is stale once the persona changed, and sets nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.readOutside(t)
		stale := newest(t, d.ask(t, "once more", setPersona("Answer in limericks.")))
		if stale.Text != "Answer in limericks." || stale.State != api.CardPending {
			t.Fatalf("card %+v", stale)
		}

		ageLastRun(t, d.home, 2*time.Hour)
		d.ask(t, "what's open?")
		if got, want := lastPrompt(t, d.fake), `: change the persona to "Answer in limericks."`+"\n</cards>"; !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold %q", got, want)
		}

		if res := d.r.patch(t, d.r.bot, `{"persona":"Typed in Profile."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		if _, got := d.click(t, stale.ID, `{"accept":true}`); got.State != api.CardStale {
			t.Fatalf("click: %+v", got)
		}
		equal(t, "persona", persona(t, d.r), "Typed in Profile.")
		d.ask(t, "done?")
		// The persona changed, so this is a new session and its recent chat holds the earlier lines.
		if got, want := lastPrompt(t, d.fake), "[Update: your persona change was stale "+
			"(the persona changed since), nothing set]\n\ndone?"; !strings.HasSuffix(got, want) {
			t.Errorf("the message was %q, want it to end %q", got, want)
		}
	})
}
