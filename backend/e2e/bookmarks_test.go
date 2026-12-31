package e2e

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

const (
	_halfLine = "Slack had more than I read this time; the next brief picks up the rest."
)

var (
	_other = time.Now().Add(-5 * _day).Truncate(time.Minute)
	// _markLine and _otherLine are the lines <bookmarks> gives for _mark and _other.
	_markLine  = markLine(_mark.UnixMilli())
	_otherLine = markLine(_other.UnixMilli())
)

func wantLines(t *testing.T, m api.Message, text string, lines ...string) {
	t.Helper()
	if m.Text != text || m.Brief == nil || !slices.Equal(m.Brief.Lines, lines) {
		t.Errorf("brief %+v, want the text %q under the lines %q", m, text, lines)
	}
}

// lastStartOf is when the latest run of the timer started, in unix ms.
func lastStartOf(t *testing.T, home string, timer int64) int64 {
	t.Helper()
	return number(t, home, `SELECT max(r.started_at) FROM runs r JOIN events e ON e.run_id = r.id
		WHERE e.source = 'timer' AND e.source_id LIKE ?`, strconv.FormatInt(timer, 10)+":%")
}

func TestBookmarks(t *testing.T) {
	t.Parallel()
	// bookmarked is a diary with two routines, and another bot with one.
	bookmarked := func(t *testing.T) (d *diary, standup, releases, scouting api.Timer, scout int64) {
		d = newDiary(t)
		standup = d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		releases = d.r.newRoutine(t, api.NewRoutine{Name: "Releases", Schedule: "weekdays 10:00", Prompt: "Watch #releases."})
		scout = d.r.create(t, "Scout")
		scouting = d.r.as(scout).newRoutine(t, api.NewRoutine{Name: "Scouting", Schedule: "weekdays 11:00", Prompt: "Look around."})
		return d, standup, releases, scouting, scout
	}

	t.Run("briefs.29 a routine with no bookmark reads from 24 hours before the run's start", func(t *testing.T) {
		t.Parallel()
		d, standup, _, _, _ := bookmarked(t)
		d.quiet()
		text := d.run(t, standup.ID)
		window := markLine(lastStart(t, d.home) - _day.Milliseconds())
		wantMarks(t, text, window)
		if strings.Index(text, "<bookmarks>") > strings.Index(text, "</known>") {
			t.Errorf("<bookmarks> is not in <known>: %q", text)
		}
	})

	t.Run("briefs.13 a source not read on a first run keeps the window <bookmarks> showed", func(t *testing.T) {
		t.Parallel()
		d, standup, _, _, _ := bookmarked(t)
		d.quiet()
		d.run(t, standup.ID)
		window := markLine(lastStart(t, d.home) - _day.Milliseconds())
		if got, want := markOf(t, d.home, standup.ID), lastStart(t, d.home)-_day.Milliseconds(); got != want {
			t.Errorf("bookmark %d, want the first run's start minus 24 hours, %d", got, want)
		}
		d.quiet()
		wantMarks(t, d.run(t, standup.ID), window)
	})

	t.Run("briefs.29 a late run reads from the routine's bookmark, the last brief", func(t *testing.T) {
		t.Parallel()
		d, standup, _, _, _ := bookmarked(t)
		setMark(t, d.home, standup.ID, _mark)
		d.quiet()
		wantMarks(t, d.run(t, standup.ID), _markLine)
	})

	t.Run("briefs.9 a source read moves that routine's bookmark to the run's start, and no other routine's", func(t *testing.T) {
		t.Parallel()
		d, standup, releases, scouting, _ := bookmarked(t)
		setMark(t, d.home, standup.ID, _mark)
		setMark(t, d.home, releases.ID, _other)
		setMark(t, d.home, scouting.ID, _other)
		d.script(d.slack("read_channel", `{"channel_id":"eng"}`))
		d.run(t, standup.ID)

		if got, want := markOf(t, d.home, standup.ID), lastStart(t, d.home); got != want {
			t.Errorf("Standup's bookmark %d, want the run's start %d", got, want)
		}
		for name, id := range map[string]int64{"Releases": releases.ID, "Scouting, in another bot": scouting.ID} {
			if got := markOf(t, d.home, id); got != _other.UnixMilli() {
				t.Errorf("%s's bookmark moved to %d, want %d", name, got, _other.UnixMilli())
			}
		}
	})

	t.Run("briefs.22 two routines reading one source keep their own bookmarks", func(t *testing.T) {
		t.Parallel()
		d, standup, releases, _, _ := bookmarked(t)
		setMark(t, d.home, standup.ID, _mark)
		setMark(t, d.home, releases.ID, _other)
		d.script(d.slack("read_channel", `{"channel_id":"eng"}`))
		d.run(t, standup.ID)
		d.quiet()
		wantMarks(t, d.run(t, releases.ID), _otherLine)
		if got, want := markOf(t, d.home, standup.ID), lastStartOf(t, d.home, standup.ID); got != want {
			t.Errorf("Standup's bookmark %d, want the start of its own run, %d", got, want)
		}
	})

	t.Run("briefs.21 deleting a routine deletes its bookmarks, and deleting a bot its routines'", func(t *testing.T) {
		t.Parallel()
		d, standup, releases, scouting, scout := bookmarked(t)
		count := func(timer int64) int64 {
			return number(t, d.home, "SELECT count(*) FROM bookmarks WHERE timer_id = ?", timer)
		}
		setMark(t, d.home, standup.ID, _mark)
		setMark(t, d.home, releases.ID, _other)
		setMark(t, d.home, scouting.ID, _mark)
		if res := d.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", standup.ID), ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete routine: %d", res.StatusCode)
		}
		if got, kept := count(standup.ID), count(releases.ID); got != 0 || kept != 1 {
			t.Errorf("bookmarks left: Standup's %d, Releases' %d, want 0 and 1", got, kept)
		}
		res := request(t, d.r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", d.r.url, scout), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete bot: %d", res.StatusCode)
		}
		if got := count(scouting.ID); got != 0 {
			t.Errorf("%d bookmarks of the deleted bot's routine left, want 0", got)
		}
	})
}

