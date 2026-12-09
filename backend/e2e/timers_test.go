package e2e

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
	"reefbot/prompt"
)

const (
	_howToReach = " isn't in the chat: call notify_owner only when there is something worth telling " +
		"them; if nothing changed, finish without calling it.]\n"
	_queued = "queued for Sam: it reaches them when this run ends."
)

// shelf is a bot with Slack on and the owner Sam, on a home a test can stop and start again: reefd
// not running is the Mac asleep.
type shelf struct {
	t    *testing.T // the test that made it: a reefd's cleanup is tied to its test, which a subtest's end would trigger
	r    *reefd
	home string
	fake *fakeapi.Server
	tool int // notify_owner calls scripted so far
}

func newShelf(t *testing.T, cfg fakeslack.Config, env ...string) *shelf {
	t.Helper()
	fake := fakeapi.New(t)
	fakeslack.New(t, fake, cfg)
	return newShelfOn(t, fake, env...)
}

// newShelfOn is a shelf on this fake API, with whatever connector it has.
func newShelfOn(t *testing.T, fake *fakeapi.Server, env ...string) *shelf {
	t.Helper()
	s := &shelf{t: t, home: t.TempDir(), fake: fake}
	s.r = start(t, s.home, fake, env...)
	s.r.connect(t, `["slack"]`)
	if res := request(t, s.r.client, http.MethodPut, s.r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	return s
}

// asleepAt is a routine that comes due at slot while reefd isn't running, and reefd running again.
func (s *shelf) asleepAt(t *testing.T, id int64, slot time.Time) {
	t.Helper()
	s.r.quit(t)
	setNext(t, s.home, id, slot)
	s.r = start(s.t, s.home, s.fake)
}

// restart quits reefd and starts it again on the same home.
func (s *shelf) restart(t *testing.T) {
	t.Helper()
	s.r.quit(t)
	s.r = start(s.t, s.home, s.fake)
}

// tell scripts a timer run that calls notify_owner with each text, then ends with a reply no one
// sees. A release holds the run's first model call until it is closed.
func (s *shelf) tell(release <-chan struct{}, texts ...string) {
	for i, text := range texts {
		s.tool++
		input, _ := json.Marshal(map[string]any{"text": text, "items": []any{}})
		reply := fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: fmt.Sprintf("toolu_notify_%d", s.tool), Name: "mcp__owner__notify_owner", Input: string(input)}}
		if i == 0 && release != nil {
			reply.Text, reply.Pause = "Reading Slack.", release
		}
		s.fake.Queue(reply)
	}
	s.fake.Queue(fakeapi.Reply{Text: "That is everything."})
}

// quiet scripts a timer run that finds nothing worth telling.
func (s *shelf) quiet() { s.fake.Queue(fakeapi.Reply{Text: "Nothing new."}) }

func setNext(t *testing.T, home string, id int64, at time.Time) {
	t.Helper()
	res, err := openDB(t, home).Exec("UPDATE timers SET next_run_at = ? WHERE id = ?", at.UnixMilli(), id)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("set the slot of %d timers, want 1", n)
	}
}

// nextRun is the timer's next_run_at in the database, 0 when NULL.
func nextRun(t *testing.T, home string, id int64) int64 {
	t.Helper()
	var next sql.NullInt64
	if err := openDB(t, home).QueryRow("SELECT next_run_at FROM timers WHERE id = ?", id).Scan(&next); err != nil {
		t.Fatal(err)
	}
	return next.Int64
}

// timerEvents are the source ids of the timer events, oldest first.
func timerEvents(t *testing.T, home string) []string {
	t.Helper()
	return column(t, home, "SELECT source_id FROM events WHERE source = 'timer' ORDER BY id")
}

// eventsOf are the timer events of one timer.
func eventsOf(t *testing.T, home string, id int64) []string {
	t.Helper()
	prefix := fmt.Sprintf("%d:", id)
	return slices.DeleteFunc(timerEvents(t, home), func(e string) bool { return !strings.HasPrefix(e, prefix) })
}

func column(t *testing.T, home, query string) []string {
	t.Helper()
	rows, err := openDB(t, home).Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v.String)
	}
	return out
}

// addFollowup stores a follow-up straight in the database, at a time a test chooses.
func addFollowup(t *testing.T, home string, bot int64, name, prompt string, next time.Time) int64 {
	t.Helper()
	res, err := openDB(t, home).Exec(`INSERT INTO timers (bot_id, kind, name, prompt, next_run_at,
		created_at, updated_at) VALUES (?, 'followup', ?, ?, ?, ?, ?)`,
		bot, name, prompt, next.UnixMilli(), time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// runsEnded waits until n runs have ended.
func runsEnded(t *testing.T, home string, n int) {
	t.Helper()
	db := openDB(t, home)
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var got int
		if err := db.QueryRow("SELECT count(*) FROM runs WHERE ended_at IS NOT NULL").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got == n {
			return
		}
		if got > n || time.Now().After(end) {
			t.Fatalf("%d runs have ended, want %d", got, n)
		}
	}
}

// newRoutine makes a routine over the API and wants 201.
func (r *reefd) newRoutine(t *testing.T, req api.NewRoutine) api.Timer {
	t.Helper()
	body, _ := json.Marshal(req)
	res := r.timerCall(t, http.MethodPost, "", string(body))
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create %q: %d", req.Name, res.StatusCode)
	}
	var tm api.Timer
	if err := json.NewDecoder(res.Body).Decode(&tm); err != nil {
		t.Fatal(err)
	}
	return tm
}

// timerCall calls the bot's timers: path is "" for the collection, else "/<id>" or "/<id>/run".
func (r *reefd) timerCall(t *testing.T, method, path, body string) *http.Response {
	t.Helper()
	return request(t, r.client, method, fmt.Sprintf("%s/api/bots/%d/timers%s", r.url, r.bot, path), body)
}

func (r *reefd) patchTimer(t *testing.T, id int64, body string) *http.Response {
	t.Helper()
	return r.timerCall(t, http.MethodPatch, fmt.Sprintf("/%d", id), body)
}

func (r *reefd) runNow(t *testing.T, id int64) {
	t.Helper()
	if res := r.timerCall(t, http.MethodPost, fmt.Sprintf("/%d/run", id), ""); res.StatusCode != http.StatusAccepted {
		t.Fatalf("run now %d: %d", id, res.StatusCode)
	}
}

// refused wants a 400 whose error says want.
func refused(t *testing.T, res *http.Response, want string) {
	t.Helper()
	var e api.Error
	if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(e.Error, want) {
		t.Fatalf("got %d %q, want 400 saying %q", res.StatusCode, e.Error, want)
	}
}

// timers is the Work list the chat's stream carries.
func (r *reefd) timers(t *testing.T) []api.Timer {
	t.Helper()
	return r.watch(t).until(t, "the first snapshot", first).Timers
}

