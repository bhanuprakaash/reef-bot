package e2e

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func TestChannelBookmarks(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	releases := d.r.newRoutine(t, api.NewRoutine{Name: "Releases", Schedule: "weekdays 10:00", Prompt: "Watch #releases."})
	oldest := func(at time.Time) string { return `"oldest":"` + strconv.FormatInt(at.Unix(), 10) + `.000000"` }
	markFor := func(timer int64, source string) int64 {
		return number(t, d.home, "SELECT COALESCE(max(since), 0) FROM bookmarks WHERE timer_id = ? AND source = ?", timer, source)
	}
	rows := func(timer int64) int64 {
		return number(t, d.home, "SELECT count(*) FROM bookmarks WHERE timer_id = ?", timer)
	}

	t.Run("briefs.30 a channel read back to its oldest and paged to the end moves its own bookmark, one left half read or not read back keeps its own", func(t *testing.T) {
		setMark(t, d.home, standup.ID, _mark)
		setMark(t, d.home, releases.ID, _other)
		d.script(
			d.slack("read_channel", `{"channel_id":"eng",`+oldest(_mark)+`}`),
			d.slack("read_channel", `{"channel_id":"releases","limit":1}`),
			d.slack("read_channel", `{"channel_id":"random",`+oldest(_mark.Add(time.Hour))+`}`))
		d.run(t, standup.ID)
		first := lastStart(t, d.home)

		if got := markFor(standup.ID, "slack:C_ENG"); got != first {
			t.Errorf("slack:C_ENG %d, want the run's start %d", got, first)
		}
		for _, source := range []string{"slack:C_RELEASES", "slack:C_RANDOM"} {
			if got := markFor(standup.ID, source); got != 0 {
				t.Errorf("%s %d, want no bookmark", source, got)
			}
		}
		if got := markOf(t, d.home, standup.ID); got != _mark.UnixMilli() {
			t.Errorf("slack bookmark %d, want it unmoved at %d: a channel is half read", got, _mark.UnixMilli())
		}
		if got := markOf(t, d.home, releases.ID); got != _other.UnixMilli() || rows(releases.ID) != 1 {
			t.Errorf("the other routine has bookmark %d in %d rows, want %d in 1", got, rows(releases.ID), _other.UnixMilli())
		}
	})

	t.Run("briefs.29 a channel with a bookmark newer than its source's has a line of its own, with its own oldest", func(t *testing.T) {
		at := _mark.Add(2 * _day)
		setMark(t, d.home, standup.ID, _mark)
		_, err := openDB(t, d.home).Exec(`INSERT OR REPLACE INTO bookmarks (timer_id, source, since, updated_at)
			VALUES (?, 'slack:C_ENG', ?, ?)`, standup.ID, at.UnixMilli(), at.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		d.quiet()
		channel := "- slack:C_ENG: since " + at.UTC().Format("2006-01-02T15:04") + "Z (" + botTime(at) + "). " + readLine("it", at)
		wantMarks(t, d.run(t, standup.ID), markLine(_mark.UnixMilli())+"\n"+channel)
	})

	t.Run("briefs.30 a failed source moves no channel", func(t *testing.T) {
		failing := d.r.newRoutine(t, api.NewRoutine{Name: "Failing", Schedule: "weekdays 11:00", Prompt: "Summarise Slack."})
		setMark(t, d.home, failing.ID, _mark)
		d.script(d.slack("read_channel", `{"channel_id":"eng",`+oldest(_mark)+`}`),
			d.slack("read_channel", `{"channel_id":"eng","oldest":"x"}`))
		d.run(t, failing.ID)
		if got := markOf(t, d.home, failing.ID); got != _mark.UnixMilli() || rows(failing.ID) != 1 {
			t.Errorf("slack bookmark %d in %d rows, want %d alone: the source failed", got, rows(failing.ID), _mark.UnixMilli())
		}
	})
}

func TestLookBack(t *testing.T) {
	t.Parallel()
	d := newDiary(t)
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})

	t.Run("briefs.31 a bookmark older than 11 days reads from 11 days before the run's start and the brief says what was skipped", func(t *testing.T) {
		setMark(t, d.home, standup.ID, time.Now().Add(-12*_day))
		d.script(d.slack("read_channel", `{"channel_id":"eng"}`), d.owner("Two PRs wait.", `[]`))
		text := d.run(t, standup.ID)
		wantMarks(t, text, markLine(lastStart(t, d.home)-11*_day.Milliseconds()))
		wantLines(t, d.brief(t), "Two PRs wait.", "Slack had messages from more than 11 days ago; I skipped those.")
	})

	t.Run("briefs.31 a quiet run that skipped a source still leaves a brief with just that line", func(t *testing.T) {
		setMark(t, d.home, standup.ID, time.Now().Add(-12*_day))
		d.script(d.slack("read_channel", `{"channel_id":"eng"}`))
		d.run(t, standup.ID)
		wantLines(t, d.brief(t), "", "Slack had messages from more than 11 days ago; I skipped those.")
	})

	t.Run("briefs.31 a quiet run that didn't read the source leaves no brief, however old its bookmark", func(t *testing.T) {
		setMark(t, d.home, standup.ID, time.Now().Add(-12*_day))
		d.quiet()
		d.run(t, standup.ID)
		d.noBrief(t)
	})
}