func TestBookmarkReads(t *testing.T) {
	t.Parallel()
	seed := fakeslack.Default(t)
	d := &diary{shelf: newShelf(t, fakeslack.Config{Slack: seed})}
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	thread := fmt.Sprintf(`{"channel_id":"eng","message_ts":%q}`, seed.Channels["C_ENG"].TS(1))

	for _, c := range []struct {
		name  string
		tool  string
		input string
		moved bool
	}{
		{"slack_read_channel moves the bookmark", "read_channel", `{"channel_id":"eng"}`, true},
		{"slack_read_thread moves the bookmark", "read_thread", thread, true},
		{"slack_search_public moves the bookmark", "search_public", `{"query":"retry"}`, true},
		{"slack_search_channels alone leaves the bookmark", "search_channels", `{"query":"eng"}`, false},
		{"no call leaves the bookmark", "", "", false},
	} {
		t.Run("briefs.10 "+c.name, func(t *testing.T) {
			setMark(t, d.home, standup.ID, _mark)
			if c.tool == "" {
				d.quiet()
			} else {
				d.script(d.slack(c.tool, c.input))
			}
			d.run(t, standup.ID)
			want := _mark.UnixMilli()
			if c.moved {
				want = lastStart(t, d.home)
			}
			if got := markOf(t, d.home, standup.ID); got != want {
				t.Errorf("bookmark %d, want %d", got, want)
			}
		})
	}
}