// briefs are the messages a timer run left, oldest first.
func briefs(s api.Snapshot) []api.Message {
	return slices.DeleteFunc(slices.Clone(s.Messages), func(m api.Message) bool { return m.Brief == nil })
}

func hasBriefs(n int) func(api.Snapshot) bool {
	return func(s api.Snapshot) bool { return s.Running == nil && len(briefs(s)) == n }
}

// wantBrief wants the message to be a bot message saying text, under this badge; its Ran must be
// between from and now.
func wantBrief(t *testing.T, m api.Message, from time.Time, text string, want api.Brief) {
	t.Helper()
	if m.From != api.FromBot || m.Text != text || m.Brief == nil {
		t.Fatalf("message %+v, want a bot message saying %q with a brief", m, text)
	}
	got := *m.Brief
	if got.Ran < from.UnixMilli() || got.Ran > time.Now().UnixMilli() {
		t.Errorf("ran %d, want it between %d and now", got.Ran, from.UnixMilli())
	}
	got.Ran = 0
	if !reflect.DeepEqual(got, want) {
		t.Errorf("brief %+v, want %+v", got, want)
	}
}

// _zone is the bot's zone in these tests (reefd runs with TZ set to it): of these zones, one per
// hour with no summer time and all in the browser's list, the one nearest noon when the tests start.
// No test then crosses the bot's midnight, where a new date starts a new session; a fixed
// Asia/Tokyo did, at 15:00 UTC (#250, #251).
var _zone = middayZone(time.Now())

func middayZone(now time.Time) string {
	best, gap := "", 24*time.Hour
	for _, name := range []string{"Pacific/Kiritimati", "Pacific/Tongatapu", "Pacific/Tarawa",
		"Pacific/Noumea", "Australia/Brisbane", "Asia/Tokyo", "Asia/Shanghai", "Asia/Bangkok", "Asia/Dhaka",
		"Asia/Karachi", "Asia/Dubai", "Europe/Istanbul", "Africa/Johannesburg", "Africa/Lagos",
		"Africa/Abidjan", "Atlantic/Cape_Verde", "America/Noronha", "America/Sao_Paulo",
		"America/Santo_Domingo", "America/Panama", "America/Guatemala", "America/Phoenix",
		"Pacific/Pitcairn", "Pacific/Gambier", "Pacific/Honolulu", "Pacific/Niue"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			panic(err)
		}
		local := now.In(loc)
		noon := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, loc)
		if d := local.Sub(noon).Abs(); d < gap {
			best, gap = name, d
		}
	}
	return best
}

func TestMiddayZone(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for at := start; at.Before(start.Add(24 * time.Hour)); at = at.Add(10 * time.Minute) {
		loc, err := time.LoadLocation(middayZone(at))
		if err != nil {
			t.Fatal(err)
		}
		local := at.In(loc)
		noon := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, loc)
		if d := local.Sub(noon).Abs(); d > 30*time.Minute {
			t.Errorf("at %s UTC it is %s in %s, %s from noon", at.Format("15:04"), local.Format("15:04"), loc, d)
		}
	}
}

// zone is _zone, loaded.
func zone() *time.Location {
	loc, err := time.LoadLocation(_zone)
	if err != nil {
		panic(err)
	}
	return loc
}

// botTime is at as the bot reads times: "Mon, Jan 2, 2006, 15:04 GMT+9 (Asia/Tokyo)".
func botTime(at time.Time) string { return prompt.Stamp(at, zone()) }

// zoneTail is what botTime writes after the clock time: " GMT+9 (Asia/Tokyo)".
func zoneTail() string {
	now := time.Now()
	return strings.TrimPrefix(botTime(now), now.In(zone()).Format("Mon, Jan 2, 2006, 15:04"))
}

// dailyAt is the schedule `daily HH:MM` whose slot is at, in the bot's zone.
func dailyAt(at time.Time) string { return "daily " + at.In(zone()).Format("15:04") }

// lateLine is the line a brief that fired late, at ran (unix ms), for the slot at starts with.
func lateLine(slot time.Time, ran int64) string {
	slot, fired := slot.In(zone()), time.UnixMilli(ran).In(zone())
	return fmt.Sprintf("Late: ran at %d:%02d, the Mac was asleep at %d:%02d",
		fired.Hour(), fired.Minute(), slot.Hour(), slot.Minute())
}

// thisMinute is the start of this minute: the slots in a test are minutes before it.
func thisMinute() time.Time { return time.Now().Truncate(time.Minute) }

// claudeEnvs is the environment of each engine and claude process of this reefd, as ps shows it.
func claudeEnvs(t *testing.T, bin string) string {
	t.Helper()
	var all strings.Builder
	for _, p := range processes(t, bin) {
		pid, _, _ := strings.Cut(p, " ")
		out, _ := exec.Command("ps", "eww", "-p", pid).Output()
		all.Write(out)
	}
	return all.String()
}

