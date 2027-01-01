package e2e

import (
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

const (
	_followupHeld = `{"status":"pending_approval","action":"followup","visible_to_owner":true,"read":["slack"]}`

	_scheduleDescription = "Come back to something later on your own, e.g. check tomorrow morning " +
		"whether Ravi replied. At `at` you get a run with `prompt` as its instruction. Check <timers> " +
		"first so you don't set the same one twice. After you have read outside content in this run, " +
		"it shows the owner a card: the follow-up is set only if they " +
		"approve it, after your turn. They see the card, so don't describe it. Don't retry, and " +
		"don't say it is set."
	_scheduleSchema = `{"type":"object","properties":{"name":{"type":"string","description":` +
		`"short label, e.g. check-ravi-reply"},"at":{"type":"string","description":"when: owner's ` +
		`local time as YYYY-MM-DD HH:MM, or ISO with a zone"},"prompt":{"type":"string",` +
		`"description":"what to check and what to tell the owner, written so you understand it ` +
		`later without this chat"},"skills":{"description":"names from <skills> this run needs; ` +
		`their SKILL.md is put in its first message","type":"array","items":{"type":"string"}}},` +
		`"required":["name","at","prompt"],"$schema":"http://json-schema.org/draft-07/schema#"}`
	_listDescription = "List the owner's routines (change them with set_routine) and your follow-ups " +
		"that haven't run yet."
	_listSchema        = `{"type":"object","properties":{},"$schema":"http://json-schema.org/draft-07/schema#"}`
	_cancelDescription = "Cancel a follow-up you set, when it's no longer needed. To change or remove " +
		"a routine, use set_routine."
	_cancelSchema = `{"type":"object","properties":{"id":{"type":"string","description":"e.g. f3"}},` +
		`"required":["id"],"$schema":"http://json-schema.org/draft-07/schema#"}`
)

func cancelCall(id string) call {
	return call{"mcp__timers__cancel_followup", fmt.Sprintf(`{"id":%q}`, id)}
}

var _listCall = call{"mcp__timers__list_timers", `{}`}

func TestFollowups(t *testing.T) {
	t.Parallel()

	tools := func(t *testing.T) (*deck, api.Timer) {
		d := newDeck(t)
		morning := d.r.newRoutine(t, api.NewRoutine{
			Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: "Read #eng since the last brief."})
		return d, morning
	}

	t.Run("timers.13 schedule_followup and list_timers answer in their fixed words", func(t *testing.T) {
		t.Parallel()
		d, morning := tools(t)
		at, written, stamp := inDays(2)
		snap := d.ask(t, "check on Ravi", scheduleCall("check-ravi", written, "Did Ravi reply?"),
			_listCall, scheduleCall("later", "tomorrow morning", "x"),
			scheduleCall("early", "2020-01-01 09:00", "x"))
		f1 := followups(snap)[0]
		if f1.Name != "check-ravi" || f1.Prompt != "Did Ravi reply?" || f1.Next == nil || *f1.Next != at.UnixMilli() {
			t.Fatalf("follow-ups %+v, want check-ravi at %s", snap.Timers, at)
		}
		next := botTime(time.UnixMilli(*morning.Next))
		got := d.results(t)
		equal(t, "scheduled", got[0], fmt.Sprintf("set f%d for %s", f1.ID, stamp))
		equal(t, "listed", got[1], fmt.Sprintf(
			"- r%d (routine, weekdays 08:30) Morning brief, next %s: Read #eng since the last brief.\n"+
				"- f%d (follow-up) check-ravi, next %s: Did Ravi reply?", morning.ID, next, f1.ID, stamp))
		equal(t, "an unreadable time", got[2], `can't read "tomorrow morning": use YYYY-MM-DD HH:MM`)
		if !regexp.MustCompile(`^2020-01-01 09:00 has passed; it's \w{3}, \w{3} \d{1,2}, \d{4}, \d{2}:\d{2}` + regexp.QuoteMeta(zoneTail()) + `$`).
			MatchString(got[3]) {
			t.Errorf("a time that passed: %q", got[3])
		}
	})

	t.Run("timers.13 schedule_followup, list_timers and cancel_followup have their fixed names, descriptions and schemas, word for word", func(t *testing.T) {
		t.Parallel()
		d, _ := tools(t)
		d.ask(t, "hello")
		for name, want := range map[string][2]string{
			"mcp__timers__schedule_followup": {_scheduleDescription, _scheduleSchema},
			"mcp__timers__list_timers":       {_listDescription, _listSchema},
			"mcp__timers__cancel_followup":   {_cancelDescription, _cancelSchema},
		} {
			words, schema := toolDef(t, d.fake.Requests()[0], name)
			equal(t, name+" description", words, want[0])
			equal(t, name+" schema", schema, want[1])
		}
	})

	t.Run("timers.13 cancel_followup cancels, says so again, and knows no other id", func(t *testing.T) {
		t.Parallel()
		d, _ := tools(t)
		_, written, _ := inDays(2)
		f1 := followups(d.ask(t, "check on Ravi", scheduleCall("check-ravi", written, "Did Ravi reply?")))[0]
		snap := d.ask(t, "cancel it", cancelCall(fmt.Sprintf("f%d", f1.ID)), cancelCall(fmt.Sprintf("f%d", f1.ID)),
			cancelCall("f99"), cancelCall("later"))
		got := d.results(t)
		equal(t, "cancelled", got[0], fmt.Sprintf("cancelled f%d", f1.ID))
		equal(t, "again", got[1], fmt.Sprintf("f%d already ran or was cancelled", f1.ID))
		equal(t, "no such id", got[2], "no timer f99")
		equal(t, "not an id", got[3], "no timer later")
		if len(followups(snap)) != 0 {
			t.Errorf("follow-ups %+v, want none", followups(snap))
		}
	})

	t.Run("timers.66 a follow-up the bot cancels leaves a notice with its name; a call that cancels none leaves none", func(t *testing.T) {
		t.Parallel()
		d, morning := tools(t)
		_, written, _ := inDays(2)
		f1 := followups(d.ask(t, "check on Ravi", scheduleCall("check-ravi", written, "Did Ravi reply?")))[0]
		id := fmt.Sprintf("f%d", f1.ID)
		snap := d.ask(t, "cancel it", cancelCall(id), cancelCall(id), cancelCall("f99"),
			cancelCall(fmt.Sprintf("r%d", morning.ID)))
		if len(snap.Notices) != 1 || snap.Notices[0].Tool != "cancel_followup" || snap.Notices[0].File != "check-ravi" ||
			snap.Notices[0].After != "m2" {
			t.Errorf("notices %+v, want one for check-ravi after m2", snap.Notices)
		}
	})

	// held is a follow-up that came due while another timer run of its bot works.
	held := func(t *testing.T) (d *deck, id int64, release chan struct{}) {
		d = newDeck(t)
		release = (&shelf{t: t, home: d.home, fake: d.fake, r: d.r}).holdRun(t)
		id = addFollowup(t, d.home, d.r.bot, "check-priya", "Did Priya reply?", time.Now().Add(-time.Second))
		timerEventAt(t, d.home, id, 1, 16*time.Second)
		return d, id, release
	}
	// cancelled cancels the follow-up and wants it gone, with the notice and no error.
	cancelled := func(t *testing.T, d *deck, id int64) {
		t.Helper()
		f := fmt.Sprintf("f%d", id)
		snap := d.ask(t, "Priya replied, forget the reminder", cancelCall(f))
		equal(t, "cancelled", d.results(t)[0], "cancelled "+f)
		if len(snap.Notices) != 1 || snap.Notices[0].Tool != "cancel_followup" || snap.Notices[0].File != "check-priya" {
			t.Errorf("notices %+v, want one for check-priya", snap.Notices)
		}
		if len(followups(snap)) != 0 {
			t.Errorf("follow-ups %+v, want none", followups(snap))
		}
	}

	t.Run("timers.68 cancel_followup cancels a follow-up that waits behind another timer run, and it never posts", func(t *testing.T) {
		t.Parallel()
		d, id, release := held(t)
		cancelled(t, d, id)
		calls := len(d.fake.Requests())
		close(release)
		runsEnded(t, d.home, 3) // the holder, the chat run, and the run the dropped fire ends on
		if n := len(d.fake.Requests()); n != calls {
			t.Errorf("%d more model calls, want none: the follow-up doesn't run", n-calls)
		}
	})

	t.Run("timers.68 cancel_followup cancels a follow-up a server error put back to wait", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=1h")
		d.fake.Queue(fakeapi.Reply{Status: http.StatusInternalServerError})
		id := addFollowup(t, d.home, d.r.bot, "check-priya", "Did Priya reply?", time.Now().Add(-time.Second))
		runsEnded(t, d.home, 1)
		cancelled(t, d, id)
	})

	t.Run("timers.68 cancel_followup cancels a follow-up that runs, and it never posts", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		release := make(chan struct{})
		told := notify("toolu_told", "Priya replied.", "[]")
		d.fake.Queue(fakeapi.Reply{Tool: &told, Pause: release})
		d.fake.Queue(fakeapi.Reply{Match: "toolu_told", Text: "Done."})
		id := addFollowup(t, d.home, d.r.bot, "check-priya", "Did Priya reply?", time.Now().Add(-time.Second))
		answering(t, d.fake, 1)
		cancelled(t, d, id)
		url := fmt.Sprintf("%s/api/bots/%d/timers/%d", d.r.url, d.r.bot, id)
		if res := request(t, d.r.client, http.MethodDelete, url, ""); res.StatusCode != http.StatusConflict {
			t.Errorf("a second cancel = %d, want 409", res.StatusCode)
		}
		close(release)
		runsEnded(t, d.home, 2)
		if b := briefs(d.now(t)); len(b) != 0 {
			t.Errorf("briefs %+v, want none", b)
		}
	})

	t.Run("timers.69 a follow-up's own run isn't told of it and can't cancel it", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		use := func(toolID, tool, input string) {
			d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: toolID, Name: tool, Input: input}})
		}
		use("toolu_1", _listCall.name, _listCall.input)
		use("toolu_2", "mcp__timers__cancel_followup", `{"id":"f2"}`)
		told := notify("toolu_3", "Priya replied.", "[]")
		d.fake.Queue(fakeapi.Reply{Tool: &told})
		d.fake.Queue(fakeapi.Reply{Text: "Done."})
		id := addFollowup(t, d.home, d.r.bot, "check-priya", "Did Priya reply?", time.Now().Add(-time.Second))
		runsEnded(t, d.home, 1)
		got := d.results(t)
		equal(t, "listed", got[0], "no routines or follow-ups")
		equal(t, "cancel", got[1], fmt.Sprintf("f%d already ran or was cancelled", id))
		if first := strings.Join(userTexts(t, d.fake.Requests()[0]), "\n"); strings.Contains(first, "check-priya, due") {
			t.Errorf("the run's first message lists itself:\n%s", first)
		}
		if b := briefs(d.now(t)); len(b) != 1 || b[0].Text != "Priya replied." {
			t.Errorf("briefs %+v, want its own", b)
		}
	})

	t.Run("timers.69 a follow-up that is due and waits is in list_timers and <timers>, and in the stream with no next time", func(t *testing.T) {
		t.Parallel()
		d, id, release := held(t)
		snap := d.ask(t, "what's set?", _listCall)
		if got, want := d.results(t)[0], fmt.Sprintf("\n- f%d (follow-up) check-priya, due, waiting its turn: Did Priya reply?", id); !strings.HasSuffix(got, want) {
			t.Errorf("listed %q, want it to end %q", got, want)
		}
		want := fmt.Sprintf("Follow-ups you've set (cancel with cancel_followup):\n- f%d check-priya, due, waiting its turn\n</timers>", id)
		if got := userTexts(t, d.fake.Requests()[len(d.fake.Requests())-1]); !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
		if f := followups(snap); len(f) != 1 || f[0].ID != id || f[0].Next != nil {
			t.Errorf("follow-ups %+v, want check-priya with no next time", f)
		}
		d.fake.Queue(fakeapi.Reply{Text: "Nothing new."})
		close(release)
		runsEnded(t, d.home, 3) // the holder, the chat run and the follow-up's
	})

	t.Run("timers.18 cancel_followup on a routine is refused and points to set_routine", func(t *testing.T) {
		t.Parallel()
		d, morning := tools(t)
		snap := d.ask(t, "cancel the brief", cancelCall(fmt.Sprintf("r%d", morning.ID)))
		equal(t, "refusal", d.results(t)[0],
			fmt.Sprintf("r%d is a routine; change or remove it with set_routine", morning.ID))
		if len(snap.Timers) != 1 || snap.Timers[0].ID != morning.ID {
			t.Errorf("timers %+v, want the routine kept", snap.Timers)
		}
	})

	t.Run("timers.14 a follow-up fires once at its time, then is done", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, written, _ := inDays(1)
		snap := d.ask(t, "check on Ravi", scheduleCall("check-ravi", written, "Did Ravi reply?"))
		f := followups(snap)[0]
		told := notify("toolu_notify", "Ravi said yes.", "[]")
		d.fake.Queue(fakeapi.Reply{Tool: &told}, fakeapi.Reply{Text: "Done."})

		from := time.Now()
		slot := thisMinute().Add(-time.Minute)
		d.r.quit(t)
		setNext(t, d.home, f.ID, slot)
		d.r = start(t, d.home, d.fake)
		d.feed = d.r.watch(t)
		got := d.feed.until(t, "the brief shows", hasBriefs(1))
		runsEnded(t, d.home, 2)

		wantBrief(t, briefs(got)[0], from, "Ravi said yes.",
			api.Brief{Timer: f.ID, Kind: api.TimerFollowup, Name: "check-ravi", Lines: []string{}})
		want := `[Follow-up "check-ravi".` + " Sam" + _howToReach + "Did Ravi reply?"
		if prompt := said(d.fake.Prompts())[2]; prompt != want {
			t.Errorf("the run was asked %q, want %q", prompt, want)
		}
		if got := eventsOf(t, d.home, f.ID); !slices.Equal(got, []string{fmt.Sprintf("%d:%d", f.ID, slot.UnixMilli())}) {
			t.Errorf("timer events %v, want one", got)
		}
		if next := nextRun(t, d.home, f.ID); next != 0 || len(followups(got)) != 0 {
			t.Errorf("next_run_at %d, follow-ups %+v, want it done", next, followups(got))
		}
	})

	t.Run("timers.15 a retried run that sets the same follow-up finds the existing one", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=2s")
		_, written, stamp := inDays(2)
		_, later, _ := inDays(3)
		set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__timers__schedule_followup",
			Input: fmt.Sprintf(`{"name":"check-ravi","at":%q,"prompt":"Did Ravi reply?"}`, written)}
		again := set
		again.ID = "toolu_2"
		again.Input = fmt.Sprintf(`{"name":" check-ravi ","at":%q,"prompt":"Did Ravi reply, please?"}`, later)
		d.fake.Queue(fakeapi.Reply{Tool: &set}, fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Tool: &again}, fakeapi.Reply{Text: "Set."})
		d.r.send(t, "m1", "check on Ravi")
		snap := d.feed.until(t, "the retry commits", committed(2))

		got := followups(snap)
		at, _, _ := inDays(2)
		if len(got) != 1 || got[0].Name != "check-ravi" || got[0].Prompt != "Did Ravi reply?" || *got[0].Next != at.UnixMilli() {
			t.Fatalf("follow-ups %+v, want the first only", got)
		}
		equal(t, "the retry was told", d.results(t)[0], fmt.Sprintf("set f%d for %s", got[0].ID, stamp))
	})

	read := slackCall("read_channel", `{"channel_id":"eng"}`)

	t.Run("timers.16 after an outside read schedule_followup makes a card and schedules nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		at, written, _ := inDays(2)
		snap := d.ask(t, "read #eng, then check on Ravi", read,
			scheduleCall("check-ravi", written, "Did Ravi reply?"),
			scheduleCall("check-ravi", written, "Did Ravi reply?"),
			scheduleCall("late", "2020-01-01 09:00", "x"),
			scheduleCall(" check-ravi ", "2099-01-01 09:00", "Has Ravi replied yet?"))
		card := newest(t, snap)
		if len(snap.Cards) != 1 || card.Kind != api.CardFollowup || card.State != api.CardPending ||
			card.Text != "Did Ravi reply?" || !reflect.DeepEqual(card.Followup, &api.FollowupChange{
			Name: "check-ravi", At: at.UnixMilli(), Skills: []string{}}) {
			t.Errorf("cards %+v", snap.Cards)
		}
		got := d.results(t)
		equal(t, "the answer", got[1], _followupHeld)
		equal(t, "an equal one", got[2], "This follow-up is already waiting for Sam's answer.")
		if !regexp.MustCompile(`^2020-01-01 09:00 has passed; it's `).MatchString(got[3]) {
			t.Errorf("a time that passed: %q", got[3])
		}
		equal(t, "a reworded retry", got[4], "This follow-up is already waiting for Sam's answer.")
		if len(snap.Timers) != 0 {
			t.Errorf("timers %+v, want nothing set before the click", snap.Timers)
		}
	})

	t.Run("timers.16 Set writes the follow-up in the answer, once", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		at, written, stamp := inDays(2)
		card := newest(t, d.ask(t, "read #eng, then check on Ravi", read, scheduleCall("check-ravi", written, "Did Ravi reply?")))
		_, done := d.click(t, card.ID, `{"accept":true}`)
		if done.State != api.CardDone {
			t.Fatalf("click: %+v", done)
		}
		snap := d.feed.until(t, "the follow-up is listed", func(s api.Snapshot) bool { return len(followups(s)) == 1 })
		if f := followups(snap)[0]; f.Name != "check-ravi" || f.Prompt != "Did Ravi reply?" || *f.Next != at.UnixMilli() {
			t.Errorf("follow-ups %+v", followups(snap))
		}
		if _, again := d.click(t, card.ID, `{"accept":true}`); again.State != api.CardDone ||
			len(followups(d.feed.until(t, "the chat", first))) != 1 {
			t.Errorf("a second click: %+v", again)
		}
		d.ask(t, "what's set?", _listCall)
		d.heard(t, "what's set?", `[Update: Sam set your follow-up "check-ravi"]`)
		if got := d.results(t)[0]; !regexp.MustCompile(`^- f\d+ \(follow-up\) check-ravi, next ` + regexp.QuoteMeta(stamp) + `: Did Ravi reply\?$`).
			MatchString(got) {
			t.Errorf("listed %q", got)
		}
	})

	t.Run("timers.16 a discarded follow-up is never scheduled, and a later run's one of the same name gets a card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.ask(t, "read #eng", read)
		_, written3, _ := inDays(3)
		_, written4, _ := inDays(4)
		snap := d.ask(t, "and Priya", scheduleCall("check-priya", written3, "Did Priya reply?"))
		c := newest(t, snap)
		if _, got := d.click(t, c.ID, `{"accept":false}`); got.State != api.CardDiscarded {
			t.Fatalf("discard: %+v", got)
		}
		snap = d.ask(t, "Priya again", scheduleCall("check-priya", written4, "Did Priya reply yet?"))
		d.heard(t, "Priya again", `[Update: Sam discarded your follow-up "check-priya"]`)
		equal(t, "in a later run", d.results(t)[0], _followupHeld)
		if again := newest(t, snap); again.ID == c.ID || again.State != api.CardPending ||
			again.Text != "Did Priya reply yet?" || len(followups(snap)) != 0 || len(snap.Cards) != 2 {
			t.Errorf("follow-ups %+v, cards %+v, want none set and a new pending card", followups(snap), snap.Cards)
		}
	})

	t.Run("timers.56 a follow-up card clicked after its time fails and stores no follow-up", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, written, _ := inDays(2)
		card := newest(t, d.ask(t, "read #eng, then check on Ravi", read, scheduleCall("check-ravi", written, "Did Ravi reply?")))
		past := time.Now().Add(-time.Minute).UnixMilli()
		if _, err := openDB(t, d.home).Exec("UPDATE cards SET input = json_set(input, '$.at', ?) WHERE id = ?", past, card.ID); err != nil {
			t.Fatal(err)
		}
		_, done := d.click(t, card.ID, `{"accept":true}`)
		if done.State != api.CardFailed || done.Result != "its time has passed" {
			t.Errorf("the click ended %+v, want failed with \"its time has passed\"", done)
		}
		var timers int
		if err := openDB(t, d.home).QueryRow("SELECT count(*) FROM timers WHERE kind = 'followup'").Scan(&timers); err != nil || timers != 0 {
			t.Errorf("follow-ups stored: %d (%v), want none", timers, err)
		}
	})

	t.Run("timers.17 a new session's first message lists the routines and follow-ups in <timers>, after <cards>", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		morning := d.r.newRoutine(t, api.NewRoutine{
			Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: "Read #eng since the last brief."})
		paused := d.r.newRoutine(t, api.NewRoutine{
			Name: "Weekly", Schedule: "daily 17:00", Prompt: "Summarise the week.", Paused: true})
		_, written, stamp := inDays(2)
		snap := d.ask(t, "check on Ravi", scheduleCall("check-ravi", written, "Did Ravi reply?"),
			slackCall("read_channel", `{"channel_id":"eng"}`),
			call{"mcp__routines__set_routine",
				`{"name":"Evening brief","schedule":"daily 18:00","prompt":"Say goodnight."}`})
		f := followups(snap)[0]

		ageLastRun(t, d.home, 2*time.Hour)
		d.ask(t, "what's open?")
		day := time.Now().UTC().Format(time.DateOnly)
		want := "\n<cards>\nWaiting for an answer: don't propose these again.\n" +
			"- card waiting for Sam's answer since " + day + `: add the routine "Evening brief", daily 18:00: "Say goodnight."` +
			"\n</cards>\n<timers>\nRoutines (change with set_routine):\n" +
			fmt.Sprintf("- r%d Morning brief, weekdays 08:30\n- r%d Weekly, daily 17:00, paused\n", morning.ID, paused.ID) +
			"Follow-ups you've set (cancel with cancel_followup):\n" +
			fmt.Sprintf("- f%d check-ravi, %s\n", f.ID, stamp) + "</timers>\n</known>"
		if got := lastPrompt(t, d.fake); !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
	})

	t.Run("panel.5 the stream lists each active follow-up with when it fires, and cancelling one makes no card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		routine := d.r.newRoutine(t, api.NewRoutine{
			Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: "Read #eng since the last brief."})
		later, _, _ := inDays(3)
		sooner, _, _ := inDays(1)
		priya := addFollowup(t, d.home, d.r.bot, "check-priya", "Did Priya reply?", later)
		ravi := addFollowup(t, d.home, d.r.bot, "check-ravi", "Did Ravi reply?", sooner)

		now := func() api.Snapshot { return d.r.watch(t).until(t, "the chat", first) }
		snap := now()
		var got []string
		for _, tm := range snap.Timers {
			got = append(got, fmt.Sprintf("%d %s %s %t %v", tm.ID, tm.Kind, tm.Name, tm.Paused, *tm.Next))
		}
		want := []string{
			fmt.Sprintf("%d routine Morning brief false %d", routine.ID, *routine.Next),
			fmt.Sprintf("%d followup check-ravi false %d", ravi, sooner.UnixMilli()),
			fmt.Sprintf("%d followup check-priya false %d", priya, later.UnixMilli()),
		}
		if !slices.Equal(got, want) {
			t.Errorf("timers %v, want %v", got, want)
		}

		res := d.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", ravi), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("cancel: %d", res.StatusCode)
		}
		snap = now()
		if ids := timerIDs(snap.Timers); !slices.Equal(ids, []int64{routine.ID, priya}) {
			t.Errorf("timers %v, want the routine and the other follow-up", ids)
		}
		if len(snap.Cards) != 0 || nextRun(t, d.home, ravi) != 0 || len(eventsOf(t, d.home, ravi)) != 0 {
			t.Errorf("cards %+v, next %d, events %v: a cancel makes no card and never fires",
				snap.Cards, nextRun(t, d.home, ravi), eventsOf(t, d.home, ravi))
		}
	})
}