func TestGuardedCommit(t *testing.T) {
	t.Parallel()
	items := `[{"id":"slack:C_ENG:2026-11-25T11:05","summary":"review the retry-loop PR","status":"open"}]`
	// held scripts a run that tells something, then waits in its last model call to be released.
	held := func(d *diary) chan struct{} {
		release := make(chan struct{})
		o := d.owner("Two PRs wait.", items)
		d.fake.Queue(fakeapi.Reply{Tool: &o}, fakeapi.Reply{Text: "Done.", Pause: release})
		return release
	}
	// nothing wants no brief and no ledger item, and no outcome or bookmark for timer.
	nothing := func(t *testing.T, d *diary, timer int64) {
		t.Helper()
		var outcome string
		err := openDB(t, d.home).QueryRow("SELECT COALESCE(last_outcome, '') FROM timers WHERE id = ?", timer).Scan(&outcome)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		briefs, ledger := number(t, d.home, "SELECT count(*) FROM outbox"), number(t, d.home, "SELECT count(*) FROM ledger")
		marks := number(t, d.home, "SELECT count(*) FROM bookmarks WHERE timer_id = ?", timer)
		if briefs != 0 || ledger != 0 || outcome != "" || marks != 0 {
			t.Errorf("%d briefs, %d ledger items, outcome %q, %d bookmarks, want none: the run's routine can't post", briefs, ledger, outcome, marks)
		}
	}
	// left wants the run to have ended without an error and written nothing.
	left := func(t *testing.T, d *diary, timer int64) {
		t.Helper()
		nothing(t, d, timer)
		if ended := number(t, d.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND ended_at IS NOT NULL AND error IS NULL"); ended != 1 {
			t.Errorf("%d timer runs ended without an error, want 1", ended)
		}
	}

	t.Run("briefs.36 a paused routine's Run now posts", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		routine := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack.", Paused: true})
		d.script(d.owner("Two PRs wait.", items))
		d.run(t, routine.ID)
		wantLines(t, d.brief(t), "Two PRs wait.")
		if n := number(t, d.home, "SELECT count(*) FROM ledger"); n != 1 {
			t.Errorf("%d ledger items, want 1", n)
		}
	})

	t.Run("briefs.36 a scheduled fire of a routine paused while it ran posts nothing", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		slot := thisMinute().Add(-time.Minute)
		routine := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: dailyAt(slot), Prompt: "Summarise Slack."})
		release := held(d)
		d.asleepAt(t, routine.ID, slot)
		answering(t, d.fake, 2)
		if res := d.r.patchTimer(t, routine.ID, `{"paused":true}`); res.StatusCode != http.StatusOK {
			t.Fatalf("pause: %d", res.StatusCode)
		}
		close(release)
		timerRunsEnded(t, d.home, d.fake, 1)
		left(t, d, routine.ID)
	})

	t.Run("briefs.36 a deleted routine's Run now posts nothing", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t)
		routine := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		release := held(d)
		d.r.runNow(t, routine.ID)
		answering(t, d.fake, 2)
		if res := d.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", routine.ID), ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		close(release)
		timerRunsEnded(t, d.home, d.fake, 1)
		left(t, d, routine.ID)
	})

	for _, how := range []string{"ends well", "fails", "is rate limited", "is cut off by a restart", "is cut off by its last restart"} {
		t.Run("briefs.36 a deleted routine's run that "+how+" writes nothing for the routine that took its id", func(t *testing.T) {
			t.Parallel()
			env := append(_retryEnv, "ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")
			d := newDiary(t, env...)
			routine := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
			release := make(chan struct{})
			o := d.owner("Old routine's news.", items)
			second := fakeapi.Reply{Text: "Done."}
			switch how {
			case "fails":
				second = fakeapi.Reply{Status: http.StatusForbidden}
			case "is rate limited":
				second = fakeapi.Reply{Status: http.StatusTooManyRequests}
			case "is cut off by a restart", "is cut off by its last restart":
				second = fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})}
			}
			d.fake.Queue(fakeapi.Reply{Tool: &o, Pause: release}, second)
			d.r.runNow(t, routine.ID)
			answering(t, d.fake, 1)
			if res := d.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", routine.ID), ""); res.StatusCode != http.StatusNoContent {
				t.Fatalf("delete: %d", res.StatusCode)
			}
			next := d.r.newRoutine(t, api.NewRoutine{Name: "Releases", Schedule: "weekdays 10:00", Prompt: "Watch #releases."})
			if next.ID != routine.ID {
				t.Fatalf("the new routine has id %d, want the deleted one's %d", next.ID, routine.ID)
			}
			close(release)
			switch how {
			case "is cut off by a restart", "is cut off by its last restart":
				answering(t, d.fake, 2)
				d.r.kill(t)
				if how == "is cut off by its last restart" {
					if _, err := openDB(t, d.home).Exec("UPDATE events SET attempts = 3 WHERE source = 'timer'"); err != nil {
						t.Fatal(err)
					}
				}
				d.r = start(t, d.home, d.fake, env...)
				if n := number(t, d.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IN (SELECT id FROM runs WHERE error = 'interrupted')"); n != 1 {
					t.Errorf("%d fires stayed on the interrupted run, want 1: the deleted routine's is not put back", n)
				}
			default:
				timerRunsEnded(t, d.home, d.fake, 1)
				if n := number(t, d.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); n != 0 {
					t.Errorf("%d timer fires waiting, want 0: the deleted routine's is not put back", n)
				}
			}
			nothing(t, d, next.ID)
		})
	}

	for _, how := range []string{"paused", "deleted"} {
		t.Run("briefs.36 a run that fails after its routine was "+how+" posts nothing", func(t *testing.T) {
			t.Parallel()
			d := newDiary(t)
			slot := thisMinute().Add(-time.Minute)
			routine := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: dailyAt(slot), Prompt: "Summarise Slack."})
			release := make(chan struct{})
			// claude retries after an error mid-stream; the retry gets the 403.
			d.fake.Queue(fakeapi.Reply{Text: "Half a thought, then an error", Pause: release, Fail: true},
				fakeapi.Reply{Status: http.StatusForbidden})
			d.asleepAt(t, routine.ID, slot)
			answering(t, d.fake, 1)
			if how == "paused" {
				if res := d.r.patchTimer(t, routine.ID, `{"paused":true}`); res.StatusCode != http.StatusOK {
					t.Fatalf("pause: %d", res.StatusCode)
				}
			} else if res := d.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", routine.ID), ""); res.StatusCode != http.StatusNoContent {
				t.Fatalf("delete: %d", res.StatusCode)
			}
			close(release)
			timerRunsEnded(t, d.home, d.fake, 1)
			if failed := number(t, d.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND error IS NOT NULL"); failed != 1 {
				t.Fatalf("%d timer runs failed, want 1", failed)
			}
			if briefs := number(t, d.home, "SELECT count(*) FROM outbox"); briefs != 0 {
				t.Errorf("%d briefs, want none: the run's routine can't post", briefs)
			}
		})
	}
}