func TestRoutinesFire(t *testing.T) {
	t.Parallel()
	now := thisMinute()
	slot := now.Add(-time.Minute)
	// fired is a shelf whose Standup routine came due while reefd was stopped and has run once.
	fired := func(t *testing.T) (*shelf, api.Timer) {
		s := newShelf(t, fakeslack.Config{})
		standup := s.r.newRoutine(t, api.NewRoutine{
			Name: "Standup", Schedule: dailyAt(slot), Prompt: "Summarise what changed in Slack."})
		s.tell(nil, "Two PRs wait for you.")
		s.asleepAt(t, standup.ID, slot)
		s.r.watch(t).until(t, "the brief shows", hasBriefs(1))
		return s, standup
	}

	t.Run("timers.1 a due routine fires at its slot and its next slot is the one after", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		standup := s.r.newRoutine(t, api.NewRoutine{
			Name: "Standup", Schedule: dailyAt(slot), Prompt: "Summarise what changed in Slack."})
		wantNext := slot.Add(24 * time.Hour).UnixMilli()
		if standup.Next == nil || *standup.Next != wantNext {
			t.Fatalf("a new routine's next is %v, want %d", standup.Next, wantNext)
		}
		s.tell(nil, "Two PRs wait for you.")
		s.asleepAt(t, standup.ID, slot)

		got := s.r.watch(t).until(t, "the brief shows", hasBriefs(1))
		wantBrief(t, briefs(got)[0], now, "Two PRs wait for you.",
			api.Brief{Timer: standup.ID, Kind: api.TimerRoutine, Name: "Standup", Lines: []string{}})
		if len(got.Timers) != 1 || got.Timers[0].Next == nil || *got.Timers[0].Next != wantNext {
			t.Errorf("timers %+v, want Standup next at %d", got.Timers, wantNext)
		}
		if next := nextRun(t, s.home, standup.ID); next != wantNext {
			t.Errorf("next_run_at %d, want %d", next, wantNext)
		}
	})

	t.Run("timers.2 a slot fires once, however often it comes due or reefd starts", func(t *testing.T) {
		t.Parallel()
		s, standup := fired(t)
		calls := len(s.fake.Requests())
		s.asleepAt(t, standup.ID, slot) // the same slot, due again on a new start

		for end := time.Now().Add(10 * time.Second); nextRun(t, s.home, standup.ID) == slot.UnixMilli(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the slot was never moved on")
			}
		}
		want := []string{fmt.Sprintf("%d:%d", standup.ID, slot.UnixMilli())}
		if got := timerEvents(t, s.home); !slices.Equal(got, want) {
			t.Errorf("timer events %v, want %v", got, want)
		}
		if got := len(s.fake.Requests()); got != calls {
			t.Errorf("%d model calls after the second start, want %d", got, calls)
		}
		if got := column(t, s.home, "SELECT kind FROM runs"); !slices.Equal(got, []string{"timer"}) {
			t.Errorf("runs %v, want one timer run", got)
		}
	})

	t.Run("timers.2 a run killed mid-way is retried and posts one brief", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		slot := now.Add(-2 * time.Minute)
		retry := s.r.newRoutine(t, api.NewRoutine{Name: "Retry", Schedule: dailyAt(slot), Prompt: "Look at Slack again."})
		s.fake.Queue(fakeapi.Reply{Text: "Half a thought", Pause: make(chan struct{})})
		call := len(s.fake.Requests()) + 1
		s.asleepAt(t, retry.ID, slot)
		answering(t, s.fake, call)

		s.r.kill(t)
		s.tell(nil, "Looked twice.")
		s.r = start(s.t, s.home, s.fake)
		got := s.r.watch(t).until(t, "the retried run's brief shows", hasBriefs(1))
		bs := briefs(got)
		if bs[0].Text != "Looked twice." || bs[0].Brief.Name != "Retry" {
			t.Fatalf("briefs %+v, want Retry's once", bs)
		}
		reqs := s.fake.Requests()
		asked := func(i int) string { return said(userTexts(t, reqs[i]))[len(userTexts(t, reqs[i]))-1] }
		if killed, retried := asked(call-1), asked(call); killed != retried {
			t.Errorf("the retry was asked %q, the killed run %q: want the same", retried, killed)
		}
		if got := eventsOf(t, s.home, retry.ID); len(got) != 1 {
			t.Errorf("Retry's timer events %v, want one", got)
		}
	})
}