func TestFollowupReads(t *testing.T) {
	t.Parallel()
	fake := fakeapi.New(t)
	slack := newSlack(t, fake, fakeslack.Config{})
	d := &diary{shelf: newShelfOn(t, fake)}
	standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	setMark(t, d.home, standup.ID, _mark)

	// A follow-up fires on a start, as one that came due while the Mac slept does.
	followup := func(name string) string {
		calls := len(d.fake.Requests())
		d.r.quit(t)
		addFollowup(t, d.home, d.r.bot, name, "Check Slack again.", time.Now().Add(-time.Minute))
		d.r = start(d.t, d.home, d.fake)
		d.ended++
		timerRunsEnded(t, d.home, d.fake, d.ended)
		return userTexts(t, d.fake.Requests()[calls])[0]
	}

	t.Run("briefs.11 a follow-up's reads never move a bookmark, and it is given none", func(t *testing.T) {
		d.script(d.slack("read_channel", `{"channel_id":"eng"}`))
		text := followup("again")
		if got := markOf(t, d.home, standup.ID); got != _mark.UnixMilli() {
			t.Errorf("bookmark moved to %d, want %d", got, _mark.UnixMilli())
		}
		if strings.Contains(text, "<bookmarks>") {
			t.Errorf("a follow-up's first message has bookmarks: %q", text)
		}
		if n := number(t, d.home, "SELECT count(*) FROM bookmarks"); n != 1 {
			t.Errorf("%d bookmarks, want only the routine's", n)
		}
	})

	t.Run("briefs.27 a follow-up that tells something starts with its half-read line", func(t *testing.T) {
		d.script(d.slack("read_channel", `{"channel_id":"eng","limit":1}`), d.owner("Nothing new.", `[]`))
		followup("half-read")
		wantLines(t, d.brief(t), "Nothing new.", "Slack had more than I read, so this may not cover everything.")
	})

	t.Run("briefs.27 a follow-up that tells nothing leaves no message, whatever it half read", func(t *testing.T) {
		d.script(d.slack("read_channel", `{"channel_id":"eng","limit":1}`))
		followup("quiet")
		d.noBrief(t)
	})

	outcome := func(t *testing.T, name, want string) {
		t.Helper()
		got := column(t, d.home, "SELECT COALESCE(last_outcome, '') FROM timers WHERE name = '"+name+"'")
		if !slices.Equal(got, []string{want}) {
			t.Errorf("follow-up %s has outcome %q, want %q", name, got, want)
		}
	}
	alone := func(t *testing.T, name string) {
		t.Helper()
		m := d.brief(t)
		wantLines(t, m, "", "Couldn't read Slack this time, so this doesn't cover it.")
		if m.Brief == nil || m.Brief.Name != name || m.Brief.Kind != api.TimerFollowup {
			t.Errorf("brief %+v, want it under the follow-up %s", m.Brief, name)
		}
		outcome(t, name, "told")
	}

	t.Run("briefs.27 a follow-up that read everything and tells nothing leaves no message, and is quiet", func(t *testing.T) {
		d.script(d.slack("read_channel", `{"channel_id":"eng"}`))
		followup("read-all")
		d.noBrief(t)
		outcome(t, "read-all", "quiet")
	})

	t.Run("briefs.27 a follow-up with a failed read that tells nothing leaves the failed line alone, and is told", func(t *testing.T) {
		d.script(d.slack("read_channel", `{"channel_id":"eng","oldest":"x"}`))
		followup("bad-read")
		alone(t, "bad-read")
	})

	t.Run("briefs.27 a follow-up whose Slack is signed out and tells nothing leaves the failed line alone", func(t *testing.T) {
		slack.Revoke()
		d.quiet()
		followup("signed-out")
		alone(t, "signed-out")
	})
}

