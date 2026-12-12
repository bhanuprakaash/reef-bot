package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// timerEventAt waits until the timer has n timer events and returns when the latest was made.
func timerEventAt(t *testing.T, home string, timer int64, n int, within time.Duration) time.Time {
	t.Helper()
	for end := time.Now().Add(within); ; time.Sleep(50 * time.Millisecond) {
		rows := column(t, home, fmt.Sprintf("SELECT created_at FROM events WHERE source = 'timer' AND source_id LIKE '%d:%%' ORDER BY id", timer))
		if len(rows) == n {
			var at int64
			_, _ = fmt.Sscan(rows[n-1], &at)
			return time.UnixMilli(at)
		}
		if time.Now().After(end) {
			t.Fatalf("timer %d has %d timer events after %s, want %d", timer, len(rows), within, n)
		}
	}
}

// botRunsEnded waits until n of the bot's runs have ended.
func botRunsEnded(t *testing.T, home string, bot int64, n int) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		got := number(t, home, "SELECT count(*) FROM runs WHERE bot_id = ? AND ended_at IS NOT NULL", bot)
		if got == int64(n) {
			return
		}
		if got > int64(n) || time.Now().After(end) {
			t.Fatalf("%d runs of bot %d have ended, want %d", got, bot, n)
		}
	}
}

func TestScheduler(t *testing.T) {
	t.Parallel()

	t.Run("timers.50 a routine that falls due while another routine's run is held running gets its timer event within 15 s", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		slot := thisMinute().Add(-time.Minute)
		held := r.newRoutine(t, api.NewRoutine{Name: "Held", Schedule: dailyAt(slot), Prompt: "zz-held: look around"})
		next := r.newRoutine(t, api.NewRoutine{Name: "Next", Schedule: dailyAt(slot), Prompt: "zz-next: look around"})
		hold := holdReply(fake, "zz-held")
		fake.Queue(fakeapi.Reply{Match: "zz-next", Text: "Done."})
		t.Cleanup(func() { letGo(hold) })
		before := endedRuns(t, home)
		r.runNow(t, held.ID)
		answering(t, fake, 1)

		due := time.Now().Add(time.Second)
		setNext(t, home, next.ID, due)
		fired := timerEventAt(t, home, next.ID, 1, 16*time.Second)
		if after := fired.Sub(due); after > 15*time.Second {
			t.Errorf("the routine fired %s after its slot, want within 15 s", after)
		}
		if open := number(t, home, "SELECT count(*) FROM runs WHERE ended_at IS NULL"); open != 1 {
			t.Errorf("%d runs open when the routine fired, want only the held one", open)
		}
		letGo(hold)
		runsEnded(t, home, before+2)
	})

	t.Run("timers.51 deleting a bot while its timers come due leaves reefd running and the other bots' timers firing", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		slot := thisMinute().Add(-time.Minute)
		live := r.newRoutine(t, api.NewRoutine{Name: "Live", Schedule: dailyAt(slot), Prompt: "zz-live: look around"})
		fake.Queue(fakeapi.Reply{Match: "zz-live", Text: "Done."})
		gone := moreBots(t, r, 1)[1]
		routine := r.as(gone).newRoutine(t, api.NewRoutine{Name: "Gone", Schedule: dailyAt(slot), Prompt: "zz-gone: look around"})

		// Too late to run, so the rule skips it: the slot comes due and no run needs a reply.
		setNext(t, home, routine.ID, time.Now().Add(-13*time.Hour))
		res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, gone), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d, want 204", res.StatusCode)
		}
		setNext(t, home, live.ID, time.Now().Add(time.Second))
		timerEventAt(t, home, live.ID, 1, 15*time.Second)
		botRunsEnded(t, home, r.bot, 1)
		select {
		case <-r.exited:
			t.Fatal("reefd stopped when the bot was deleted")
		default:
		}
		if got := r.bots(t); len(got) != 1 {
			t.Errorf("bots %s, want 1 left", names(got))
		}
	})
}