func TestRoutineZone(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	if res := s.r.patch(t, s.r.bot, `{"timezone":"UTC"}`); res.StatusCode != http.StatusOK {
		t.Fatalf("set zone: %d", res.StatusCode)
	}

	t.Run("timers.33 a bot's new time zone moves its routines' next slots, and nothing else", func(t *testing.T) {
		now := time.Now()
		daily := s.r.newRoutine(t, api.NewRoutine{Name: "Daily", Schedule: "daily 09:00", Prompt: "Look."})
		weekdays := s.r.newRoutine(t, api.NewRoutine{Name: "Weekdays", Schedule: "weekdays 09:00", Prompt: "Look."})
		every := s.r.newRoutine(t, api.NewRoutine{Name: "Poll", Schedule: "every 45m", Prompt: "Poll."})
		paused := s.r.newRoutine(t, api.NewRoutine{Name: "Paused", Schedule: "daily 09:00", Prompt: "Look.", Paused: true})
		followupAt := now.Add(48 * time.Hour).Truncate(time.Minute)
		followup := addFollowup(t, s.home, s.r.bot, "check-ravi", "Did Ravi reply?", followupAt)
		everyNext, pausedNext := nextRun(t, s.home, every.ID), nextRun(t, s.home, paused.ID)

		if res := s.r.patch(t, s.r.bot, `{"timezone":"Asia/Kolkata"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch zone: %d", res.StatusCode)
		}

		kolkata, _ := time.LoadLocation("Asia/Kolkata")
		y, m, d := now.In(kolkata).Date()
		want := time.Date(y, m, d, 9, 0, 0, 0, kolkata)
		if !want.After(now) {
			want = want.AddDate(0, 0, 1)
		}
		if next := nextRun(t, s.home, daily.ID); next != want.UnixMilli() {
			t.Errorf("Daily's next_run_at %d, want 09:00 in Kolkata, %d", next, want.UnixMilli())
		}
		wantWeekdays := want
		for wd := wantWeekdays.Weekday(); wd == time.Saturday || wd == time.Sunday; wd = wantWeekdays.Weekday() {
			wantWeekdays = wantWeekdays.AddDate(0, 0, 1)
		}
		if next := nextRun(t, s.home, weekdays.ID); next != wantWeekdays.UnixMilli() {
			t.Errorf("Weekdays' next_run_at %d, want 09:00 on a weekday in Kolkata, %d", next, wantWeekdays.UnixMilli())
		}
		if next := nextRun(t, s.home, every.ID); next != everyNext {
			t.Errorf("Poll's next_run_at %d, want it as it was, %d", next, everyNext)
		}
		if next := nextRun(t, s.home, paused.ID); next != pausedNext {
			t.Errorf("Paused's next_run_at %d, want it as it was, %d", next, pausedNext)
		}
		if next := nextRun(t, s.home, followup); next != followupAt.UnixMilli() {
			t.Errorf("the follow-up's next_run_at %d, want it as it was, %d", next, followupAt.UnixMilli())
		}
	})
}

func TestMissedSlots(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	now := thisMinute()
	every := s.r.newRoutine(t, api.NewRoutine{Name: "Every thirty", Schedule: "every 30m", Prompt: "Poll Slack."})
	tooLate := now.Add(-13 * time.Hour)
	morning := s.r.newRoutine(t, api.NewRoutine{Name: "Morning", Schedule: dailyAt(tooLate), Prompt: "Morning brief."})
	paused := s.r.newRoutine(t, api.NewRoutine{
		Name: "Paused", Schedule: dailyAt(now.Add(-time.Minute)), Prompt: "Never now.", Paused: true})
	followup := addFollowup(t, s.home, s.r.bot, "check-ravi", "Did Ravi reply?", now.Add(-72*time.Hour))

	// The Mac sleeps. Every thirty missed three slots, Morning is 13 hours late, the follow-up 3 days.
	s.r.quit(t)
	setNext(t, s.home, every.ID, now.Add(-70*time.Minute))
	setNext(t, s.home, morning.ID, tooLate)
	setNext(t, s.home, paused.ID, now.Add(-5*time.Minute))
	slot := now.Add(-10 * time.Minute) // the latest slot Every thirty missed
	s.tell(nil, "Ravi said yes.")
	s.tell(nil, "Two PRs wait.")
	s.r = start(t, s.home, s.fake)
	got := s.r.watch(t).until(t, "both runs end, each with a brief, Every thirty's under its late line", hasBriefs(2))
	runsEnded(t, s.home, 2)

	t.Run("timers.8 a routine that missed several slots fires once, for the latest", func(t *testing.T) {
		want := []string{fmt.Sprintf("%d:%d", every.ID, slot.UnixMilli())}
		if got := eventsOf(t, s.home, every.ID); !slices.Equal(got, want) {
			t.Errorf("Every thirty's timer events %v, want %v", got, want)
		}
		if next, want := nextRun(t, s.home, every.ID), slot.Add(30*time.Minute).UnixMilli(); next != want {
			t.Errorf("Every thirty's next_run_at %d, want %d", next, want)
		}
	})

	t.Run("timers.41 a routine fired over 5 minutes late says when it ran and when it was due, and its prompt doesn't", func(t *testing.T) {
		late := briefs(got)[1]
		if late.Brief == nil {
			t.Fatalf("message %+v has no brief", late)
		}
		wantBrief(t, late, now, "Two PRs wait.", api.Brief{Timer: every.ID, Kind: api.TimerRoutine,
			Name: "Every thirty", Lines: []string{lateLine(slot, late.Brief.Ran)}})
		want := `[Routine "Every thirty".` + " Sam" + _howToReach + "Poll Slack."
		if prompt := said(s.fake.Prompts())[2]; prompt != want {
			t.Errorf("the run was asked %q, want %q", prompt, want)
		}
	})

	t.Run("timers.10 a routine over half its interval late is skipped to its next slot, with no run", func(t *testing.T) {
		if got := eventsOf(t, s.home, morning.ID); len(got) != 0 {
			t.Errorf("Morning's timer events %v, want none", got)
		}
		if next, want := nextRun(t, s.home, morning.ID), tooLate.Add(24*time.Hour).UnixMilli(); next != want {
			t.Errorf("Morning's next_run_at %d, want %d", next, want)
		}
	})

	t.Run("timers.11 a follow-up missed while the Mac slept always fires, once, with no late line", func(t *testing.T) {
		wantBrief(t, briefs(got)[0], now, "Ravi said yes.", api.Brief{Timer: followup, Kind: api.TimerFollowup,
			Name: "check-ravi", Lines: []string{}})
		want := `[Follow-up "check-ravi".` + " Sam" + _howToReach + "Did Ravi reply?"
		if prompt := said(s.fake.Prompts())[0]; prompt != want {
			t.Errorf("the run was asked %q, want %q", prompt, want)
		}
		if next := nextRun(t, s.home, followup); next != 0 {
			t.Errorf("the follow-up's next_run_at is %d after it fired, want NULL", next)
		}
		if ids := timerIDs(got.Timers); slices.Contains(ids, followup) {
			t.Errorf("the fired follow-up is still listed: %v", got.Timers)
		}
	})

	t.Run("timers.6 a paused routine doesn't fire; unpaused it fires at its next slot after now, with no catch-up", func(t *testing.T) {
		if next, want := nextRun(t, s.home, paused.ID), now.Add(-5*time.Minute).UnixMilli(); next != want {
			t.Fatalf("Paused's next_run_at %d, want it as left, %d", next, want)
		}
		if got := eventsOf(t, s.home, paused.ID); len(got) != 0 {
			t.Fatalf("Paused's timer events %v, want none", got)
		}
		var tm api.Timer
		decode(t, s.r.patchTimer(t, paused.ID, `{"paused":false}`), &tm)
		want := now.Add(-time.Minute).Add(24 * time.Hour).UnixMilli()
		if tm.Paused || tm.Next == nil || *tm.Next != want {
			t.Fatalf("unpaused %+v, want next %d", tm, want)
		}
		decode(t, s.r.patchTimer(t, paused.ID, `{"paused":true}`), &tm)
		if !tm.Paused || tm.Next != nil || tm.Name != "Paused" {
			t.Fatalf("paused again %+v, want the row kept with no next run", tm)
		}
	})
}

func TestLateQuiet(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	slot := thisMinute().Add(-8 * time.Minute)
	late := s.r.newRoutine(t, api.NewRoutine{Name: "Late", Schedule: dailyAt(slot), Prompt: "Read Slack."})
	read := fakeapi.ToolUse{ID: "toolu_late", Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"eng"}`}
	s.fake.Queue(fakeapi.Reply{Tool: &read})
	s.quiet()
	s.asleepAt(t, late.ID, slot)
	runsEnded(t, s.home, 1)

	t.Run("briefs.3 a late run that tells nothing leaves no message and no outbox row, moves the bookmark and the fire is done", func(t *testing.T) {
		if rows := column(t, s.home, "SELECT count(*) FROM outbox"); !slices.Equal(rows, []string{"0"}) {
			t.Errorf("outbox rows %v, want 0: the late line alone is no brief", rows)
		}
		if got := s.r.watch(t).until(t, "the chat", hasBriefs(0)); len(got.Messages) != 0 {
			t.Errorf("messages %+v, want none", got.Messages)
		}
		if got, want := markOf(t, s.home, late.ID), lastStart(t, s.home); got != want {
			t.Errorf("Late's bookmark %d, want the run's start %d", got, want)
		}
		if open := column(t, s.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); !slices.Equal(open, []string{"0"}) {
			t.Errorf("timer events waiting to run %v, want 0", open)
		}
	})
}

func timerIDs(ts []api.Timer) []int64 {
	ids := make([]int64, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return ids
}

func TestClockJump(t *testing.T) {
	t.Parallel()

	t.Run("timers.12 while a routine is scheduled the bot checks at least every 10 s, so a jump of the clock fires what is due", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		slot := thisMinute().Add(-time.Minute)
		routine := s.r.newRoutine(t, api.NewRoutine{Name: "Jumpy", Schedule: dailyAt(slot), Prompt: "Look."})
		quiet := s.r.newRoutine(t, api.NewRoutine{Name: "Quiet", Schedule: dailyAt(slot), Prompt: "Look."})
		s.quiet()
		s.quiet()

		// Creating a routine wakes the bot, so the poll under test starts when its loop goes idle after
		// a run, the one thing that ends with no wake after it.
		s.r.runNow(t, quiet.ID)
		runsEnded(t, s.home, 1)
		idle := time.UnixMilli(number(t, s.home, "SELECT max(ended_at) FROM runs"))

		// reefd keeps running: only the stored slot moves. The slot is a moment ahead, so the loop, which
		// may not have reached its idle yet, can't fire it before the poll does.
		setNext(t, s.home, routine.ID, time.Now().Add(2*time.Second))
		var fired int64
		for end := time.Now().Add(20 * time.Second); fired == 0; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the routine never fired")
			}
			rows := column(t, s.home, fmt.Sprintf("SELECT created_at FROM events WHERE source = 'timer' AND source_id LIKE '%d:%%'", routine.ID))
			if len(rows) == 1 {
				_, _ = fmt.Sscan(rows[0], &fired)
			}
		}
		if after := time.UnixMilli(fired).Sub(idle); after < 10*time.Second || after > 11*time.Second {
			t.Errorf("fired %s after the loop went idle, want its poll, 10 s", after)
		}
		runsEnded(t, s.home, 2)
	})
}

func TestTimerRuns(t *testing.T) {
	t.Parallel()
	const (
		cache  = "CLAUDE_CODE_PROMPT_CACHE_TTL=5m"
		cache2 = "CLAUDE_CODE_MESSAGES_PROMPT_CACHE_TTL=5m"
	)
	want := `[Routine "Standup".` + " Sam" + _howToReach + "Summarise Slack."
	// chatted is a shelf with a Standup routine and a chat that has had its first exchange.
	chatted := func(t *testing.T) (*shelf, api.Timer, *chat) {
		s := newShelf(t, fakeslack.Config{})
		standup := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		c := newChat(t, s.r, s.fake)
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		return s, standup, c
	}

	t.Run("timers.4 a timer run starts a new session with the 5-minute cache and the next message resumes the chat's own", func(t *testing.T) {
		t.Parallel()
		s, standup, c := chatted(t)
		release := make(chan struct{})
		s.tell(release, "Standup is quiet today.")
		call := len(s.fake.Requests()) + 1
		s.r.runNow(t, standup.ID)
		answering(t, s.fake, call)
		if env := claudeEnvs(t, s.r.bin); !strings.Contains(env, cache) || !strings.Contains(env, cache2) {
			t.Errorf("the timer run's processes lack the 5-minute cache variables: %s", env)
		}
		texts := userTexts(t, s.fake.Requests()[call-1])
		newSession(t, texts, want)
		if !strings.Contains(texts[0], "<recent_chat>") {
			t.Errorf("the timer run's first message has no recent chat: %q", texts[0])
		}
		close(release)
		c.feed.until(t, "the brief shows", hasBriefs(1))
		c.msgs++

		// The chat's own session: held, to see that a chat run has no 5-minute cache.
		hold := make(chan struct{})
		c.fake.Queue(fakeapi.Reply{Text: "Two.", Pause: hold})
		c.sent++
		c.r.send(t, fmt.Sprintf("m%d", c.sent), "second")
		answering(t, s.fake, call+2) // the timer run made two calls
		if env := claudeEnvs(t, s.r.bin); strings.Contains(env, cache) {
			t.Errorf("a chat run's processes have the 5-minute cache: %s", env)
		}
		close(hold)
		c.msgs += 2
		c.feed.until(t, "the chat run commits", committed(c.msgs))
		reqs := s.fake.Requests()
		resumed(t, userTexts(t, reqs[len(reqs)-1]), 2, "second")
	})

	t.Run("timers.5 a routine run doesn't end the chat's session: idle rollover counts chat runs only", func(t *testing.T) {
		t.Parallel()
		s, standup, c := chatted(t)
		// The chat's last run ended 59 minutes ago, then a routine ran: the chat still resumes.
		res, err := openDB(t, s.home).Exec(`UPDATE runs SET ended_at = ended_at - ?
			WHERE id = (SELECT max(id) FROM runs WHERE kind = 'chat' AND ended_at IS NOT NULL)`,
			(59 * time.Minute).Milliseconds())
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("aged %d runs, want 1", n)
		}
		s.quiet()
		s.r.runNow(t, standup.ID)
		runsEnded(t, s.home, 2)

		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 2, "third")
		kinds := column(t, s.home, "SELECT kind FROM runs ORDER BY id")
		if !slices.Equal(kinds, []string{"chat", "timer", "chat"}) {
			t.Errorf("runs %v", kinds)
		}
	})

	t.Run("briefs.2 notify_owner exists only in timer runs: a chat run has no owner server", func(t *testing.T) {
		t.Parallel()
		s, standup, _ := chatted(t)
		s.quiet()
		s.r.runNow(t, standup.ID)
		runsEnded(t, s.home, 2)
		reqs := s.fake.Requests()
		const notify = "mcp__owner__notify_owner"
		for i, req := range reqs {
			timer := strings.Contains(userTexts(t, req)[0], `[Routine "Standup".`)
			if has := slices.Contains(toolNames(t, req), notify); has != timer {
				t.Errorf("model call %d (timer run %v) has notify_owner %v", i+1, timer, has)
			}
		}
	})
}