func TestUnfinishedRuns(t *testing.T) {
	t.Parallel()
	items := `[{"id":"slack:C_ENG:2026-11-25T11:05","summary":"review the retry-loop PR","status":"open"}]`
	for _, how := range []string{"failed", "stopped", "killed"} {
		t.Run("briefs.12 a "+how+" run moves no bookmark and writes no ledger", func(t *testing.T) {
			t.Parallel()
			d := newDiary(t)
			standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
			setMark(t, d.home, standup.ID, _mark)
			feed := d.r.watch(t)
			feed.until(t, "the first snapshot", first)
			o, r := d.owner("Review waits.", items), d.slack("read_channel", `{"channel_id":"eng"}`)
			d.fake.Queue(fakeapi.Reply{Tool: &o}, fakeapi.Reply{Tool: &r})
			if how == "failed" {
				d.fake.Queue(fakeapi.Reply{Status: http.StatusForbidden})
			} else {
				d.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
			}
			d.r.runNow(t, standup.ID)
			switch how {
			case "failed":
				timerRunsEnded(t, d.home, d.fake, 1)
			case "stopped":
				answering(t, d.fake, 3)
				d.r.stop(t, number(t, d.home, "SELECT id FROM runs WHERE kind = 'timer' AND ended_at IS NULL"))
				timerRunsEnded(t, d.home, d.fake, 1)
			case "killed":
				answering(t, d.fake, 3)
				d.r.kill(t)
			}

			if got := markOf(t, d.home, standup.ID); got != _mark.UnixMilli() {
				t.Errorf("bookmark %d, want it unmoved at %d", got, _mark.UnixMilli())
			}
			if n := number(t, d.home, "SELECT count(*) FROM ledger"); n != 0 {
				t.Errorf("%d ledger items, want none", n)
			}
		})
	}
}

func TestStoppedRoutine(t *testing.T) {
	t.Parallel()
	t.Run("briefs.24 a stopped routine run shows its error box, as any failed run does", func(t *testing.T) {
		d := newDiary(t)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		d.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
		d.r.runNow(t, standup.ID)
		answering(t, d.fake, 1)
		d.r.stop(t, number(t, d.home, "SELECT id FROM runs WHERE kind = 'timer' AND ended_at IS NULL"))
		timerRunsEnded(t, d.home, d.fake, 1)
		if m := d.brief(t); m.Brief == nil || m.Brief.Error != "Couldn't run: stopped" {
			t.Errorf("brief %+v, want the error box \"Couldn't run: stopped\"", m)
		}
	})
}

