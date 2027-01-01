package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// queueLine is the line of a routine that was due at due and whose run started late, in the bot's zone.
func queueLine(started, due time.Time) string {
	started, due = started.In(zone()), due.In(zone())
	return fmt.Sprintf("Late: ran at %d:%02d, due at %d:%02d, behind other runs, a Claude limit or outage, no internet or a sleeping Mac",
		started.Hour(), started.Minute(), due.Hour(), due.Minute())
}

// holdRun starts a run of a new routine that stays in its first model call until release is closed,
// so a fire made meanwhile waits unclaimed behind it.
func (s *shelf) holdRun(t *testing.T) (release chan struct{}) {
	t.Helper()
	release = make(chan struct{})
	holder := s.r.newRoutine(t, api.NewRoutine{
		Name: "Holder", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Hold."})
	s.fake.Queue(fakeapi.Reply{Text: "Nothing new.", Pause: release})
	call := len(s.fake.Requests()) + 1
	s.r.runNow(t, holder.ID)
	answering(t, s.fake, call)
	return release
}

// backdate moves the timer's waiting fire to fired, due lead before it, as if it had waited since.
func backdate(t *testing.T, home string, timer int64, fired time.Time, lead time.Duration) {
	t.Helper()
	db := openDB(t, home)
	var id int64
	var payload string
	err := db.QueryRow(`SELECT id, payload FROM events
		WHERE source = 'timer' AND run_id IS NULL AND payload->>'timer' = ?`, timer).Scan(&id, &payload)
	if err != nil {
		t.Fatal(err)
	}
	var fire map[string]any
	if err := json.Unmarshal([]byte(payload), &fire); err != nil {
		t.Fatal(err)
	}
	fire["fired"], fire["due"] = fired, fired.Add(-lead)
	moved, _ := json.Marshal(fire)
	if _, err := db.Exec("UPDATE events SET payload = ?, created_at = ?, not_before = NULL WHERE id = ?",
		string(moved), fired.UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
}

// startedAt is when the latest timer run started, from its row.
func startedAt(t *testing.T, home string) time.Time {
	t.Helper()
	return time.UnixMilli(number(t, home, "SELECT started_at FROM runs WHERE kind = 'timer' ORDER BY id DESC LIMIT 1"))
}

func TestLateStart(t *testing.T) {
	t.Parallel()
	// queued is a shelf whose Queued routine fired, then waited 10 minutes behind another run, its
	// slot lead before the fire, and told "Two PRs wait." when it ran.
	queued := func(t *testing.T, lead time.Duration) (*shelf, api.Timer, time.Time, api.Message) {
		s := newShelf(t, fakeslack.Config{})
		release := s.holdRun(t)
		r := s.r.newRoutine(t, api.NewRoutine{
			Name: "Queued", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Read Slack."})
		s.tell(nil, "Two PRs wait.")
		s.r.runNow(t, r.ID)
		fired := time.Now().Add(-10 * time.Minute)
		backdate(t, s.home, r.ID, fired, lead)
		close(release)
		got := s.r.watch(t).until(t, "the brief shows", hasBriefs(1))
		return s, r, fired, briefs(got)[0]
	}

	t.Run("briefs.28 a routine whose fire waited over 5 minutes behind another run says so, not that the Mac slept", func(t *testing.T) {
		t.Parallel()
		s, r, fired, m := queued(t, time.Minute)
		wantBrief(t, m, fired.Add(-time.Minute), "Two PRs wait.", api.Brief{Timer: r.ID, Kind: api.TimerRoutine,
			Name: "Queued", Lines: []string{queueLine(startedAt(t, s.home), fired.Add(-time.Minute))}})
	})

	t.Run("briefs.28 a routine fired over 5 minutes after its slot whose run then waited over 5 minutes says both", func(t *testing.T) {
		t.Parallel()
		s, r, fired, m := queued(t, 10*time.Minute)
		line := lateLine(fired.Add(-10*time.Minute), startedAt(t, s.home)) +
			", then waited behind other runs, a Claude limit or outage, no internet or a sleeping Mac"
		wantBrief(t, m, fired.Add(-time.Minute), "Two PRs wait.", api.Brief{Timer: r.ID, Kind: api.TimerRoutine,
			Name: "Queued", Lines: []string{line}})
	})
}

func TestRestartedRoutine(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	r := s.r.newRoutine(t, api.NewRoutine{
		Name: "Cut off", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Read Slack."})
	s.fake.Queue(fakeapi.Reply{Text: "Reading Slack.", Pause: make(chan struct{})})
	s.r.runNow(t, r.ID)
	answering(t, s.fake, 1)
	s.r.quit(t)
	// As if Reef had then stayed quit for two days.
	fired := time.Now().Add(-48 * time.Hour)
	if _, err := openDB(t, s.home).Exec(`UPDATE events SET payload = json_set(payload, '$.due', ?, '$.fired', ?)
		WHERE source = 'timer'`, fired.Format(time.RFC3339Nano), fired.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	s.tell(nil, "Two PRs wait.")
	s.r = start(t, s.home, s.fake)

	t.Run("briefs.28 a routine whose run a restart cut off says Reef was closed for part of the wait, and names the day", func(t *testing.T) {
		got := s.r.watch(t).until(t, "the brief shows", hasBriefs(1))
		started, due := startedAt(t, s.home).In(zone()), fired.In(zone())
		line := fmt.Sprintf("Late: ran at %d:%02d, due on %s at %d:%02d; Reef was closed for part of that time",
			started.Hour(), started.Minute(), due.Format("Jan 2"), due.Hour(), due.Minute())
		wantBrief(t, briefs(got)[0], fired.Add(-time.Minute), "Two PRs wait.", api.Brief{Timer: r.ID,
			Kind: api.TimerRoutine, Name: "Cut off", Lines: []string{line}})
	})
}

func TestRateLimitedRoutine(t *testing.T) {
	t.Parallel()
	// A 429 with no reset time makes the fire wait 60 s.
	s := newShelf(t, fakeslack.Config{}, append(_retryEnv,
		"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
	r := s.r.newRoutine(t, api.NewRoutine{
		Name: "Limited", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Read Slack."})
	s.fake.Queue(fakeapi.Reply{Status: http.StatusTooManyRequests})
	s.tell(nil, "Two PRs wait.")
	before := time.Now()
	s.r.runNow(t, r.ID)
	runsEnded(t, s.home, 1)

	t.Run("timers.54 a routine a rate limit put back to wait is waiting, from when it was put back", func(t *testing.T) {
		got := routine(s.r.watch(t).until(t, "the list", first), "Limited")
		if got == nil || got.LastOutcome != "waiting" || got.LastOutcomeAt == nil ||
			*got.LastOutcomeAt < before.UnixMilli() || *got.LastOutcomeAt > time.Now().UnixMilli() {
			t.Errorf("routine %+v, want last outcome waiting, put back between %d and now", got, before.UnixMilli())
		}
	})

	// The wait would outlast the test. A restart ends reefd's own hold on every timer run, then the
	// fire's ends too, 10 minutes old, and a new routine has the bot look at it.
	s.r.quit(t)
	s.r = start(t, s.home, s.fake, append(_retryEnv,
		"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
	fired := time.Now().Add(-10 * time.Minute)
	backdate(t, s.home, r.ID, fired, time.Minute)
	s.r.newRoutine(t, api.NewRoutine{Name: "Other", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Read."})

	t.Run("briefs.28 a routine a rate limit put back to wait over 5 minutes says so, not that the Mac slept", func(t *testing.T) {
		got := s.r.watch(t).until(t, "the brief shows", hasBriefs(1))
		wantBrief(t, briefs(got)[0], fired.Add(-time.Minute), "Two PRs wait.", api.Brief{Timer: r.ID,
			Kind: api.TimerRoutine, Name: "Limited",
			Lines: []string{queueLine(startedAt(t, s.home), fired.Add(-time.Minute))}})
	})
}

func TestRoutineOutcomes(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	before := time.Now()
	tooLate := thisMinute().Add(-13 * time.Hour)
	create := func(name string, slot time.Time) api.Timer {
		return s.r.newRoutine(t, api.NewRoutine{Name: name, Schedule: dailyAt(slot), Prompt: "Read Slack."})
	}
	hourAgo := thisMinute().Add(-time.Hour)
	told, quiet, stopped := create("Told", hourAgo), create("Quiet", hourAgo), create("Stopped", hourAgo)
	skipped := create("Skipped", tooLate)

	s.tell(nil, "Two PRs wait.")
	s.r.runNow(t, told.ID)
	runsEnded(t, s.home, 1)
	s.quiet()
	s.r.runNow(t, quiet.ID)
	runsEnded(t, s.home, 2)
	s.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
	call := len(s.fake.Requests()) + 1
	s.r.runNow(t, stopped.ID)
	answering(t, s.fake, call)
	s.r.stop(t, number(t, s.home, "SELECT id FROM runs WHERE kind = 'timer' AND ended_at IS NULL"))
	runsEnded(t, s.home, 3)

	s.asleepAt(t, skipped.ID, tooLate)
	for end := time.Now().Add(10 * time.Second); nextRun(t, s.home, skipped.ID) == tooLate.UnixMilli(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the skipped slot was never moved on")
		}
	}
	listed := s.r.timers(t)

	for _, want := range []struct{ name, outcome string }{
		{"Told", "told"}, {"Quiet", "quiet"}, {"Stopped", "failed"}, {"Skipped", "skipped"}} {
		t.Run("timers.54 a routine whose last fire "+want.outcome+" lists "+want.outcome+" with its time", func(t *testing.T) {
			var got *api.Timer
			for _, tm := range listed {
				if tm.Name == want.name {
					got = &tm
				}
			}
			if got == nil || got.LastOutcome != want.outcome || got.LastOutcomeAt == nil ||
				*got.LastOutcomeAt < before.UnixMilli() || *got.LastOutcomeAt > time.Now().UnixMilli() {
				t.Errorf("%s is %+v, want last outcome %s, between %d and now", want.name, got, want.outcome, before.UnixMilli())
			}
		})
	}
}

func TestInterruptedFires(t *testing.T) {
	t.Parallel()
	fake := fakeapi.New(t)
	home := t.TempDir()
	r := start(t, home, fake)
	routineBot := r.bot
	followBot, tidyBot := r.create(t, "Follow"), r.create(t, "Tidy")
	poll := r.newRoutine(t, api.NewRoutine{
		Name: "Poll", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Read Slack."})
	check := addFollowup(t, home, followBot, "check-ravi", "Did Ravi reply?", time.Now().Add(24*time.Hour))
	tidy := number(t, home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", tidyBot)
	r.quit(t)

	// Each fire was taken by a run for the third time, and reefd stopped in the middle of it.
	fired := time.Now().Add(-5 * time.Minute)
	for _, f := range []struct {
		bot, timer int64
		kind, name string
	}{{routineBot, poll.ID, api.TimerRoutine, "Poll"}, {followBot, check, api.TimerFollowup, "check-ravi"},
		{tidyBot, tidy, "system", "tidy-memory"}} {
		res, err := openDB(t, home).Exec("INSERT INTO runs (bot_id, started_at, kind) VALUES (?, ?, 'timer')",
			f.bot, fired.Add(time.Minute).UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		run, _ := res.LastInsertId()
		payload, _ := json.Marshal(map[string]any{"timer": f.timer, "kind": f.kind, "name": f.name,
			"prompt": "Go.", "skills": []string{}, "due": fired, "fired": fired})
		_, err = openDB(t, home).Exec(`INSERT INTO events (bot_id, source, source_id, payload, run_id, attempts,
			created_at) VALUES (?, 'timer', ?, ?, ?, 3, ?)`, f.bot, fmt.Sprintf("%d:%d", f.timer, fired.UnixMilli()),
			string(payload), run, fired.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	r = start(t, home, fake)

	t.Run("timers.52 a routine's or follow-up's fire interrupted 3 times leaves \"Couldn't run: interrupted\" in the chat", func(t *testing.T) {
		for _, want := range []api.Brief{
			{Timer: poll.ID, Kind: api.TimerRoutine, Name: "Poll", Lines: []string{}, Error: "Couldn't run: interrupted"},
			{Timer: check, Kind: api.TimerFollowup, Name: "check-ravi", Lines: []string{}, Error: "Couldn't run: interrupted"},
		} {
			bot := routineBot
			if want.Kind == api.TimerFollowup {
				bot = followBot
			}
			snap := r.as(bot).watch(t).until(t, "the chat", first)
			if got := briefs(snap); len(got) != 1 {
				t.Fatalf("%s: %d briefs, want 1", want.Name, len(got))
			} else {
				wantBrief(t, got[0], fired.Add(-time.Minute), "", want)
			}
		}
	})

	t.Run("timers.52 a tidy interrupted 3 times leaves nothing in the chat", func(t *testing.T) {
		snap := r.as(tidyBot).watch(t).until(t, "the chat", first)
		if got := briefs(snap); len(got) != 0 || len(snap.Notices) != 0 {
			t.Errorf("the chat has briefs %+v and notices %+v, want none", got, snap.Notices)
		}
		if n := number(t, home, "SELECT count(*) FROM outbox WHERE bot_id = ? AND brief IS NOT NULL", tidyBot); n != 0 {
			t.Errorf("%d brief rows for the tidy, want none", n)
		}
	})

	t.Run("timers.54 a routine whose fire was interrupted 3 times lists failed", func(t *testing.T) {
		got := routine(r.as(routineBot).watch(t).until(t, "the list", first), "Poll")
		if got == nil || got.LastOutcome != "failed" || got.LastOutcomeAt == nil || *got.LastOutcomeAt < fired.UnixMilli() {
			t.Errorf("routine %+v, want last outcome failed, after %d", got, fired.UnixMilli())
		}
	})
}

func TestOvertakenRun(t *testing.T) {
	t.Parallel()
	// cutOff is a shelf whose routine's slot fired 5 minutes late into a run that is still open.
	cutOff := func(t *testing.T) (*shelf, api.Timer, chan struct{}) {
		s := newShelf(t, fakeslack.Config{}, _retryEnv...)
		r := s.r.newRoutine(t, api.NewRoutine{
			Name: "Morning", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Read Slack."})
		release := make(chan struct{})
		s.fake.Queue(fakeapi.Reply{Text: "Reading Slack.", Pause: release, Fail: true})
		s.r.quit(t)
		setNext(t, s.home, r.ID, time.Now().Add(-5*time.Minute))
		s.r = start(t, s.home, s.fake, _retryEnv...)
		answering(t, s.fake, 1)
		return s, r, release
	}
	oneBrief := func(t *testing.T, s *shelf) {
		t.Helper()
		got := s.r.watch(t).until(t, "the later slot's brief shows", hasBriefs(1))
		if text := briefs(got)[0].Text; text != "Two PRs wait." {
			t.Errorf("the brief says %q", text)
		}
		if n := number(t, s.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); n != 0 {
			t.Errorf("%d fires still wait, want none", n)
		}
	}

	t.Run("timers.75 a run a server error cuts off after the next slot came due leaves one brief", func(t *testing.T) {
		t.Parallel()
		s, r, release := cutOff(t)
		setNext(t, s.home, r.ID, time.Now())
		for end := time.Now().Add(30 * time.Second); number(t, s.home,
			"SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL") == 0; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("waited 30 s for the next slot to fire")
			}
		}
		// claude asks once more after the cut stream.
		s.fake.Queue(fakeapi.Reply{Status: http.StatusInternalServerError})
		s.tell(nil, "Two PRs wait.")
		close(release)
		oneBrief(t, s)
	})

	t.Run("timers.75 a run a quit cuts off leaves one brief when the next slot comes due before the restart", func(t *testing.T) {
		t.Parallel()
		s, r, _ := cutOff(t)
		s.r.quit(t)
		slot := time.Now()
		setNext(t, s.home, r.ID, slot)
		s.tell(nil, "Two PRs wait.")
		s.r = start(t, s.home, s.fake, _retryEnv...)
		oneBrief(t, s)
		// The brief is the new slot's: had the old fire run again, that slot would post a second one.
		if n := number(t, s.home, fmt.Sprintf(`SELECT count(*) FROM events e JOIN runs r ON r.id = e.run_id
			WHERE e.source = 'timer' AND e.source_id <> '%d:%d' AND r.error IS NULL`, r.ID, slot.UnixMilli())); n != 0 {
			t.Errorf("the run the quit cut off went again")
		}
	})
}

func TestEditedWhileQueued(t *testing.T) {
	t.Parallel()
	t.Run("timers.53 a routine edited while its fire waits runs the edited prompt and skills", func(t *testing.T) {
		s := newShelf(t, fakeslack.Config{})
		seedSkill(t, s.home, s.r.bot, "status-update", _statusDesc, _statusText)
		release := s.holdRun(t)
		queued := s.r.newRoutine(t, api.NewRoutine{
			Name: "Queued", Schedule: dailyAt(thisMinute().Add(-time.Hour)), Prompt: "Old prompt."})
		s.quiet()
		calls := len(s.fake.Requests())
		s.r.runNow(t, queued.ID)
		if res := s.r.patchTimer(t, queued.ID, `{"prompt":"New prompt.","skills":["status-update"]}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		close(release)
		runsEnded(t, s.home, 2)

		head := `[Routine "Queued".` + " Sam" + _howToReachDaily
		want := head + _skillLead + "\n<skill name=\"status-update\">\n" + skillMD("status-update", _statusDesc, _statusText) +
			"</skill>\n" + _skillReply + "\n" + "New prompt."
		if got := said([]string{firstMessage(t, s.fake, calls)})[0]; got != want {
			t.Errorf("the run was asked:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestRateLimitedAfterPause(t *testing.T) {
	t.Parallel()
	env := append(_retryEnv, "ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")
	t.Run("timers.55 a rate limit that ends the run of a routine paused meanwhile does not put the fire back", func(t *testing.T) {
		d := newDiary(t, env...)
		slot := thisMinute().Add(-time.Minute)
		routine := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: dailyAt(slot), Prompt: "Summarise Slack."})
		release := make(chan struct{})
		o := d.owner("Two PRs wait.", "[]")
		d.fake.Queue(fakeapi.Reply{Tool: &o, Pause: release}, fakeapi.Reply{Status: http.StatusTooManyRequests})
		d.r.quit(t)
		setNext(t, d.home, routine.ID, slot)
		d.r = start(t, d.home, d.fake, env...)
		answering(t, d.fake, 1)
		if res := d.r.patchTimer(t, routine.ID, `{"paused":true}`); res.StatusCode != http.StatusOK {
			t.Fatalf("pause: %d", res.StatusCode)
		}
		close(release)
		timerRunsEnded(t, d.home, d.fake, 1)
		if n := number(t, d.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); n != 0 {
			t.Errorf("%d timer fires waiting, want 0: the run's routine was paused", n)
		}
		const limited = "API Error: Server is temporarily limiting requests (not your usage limit) · fakeapi: scripted status 429"
		var ended string
		if err := openDB(t, d.home).QueryRow("SELECT COALESCE(error, '') FROM runs WHERE kind = 'timer' AND ended_at IS NOT NULL").Scan(&ended); err != nil || ended != limited {
			t.Errorf("run error %q, %v; want %q", ended, err, limited)
		}
		var outcome string
		err := openDB(t, d.home).QueryRow("SELECT COALESCE(last_outcome, '') FROM timers WHERE id = ?", routine.ID).Scan(&outcome)
		if err != nil || outcome != "" {
			t.Errorf("last outcome %q, %v; want none", outcome, err)
		}
	})
}