func TestClaimOrder(t *testing.T) {
	t.Parallel()
	routines := func(t *testing.T) (s *shelf, standup, digest, lunch api.Timer, feed *feed) {
		s = newShelf(t, fakeslack.Config{})
		standup = s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		digest = s.r.newRoutine(t, api.NewRoutine{Name: "Digest", Schedule: "weekdays 17:00", Prompt: "Write the digest."})
		lunch = s.r.newRoutine(t, api.NewRoutine{Name: "Lunch", Schedule: "weekdays 12:00", Prompt: "Check lunch."})
		feed = s.r.watch(t)
		feed.until(t, "the first snapshot", first)
		return s, standup, digest, lunch, feed
	}

	t.Run("timers.3 owner messages are claimed together, never with a fire; fires go one at a time, oldest first", func(t *testing.T) {
		t.Parallel()
		s, standup, digest, lunch, feed := routines(t)
		holdChat, holdFire := make(chan struct{}), make(chan struct{})
		s.fake.Queue(fakeapi.Reply{Text: "One.", Pause: holdChat},
			fakeapi.Reply{Text: "Nothing new.", Pause: holdFire},
			fakeapi.Reply{Text: "Both."}, fakeapi.Reply{Text: "Nothing new."}, fakeapi.Reply{Text: "Nothing new."})
		s.r.send(t, "m1", "one")
		answering(t, s.fake, 1)
		s.r.send(t, "m2", "two")
		s.r.send(t, "m3", "three")
		s.r.runNow(t, lunch.ID)
		answering(t, s.fake, 2) // the fire starts beside the chat run
		s.r.runNow(t, standup.ID)
		s.r.runNow(t, digest.ID) // both ready while the timer lane is busy
		close(holdChat)
		feed.until(t, "the owner's messages are answered", committed(5))
		waiting := number(t, s.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL")
		open := number(t, s.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND ended_at IS NULL")
		if waiting != 2 || open != 1 {
			t.Errorf("%d fires wait and %d timer runs are open, want two waiting behind the one open", waiting, open)
		}
		close(holdFire)
		runsEnded(t, s.home, 5)

		if got := column(t, s.home, "SELECT kind FROM runs ORDER BY id"); !slices.Equal(got, []string{"chat", "timer", "chat", "timer", "timer"}) {
			t.Errorf("runs %v, want a chat run, a fire, a chat run, then the two fires", got)
		}
		fire := func(name, prompt string) string {
			return `[Routine "` + name + `".` + " Sam" + _howToReach + prompt
		}
		prompts := said(s.fake.Prompts())
		want := []string{"one", fire("Lunch", "Check lunch."), "two\n\nthree",
			fire("Standup", "Summarise Slack."), fire("Digest", "Write the digest.")}
		if !slices.Equal(prompts, want) {
			t.Errorf("the runs were asked %q, want %q", prompts, want)
		}
	})

	t.Run("timers.32 a brief sits after the owner messages that came after its fire, and their replies", func(t *testing.T) {
		t.Parallel()
		s, standup, _, _, feed := routines(t)
		calls := len(s.fake.Requests())
		holdChat, holdFire := make(chan struct{}), make(chan struct{})
		told := notify("toolu_c1", "All quiet.", "[]")
		s.fake.Queue(fakeapi.Reply{Text: "Four.", Pause: holdChat},
			fakeapi.Reply{Tool: &told, Text: "Reading Slack.", Pause: holdFire},
			fakeapi.Reply{Text: "Five."}, fakeapi.Reply{Text: "Told."})
		s.r.send(t, "m4", "four")
		answering(t, s.fake, calls+1)
		s.r.runNow(t, standup.ID)
		answering(t, s.fake, calls+2)
		s.r.send(t, "m5", "five")
		close(holdChat)
		feed.until(t, "both messages are answered", committed(4))
		close(holdFire)
		runsEnded(t, s.home, 3)

		var texts []string
		for _, m := range s.r.watch(t).until(t, "the chat", first).Messages {
			texts = append(texts, m.Text)
		}
		if want := []string{"four", "Four.", "five", "Five.", "All quiet."}; !slices.Equal(texts[len(texts)-5:], want) {
			t.Errorf("the chat ends %q, want %q", texts[len(texts)-5:], want)
		}
		if bots := s.r.bots(t); bots[0].Preview != "All quiet." {
			t.Errorf("the sidebar preview %q, want the brief", bots[0].Preview)
		}
	})
}

func TestTimerBesideChat(t *testing.T) {
	t.Parallel()
	standupShelf := func(t *testing.T) (*shelf, api.Timer, *feed) {
		s := newShelf(t, fakeslack.Config{})
		standup := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		feed := s.r.watch(t)
		feed.until(t, "the first snapshot", first)
		return s, standup, feed
	}
	chatTexts := func(snap api.Snapshot) []string {
		var texts []string
		for _, m := range snap.Messages {
			texts = append(texts, m.Text)
		}
		return texts
	}
	openRuns := func(s *shelf, kind string) int64 {
		return number(t, s.home, "SELECT count(*) FROM runs WHERE kind = ? AND ended_at IS NULL", kind)
	}

	t.Run("timers.36 an owner message gets its reply while a timer run of the bot is open; the brief comes after it", func(t *testing.T) {
		t.Parallel()
		s, standup, feed := standupShelf(t)
		hold := make(chan struct{})
		told := notify("toolu_b1", "All quiet.", "[]")
		s.fake.Queue(fakeapi.Reply{Text: "Reading Slack.", Tool: &told, Pause: hold},
			fakeapi.Reply{Text: "Hi Sam."}, fakeapi.Reply{Text: "Told."})
		s.r.runNow(t, standup.ID)
		answering(t, s.fake, 1)
		s.r.send(t, "m1", "hello")

		feed.until(t, "the reply lands while the timer run works", committed(2))
		if n := openRuns(s, "timer"); n != 1 {
			t.Errorf("%d timer runs open when the reply landed, want the one still working", n)
		}
		close(hold)
		got := feed.until(t, "the brief shows", hasBriefs(1))
		if want := []string{"hello", "Hi Sam.", "All quiet."}; !slices.Equal(chatTexts(got), want) {
			t.Errorf("the chat says %q, want %q", chatTexts(got), want)
		}
	})

	t.Run("timers.36 a brief written during a chat run sits after that run's reply", func(t *testing.T) {
		t.Parallel()
		s, standup, feed := standupShelf(t)
		calls := len(s.fake.Requests())
		hold := make(chan struct{})
		told := notify("toolu_b2", "Still quiet.", "[]")
		s.fake.Queue(fakeapi.Reply{Text: "Sure.", Pause: hold},
			fakeapi.Reply{Tool: &told}, fakeapi.Reply{Text: "Told."})
		s.r.send(t, "m1", "again")
		answering(t, s.fake, calls+1)
		s.r.runNow(t, standup.ID)
		got := feed.until(t, "the brief shows while the chat run works", func(snap api.Snapshot) bool {
			return snap.Running != nil && len(briefs(snap)) == 1
		})
		if n := openRuns(s, "chat"); n != 1 {
			t.Errorf("%d chat runs open when the brief landed, want the one still working", n)
		}
		if want := []string{"again", "Still quiet."}; !slices.Equal(chatTexts(got), want) {
			t.Errorf("the chat says %q, want %q", chatTexts(got), want)
		}
		close(hold)
		got = feed.until(t, "the reply lands", committed(3))
		if want := []string{"again", "Sure.", "Still quiet."}; !slices.Equal(chatTexts(got), want) {
			t.Errorf("the chat says %q, want %q", chatTexts(got), want)
		}
	})
}

// openBoth is a shelf whose bot has a chat run and a timer run, both held in the model by hold.
func openBoth(t *testing.T) (*shelf, chan struct{}) {
	t.Helper()
	s := newShelf(t, fakeslack.Config{})
	standup := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	hold := make(chan struct{})
	s.fake.Queue(fakeapi.Reply{Text: "Talking.", Pause: hold}, fakeapi.Reply{Text: "Reading.", Pause: hold})
	s.r.send(t, "m1", "talk")
	answering(t, s.fake, 1)
	s.r.runNow(t, standup.ID)
	answering(t, s.fake, 2)
	return s, hold
}

func TestBothRunsOpen(t *testing.T) {
	t.Parallel()

	t.Run("chat.20 a chat run and a timer run cut off by a crash each run again once", func(t *testing.T) {
		t.Parallel()
		s, _ := openBoth(t)
		s.r.kill(t)
		s.fake.Queue(fakeapi.Reply{Text: "Back."}, fakeapi.Reply{Text: "Back."})
		s.r = start(s.t, s.home, s.fake)
		got := s.r.watch(t).until(t, "the chat run commits", committed(2))
		runsEnded(t, s.home, 4)

		if want := []string{"talk", "Back."}; got.Messages[0].Text != want[0] || got.Messages[1].Text != want[1] {
			t.Errorf("the chat says %+v, want %q", got.Messages, want)
		}
		runs := column(t, s.home, "SELECT kind || ':' || COALESCE(error, '') FROM runs ORDER BY kind, error")
		if want := []string{"chat:", "chat:interrupted", "timer:", "timer:interrupted"}; !slices.Equal(runs, want) {
			t.Errorf("runs %q, want %q", runs, want)
		}
	})

	t.Run("bots.12 deleting a bot with a chat run and a timer run working leaves no engine or claude", func(t *testing.T) {
		t.Parallel()
		s, _ := openBoth(t)
		ps := processes(t, s.r.bin)
		for _, name := range []string{"reef-engine", "claude"} {
			n := 0
			for _, p := range ps {
				if strings.Contains(p, filepath.Join(s.r.bin, name)) {
					n++
				}
			}
			if n < 2 {
				t.Fatalf("found %d %s processes under %s while both runs work, want 2 in %q", n, name, s.r.bin, ps)
			}
		}
		url := fmt.Sprintf("%s/api/bots/%d", s.r.url, s.r.bot)
		if res := request(t, s.r.client, http.MethodDelete, url, ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		if left := processes(t, s.r.bin); len(left) != 0 {
			t.Fatalf("left after delete: %q", left)
		}
	})

	t.Run("chat.15 Stop on the chat run leaves the timer run working", func(t *testing.T) {
		t.Parallel()
		s, hold := openBoth(t)
		feed := s.r.watch(t)
		s.r.stop(t, feed.until(t, "the chat run shows", running).Running.RunID)
		feed.until(t, "the chat run ends", func(snap api.Snapshot) bool { return snap.Running == nil })
		if n := number(t, s.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND ended_at IS NULL"); n != 1 {
			t.Errorf("%d timer runs open after Stop, want the one still working", n)
		}
		close(hold)
		runsEnded(t, s.home, 2)

		runs := column(t, s.home, "SELECT kind || ':' || COALESCE(error, '') FROM runs ORDER BY kind")
		if want := []string{"chat:stopped", "timer:"}; !slices.Equal(runs, want) {
			t.Errorf("runs %q, want %q", runs, want)
		}
	})
}

func TestTimerTools(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	plain := s.r.create(t, "Plain")
	standup := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	addFollowup(t, s.home, plain, "check", "Look at it.", thisMinute().Add(-time.Minute))
	s.quiet() // the follow-up's run
	s.quiet() // the routine's
	seed := s.r.bot
	s.r.quit(t)
	s.r = start(t, s.home, s.fake)
	s.r.bot = seed          // the bot list now leads with Plain
	runsEnded(t, s.home, 2) // Plain's greeting, and the follow-up
	s.r.runNow(t, standup.ID)
	runsEnded(t, s.home, 3)

	servers := func(req json.RawMessage) []string {
		var out []string
		for _, name := range toolNames(t, req) {
			if !strings.HasPrefix(name, "mcp__") {
				continue
			}
			server := strings.SplitN(name, "__", 3)[1]
			if !slices.Contains(out, server) {
				out = append(out, server)
			}
		}
		slices.Sort(out)
		return out
	}
	reqs := s.fake.Requests()

	t.Run("timers.7 a routine run gets its bot's connections and no others", func(t *testing.T) {
		if got, want := servers(reqs[0]), []string{"memory", "owner", "progress", "routines", "setup", "skills", "timers"}; !slices.Equal(got, want) {
			t.Errorf("the follow-up of a bot with no connections has tools of %v, want %v", got, want)
		}
		if got, want := servers(reqs[1]), []string{"memory", "owner", "progress", "routines", "send", "setup", "skills", "slack", "timers"}; !slices.Equal(got, want) {
			t.Errorf("the routine of a bot with Slack has tools of %v, want %v", got, want)
		}
	})
}

func TestWork(t *testing.T) {
	t.Parallel()
	now := thisMinute()
	slot := now.Add(-time.Minute)

	t.Run("timers.26 a routine is written only by Create: a refused one writes nothing", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		if got := s.r.timers(t); len(got) != 0 {
			t.Fatalf("a fresh bot has timers %+v", got)
		}
		for _, c := range []struct{ body, want string }{
			{`{"name":" ","schedule":"weekdays 09:00","prompt":"Look."}`, "name and prompt are required"},
			{`{"name":"A","schedule":"weekdays 09:00","prompt":"  "}`, "name and prompt are required"},
			{`{"name":"A","schedule":"hourly","prompt":"Look."}`,
				`a schedule is "daily HH:MM", "weekdays HH:MM", "fridays HH:MM" (any one weekday) or "every Nm": "hourly"`},
			{`not json`, "body"},
		} {
			refused(t, s.r.timerCall(t, http.MethodPost, "", c.body), c.want)
		}
		if got := s.r.timers(t); len(got) != 0 {
			t.Fatalf("refused routines left timers %+v", got)
		}
		s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Look."})
		refused(t, s.r.timerCall(t, http.MethodPost, "",
			`{"name":"STANDUP","schedule":"daily 10:00","prompt":"Look."}`), "already has a routine of that name")
		if got := s.r.timers(t); len(got) != 1 {
			t.Fatalf("timers %+v, want the one routine", got)
		}
	})

	t.Run("panel.4 the stream lists each routine, by name, with its schedule, next run and pause", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		standup := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Look."})
		from := time.Now()
		evening := s.r.newRoutine(t, api.NewRoutine{Name: "evening", Schedule: "daily 18:00", Prompt: "Wrap up.", Paused: true})
		poll := s.r.newRoutine(t, api.NewRoutine{Name: "Poll", Schedule: "every 45m", Prompt: "Poll."})
		after := time.Now()

		got := s.r.timers(t)
		if len(got) != 3 || got[0].ID != evening.ID || got[1].ID != poll.ID || got[2].ID != standup.ID {
			t.Fatalf("timers %+v, want evening, Poll, Standup", got)
		}
		if want := (api.Timer{ID: evening.ID, Kind: api.TimerRoutine, Name: "evening", Schedule: "daily 18:00",
			Prompt: "Wrap up.", Paused: true, Skills: []string{}}); !reflect.DeepEqual(got[0], want) {
			t.Errorf("a paused routine %+v, want %+v", got[0], want)
		}
		if n := got[1].Next; n == nil || *n < from.Add(45*time.Minute).UnixMilli() || *n > after.Add(45*time.Minute).UnixMilli() {
			t.Errorf("Poll's next %v, want 45 minutes on from its creation", n)
		}
		got[1].Next = nil
		if want := (api.Timer{ID: poll.ID, Kind: api.TimerRoutine, Name: "Poll", Schedule: "every 45m", Prompt: "Poll.", Skills: []string{}}); !reflect.DeepEqual(got[1], want) {
			t.Errorf("an active routine %+v, want %+v", got[1], want)
		}
		if got[2].Schedule != "weekdays 09:00" || got[2].Next == nil || got[2].Paused {
			t.Errorf("Standup %+v", got[2])
		}
	})

	t.Run("timers.27 a save writes at once; a blank name is refused with its text and saves nothing", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Look."})
		poll := s.r.newRoutine(t, api.NewRoutine{Name: "Poll", Schedule: "every 45m", Prompt: "Poll."})
		var tm api.Timer
		decode(t, s.r.patchTimer(t, poll.ID, `{"name":"Poller"}`), &tm)
		if tm.Name != "Poller" || tm.Prompt != "Poll." || tm.Schedule != "every 45m" {
			t.Errorf("renamed %+v", tm)
		}
		decode(t, s.r.patchTimer(t, poll.ID, `{"prompt":"Poll Slack."}`), &tm)
		if tm.Prompt != "Poll Slack." || tm.Name != "Poller" {
			t.Errorf("prompt changed %+v", tm)
		}
		decode(t, s.r.patchTimer(t, poll.ID, `{"schedule":"daily 07:45"}`), &tm)
		next := time.Date(now.Year(), now.Month(), now.Day(), 7, 45, 0, 0, zone())
		if !next.After(time.Now()) {
			next = next.AddDate(0, 0, 1)
		}
		if tm.Schedule != "daily 07:45" || tm.Next == nil || *tm.Next != next.UnixMilli() {
			t.Errorf("schedule changed %+v, want next %d", tm, next.UnixMilli())
		}

		refused(t, s.r.patchTimer(t, poll.ID, `{"name":"standup"}`), "already has a routine of that name")
		refused(t, s.r.patchTimer(t, poll.ID, `{"name":" "}`), "name and prompt are required")
		refused(t, s.r.patchTimer(t, poll.ID, `{"prompt":""}`), "name and prompt are required")
		var saved api.Timer
		for _, got := range s.r.timers(t) {
			if got.ID == poll.ID {
				saved = got
			}
		}
		if !reflect.DeepEqual(saved, tm) {
			t.Errorf("after refused changes %+v, want it as saved: %+v", saved, tm)
		}
		if res := s.r.patchTimer(t, 99999, `{"name":"Nope"}`); res.StatusCode != http.StatusNotFound {
			t.Errorf("an unknown routine: %d, want 404", res.StatusCode)
		}
	})

	t.Run("timers.28 Run now starts one run at once and leaves the next slot unchanged", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		digest := s.r.newRoutine(t, api.NewRoutine{Name: "Digest", Schedule: dailyAt(slot), Prompt: "Write the digest."})
		s.tell(nil, "Digest ready.")
		from := time.Now()
		s.r.runNow(t, digest.ID)

		got := s.r.watch(t).until(t, "the brief shows", hasBriefs(1))
		wantBrief(t, briefs(got)[0], from, "Digest ready.",
			api.Brief{Timer: digest.ID, Kind: api.TimerRoutine, Name: "Digest", Lines: []string{}})
		wantNext := slot.Add(24 * time.Hour).UnixMilli()
		if next := nextRun(t, s.home, digest.ID); next != wantNext {
			t.Errorf("next_run_at %d after Run now, want %d", next, wantNext)
		}
		if res := s.r.timerCall(t, http.MethodPost, "/99999/run", ""); res.StatusCode != http.StatusNotFound {
			t.Errorf("Run now on an unknown routine: %d, want 404", res.StatusCode)
		}
	})

	t.Run("timers.29 Delete routine removes it, and it never fires again", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		ghost := s.r.newRoutine(t, api.NewRoutine{Name: "Ghost", Schedule: dailyAt(slot), Prompt: "Boo."})
		if res := s.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", ghost.ID), ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d, want 204", res.StatusCode)
		}
		if res := s.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", ghost.ID), ""); res.StatusCode != http.StatusNotFound {
			t.Errorf("delete again: %d, want 404", res.StatusCode)
		}
		for _, tm := range s.r.timers(t) {
			if tm.ID == ghost.ID {
				t.Errorf("the deleted routine is still listed: %+v", tm)
			}
		}
		if got := column(t, s.home, fmt.Sprintf("SELECT name FROM timers WHERE id = %d", ghost.ID)); len(got) != 0 {
			t.Errorf("rows left %v", got)
		}
		before := len(timerEvents(t, s.home))
		s.restart(t) // asleep past its slot: a routine that was there would fire on the next start
		s.r.watch(t).until(t, "the first snapshot", first)
		if got := len(timerEvents(t, s.home)); got != before {
			t.Errorf("%d timer events after the restart, want %d", got, before)
		}
	})

	t.Run("timers.31 a routine changed in one tab shows in every open tab", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		tabA, tabB := s.r.watch(t), s.r.watch(t)
		tabA.until(t, "the first snapshot", first)
		tabB.until(t, "the first snapshot", first)
		in := func(name, schedule string) func(api.Snapshot) bool {
			return func(snap api.Snapshot) bool {
				return slices.ContainsFunc(snap.Timers, func(tm api.Timer) bool {
					return tm.Name == name && tm.Schedule == schedule
				})
			}
		}
		created := s.r.newRoutine(t, api.NewRoutine{Name: "Shared", Schedule: "daily 06:00", Prompt: "Hello."})
		tabA.until(t, "tab A lists it", in("Shared", "daily 06:00"))
		tabB.until(t, "tab B lists it", in("Shared", "daily 06:00"))
		if res := s.r.patchTimer(t, created.ID, `{"schedule":"daily 06:30"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		tabA.until(t, "tab A shows the new schedule", in("Shared", "daily 06:30"))
		tabB.until(t, "tab B shows the new schedule", in("Shared", "daily 06:30"))
		s.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", created.ID), "")
		gone := func(snap api.Snapshot) bool { return !in("Shared", "daily 06:30")(snap) }
		tabA.until(t, "tab A drops it", gone)
		tabB.until(t, "tab B drops it", gone)
	})
}

func TestTimerRunInBackground(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	hold := make(chan struct{})
	d.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: hold})
	calls := len(d.fake.Requests())
	d.r.runNow(t, standup.ID)
	answering(t, d.fake, calls+1)

	t.Run("timers.34 a timer run shows no run in progress: no dots or Stop in the chat, not running in the list", func(t *testing.T) {
		if got := d.r.watch(t).until(t, "the snapshot", first); got.Running != nil {
			t.Errorf("the chat shows %+v, want no run in progress", got.Running)
		}
		for _, b := range d.r.bots(t) {
			if b.Running {
				t.Errorf("%s shows running, want a timer run in the background", b.Name)
			}
		}
	})
	close(hold)
	timerRunsEnded(t, d.home, d.fake, 1)
}