func TestTimerLimit(t *testing.T) {
	t.Parallel()
	t.Run("briefs.25 a routine run still working at the limit is ended with no engine or claude left, and shows its error box", func(t *testing.T) {
		t.Parallel()
		d := newDiary(t, "REEF_TIMER_LIMIT=2s")
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		d.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
		d.r.runNow(t, standup.ID)
		answering(t, d.fake, 1)
		ps := strings.Join(processes(t, d.r.bin), "\n")
		for _, name := range []string{"reef-engine", "claude"} {
			if !strings.Contains(ps, filepath.Join(d.r.bin, name)) {
				t.Fatalf("no %s under %s while the run works: %q", name, d.r.bin, ps)
			}
		}
		timerRunsEnded(t, d.home, d.fake, 1)
		if left := processes(t, d.r.bin); len(left) != 0 {
			t.Errorf("left after the limit: %q", left)
		}
		if m := d.brief(t); m.Brief == nil || m.Brief.Error != "Couldn't run: took too long" {
			t.Errorf("brief %+v, want the error box \"Couldn't run: took too long\"", m)
		}
	})

	t.Run("briefs.25 the limit counts from the engine's first message: a claude that starts slower than the limit doesn't end the run", func(t *testing.T) {
		t.Parallel()
		claude, err := exec.LookPath("claude")
		if err != nil {
			t.Fatal("claude is not on PATH")
		}
		slow := t.TempDir()
		writeFile(t, filepath.Join(slow, "claude"), "#!/bin/sh\n[ \"$1\" = --version ] || sleep 3\nexec "+claude+" \"$@\"\n")
		if err := os.Chmod(filepath.Join(slow, "claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		d := newDiary(t, "REEF_TIMER_LIMIT=2s", "PATH="+slow+string(os.PathListSeparator)+os.Getenv("PATH"))
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		d.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
		began := time.Now()
		d.r.runNow(t, standup.ID)
		answering(t, d.fake, 1)
		if took := time.Since(began); took < 3*time.Second {
			t.Fatalf("the model was asked after %s, so claude's start didn't outlast the 2s limit", took)
		}
		if open := number(t, d.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND ended_at IS NULL"); open != 1 {
			t.Errorf("%d timer runs open once the model is asked, want 1: the limit began before the first message", open)
		}
		timerRunsEnded(t, d.home, d.fake, 1)
		if m := d.brief(t); m.Brief == nil || m.Brief.Error != "Couldn't run: took too long" {
			t.Errorf("brief %+v, want the error box \"Couldn't run: took too long\"", m)
		}
	})

	t.Run("timers.37 the next due routine runs once the limit has ended the run before it", func(t *testing.T) {
		t.Parallel()
		// The limit applies to the second run too, so it leaves that run room on a loaded machine.
		d := newDiary(t, "REEF_TIMER_LIMIT=10s")
		stuck := d.r.newRoutine(t, api.NewRoutine{Name: "Stuck", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		next := d.r.newRoutine(t, api.NewRoutine{Name: "Next", Schedule: "weekdays 10:00", Prompt: "Summarise Slack."})
		d.fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
		d.tell(nil, "Two PRs wait.")
		d.r.runNow(t, stuck.ID)
		answering(t, d.fake, 1)
		d.r.runNow(t, next.ID)
		w := d.r.watch(t)
		w.until(t, "the stuck run's brief shows", func(s api.Snapshot) bool { return len(briefs(s)) > 0 })
		timerRunsEnded(t, d.home, d.fake, 2)
		got := briefs(w.until(t, "both briefs show", hasBriefs(2)))
		if got[0].Brief.Error != "Couldn't run: took too long" || got[0].Brief.Name != "Stuck" {
			t.Errorf("first brief %+v, want Stuck's error box \"Couldn't run: took too long\"", got[0])
		}
		if got[1].Text != "Two PRs wait." || got[1].Brief.Name != "Next" || got[1].Brief.Error != "" {
			t.Errorf("second brief %+v with error %q, want Next's \"Two PRs wait.\"", got[1], got[1].Brief.Error)
		}
	})
}

func TestFailedReads(t *testing.T) {
	t.Parallel()
	seed := fakeslack.Default(t)
	fake := fakeapi.New(t)
	slack := newSlack(t, fake, fakeslack.Config{Slack: seed})
	d := &diary{shelf: newShelfOn(t, fake)}
	pages := len(seed.Channels["C_ENG"].Messages) - 1
	bad := `{"channel_id":"eng","oldest":"x"}`
	var made int
	// fresh is a routine of its own, so each case starts from the same place.
	fresh := func(t *testing.T, bookmark bool) api.Timer {
		made++
		r := d.r.newRoutine(t, api.NewRoutine{Name: fmt.Sprintf("Routine %d", made), Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		if bookmark {
			setMark(t, d.home, r.ID, _mark)
		}
		return r
	}
	// unfailed wants the run done, not retried, with its bookmark where want says.
	done := func(t *testing.T, r api.Timer, want int64) {
		t.Helper()
		if got := markOf(t, d.home, r.ID); got != want {
			t.Errorf("bookmark %d, want %d", got, want)
		}
		if open := number(t, d.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); open != 0 {
			t.Errorf("%d timer events waiting to run, want 0: the fire is done", open)
		}
		if runs := number(t, d.home, "SELECT count(*) FROM runs WHERE kind = 'timer'"); runs != int64(d.ended) {
			t.Errorf("%d timer runs, want %d: nothing is retried", runs, d.ended)
		}
	}

	t.Run("briefs.14 a tool error that isn't a known answer fails the source: the bookmark stays and the brief starts with the line", func(t *testing.T) {
		r := fresh(t, true)
		d.script(d.slack("read_channel", bad), d.owner("Two PRs wait.", `[]`))
		d.run(t, r.ID)
		wantLines(t, d.brief(t), "Two PRs wait.", _failedLine)
		done(t, r, _mark.UnixMilli())
	})

	t.Run("briefs.14 a failed read with nothing to tell leaves the line alone", func(t *testing.T) {
		r := fresh(t, true)
		d.script(d.slack("read_channel", bad))
		d.run(t, r.ID)
		wantLines(t, d.brief(t), "", _failedLine)
		done(t, r, _mark.UnixMilli())
	})

	t.Run("briefs.14 one failed call keeps the bookmark even when a retry worked", func(t *testing.T) {
		r := fresh(t, true)
		d.script(d.slack("read_channel", bad), d.slack("read_channel", `{"channel_id":"eng"}`))
		d.run(t, r.ID)
		wantLines(t, d.brief(t), "", _failedLine)
		done(t, r, _mark.UnixMilli())
	})

	for _, c := range []struct{ name, tool, input string }{
		{"channel_not_found", "read_channel", `{"channel_id":"nowhere"}`},
		{"not_in_channel", "read_channel", `{"channel_id":"leads"}`},
		{"thread_not_found", "read_thread", `{"channel_id":"eng","message_ts":"1.000100"}`},
	} {
		t.Run("briefs.14 "+c.name+" is a known answer: the source isn't failed and its bookmark moves", func(t *testing.T) {
			r := fresh(t, true)
			d.script(d.slack(c.tool, c.input))
			d.run(t, r.ID)
			d.noBrief(t)
			done(t, r, lastStart(t, d.home))
		})
	}

	t.Run("briefs.13 a source that failed on a first run keeps the window <bookmarks> showed", func(t *testing.T) {
		r := fresh(t, false)
		d.script(d.slack("read_channel", bad))
		d.run(t, r.ID)
		d.brief(t)
		done(t, r, lastStart(t, d.home)-_day.Milliseconds())
	})

	t.Run("briefs.15 a read with a next page the run never follows is half read: the bookmark stays and the brief starts with the line", func(t *testing.T) {
		r := fresh(t, true)
		d.script(d.slack("read_channel", `{"channel_id":"eng","limit":1}`), d.owner("Standup is short.", `[]`))
		d.run(t, r.ID)
		wantLines(t, d.brief(t), "Standup is short.", _halfLine)
		done(t, r, _mark.UnixMilli())
	})

	t.Run("briefs.15 a half read with nothing to tell leaves no message and no outbox row, and the bookmark stays", func(t *testing.T) {
		r := fresh(t, true)
		d.script(d.slack("read_channel", `{"channel_id":"eng","limit":1}`))
		d.run(t, r.ID)
		d.noBrief(t)
		done(t, r, _mark.UnixMilli())
	})

	t.Run("briefs.15 paging to the end moves the bookmark and adds no line", func(t *testing.T) {
		r := fresh(t, true)
		page := fmt.Sprintf(`{"channel_id":"eng","limit":%d`, pages)
		d.script(d.slack("read_channel", page+`}`), d.slack("read_channel", page+fmt.Sprintf(`,"cursor":"%d"}`, pages)))
		d.run(t, r.ID)
		d.noBrief(t)
		done(t, r, lastStart(t, d.home))
	})

	t.Run("briefs.16 a source both failed and half read gets only the failed line", func(t *testing.T) {
		r := fresh(t, true)
		d.script(d.slack("read_channel", `{"channel_id":"eng","limit":1}`), d.slack("read_channel", bad))
		d.run(t, r.ID)
		wantLines(t, d.brief(t), "", _failedLine)
	})

	t.Run("briefs.14 a server that didn't connect fails the source: the line goes alone and the bookmark stays", func(t *testing.T) {
		r := fresh(t, true)
		slack.Stop()
		d.quiet()
		d.run(t, r.ID)
		wantLines(t, d.brief(t), "", _failedLine)
		done(t, r, _mark.UnixMilli())
	})
}
