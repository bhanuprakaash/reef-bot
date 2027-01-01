package e2e

import (
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

func TestLimits(t *testing.T) {
	t.Parallel()
	// claude reports a reset time only to a subscription login.
	env := append(_retryEnv, "ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")
	const reset = 120 * time.Hour
	// ran is how many runs of the bot's timers Claude answered.
	ran := func(t *testing.T, home string, bot int64) int64 {
		return number(t, home, `SELECT count(*) FROM runs WHERE kind = 'timer' AND error IS NULL
			AND ended_at IS NOT NULL AND bot_id = ?`, bot)
	}
	held := func(t *testing.T, home string, bot int64) {
		t.Helper()
		time.Sleep(12 * time.Second) // longer than the loop's look at the clock
		if n := ran(t, home, bot); n != 0 {
			t.Fatalf("%d timer runs while the limit holds them, want 0", n)
		}
	}
	// hit waits until a timer run hit the limit and went back to wait for its reset.
	hit := func(t *testing.T, home string) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); number(t, home,
			"SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL AND not_before IS NOT NULL") == 0; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no timer run hit the limit")
			}
		}
	}
	runs := func(t *testing.T, home string, bot int64) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ran(t, home, bot) == 0; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the timer run is still held")
			}
		}
	}

	t.Run("timers.77 a limit on one model holds only its bots' timer runs, until Claude answers on it", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake, env...)
		scout := r.as(r.create(t, "Scout"))
		r.patch(t, r.bot, `{"model":"opus"}`)
		feed := r.watch(t)
		fake.Queue(rateLimited(reset), fakeapi.Reply{Text: "Call mum."})
		r.send(t, "m1", "hello")
		feed.until(t, "the message waits for the reset", waiting)

		addFollowup(t, home, scout.bot, "call-mum", "Remind Sam to call mum.", time.Now())
		runs(t, home, scout.bot)
		addFollowup(t, home, r.bot, "tea", "Remind Sam of tea.", time.Now())
		held(t, home, r.bot)

		fake.Queue(fakeapi.Reply{Text: "Hi."}, fakeapi.Reply{Text: "Tea."})
		r.send(t, "m2", "and now?")
		runs(t, home, r.bot)
	})

	t.Run("timers.77 a routine that hit the limit itself runs again once Claude answers, also after a restart", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake, env...)
		fake.Queue(rateLimited(reset))
		addFollowup(t, home, r.bot, "tea", "Remind Sam of tea.", time.Now())
		hit(t, home)
		held(t, home, r.bot)
		r.quit(t)

		r = start(t, home, fake, env...)
		held(t, home, r.bot)
		fake.Queue(fakeapi.Reply{Text: "Hi."}, fakeapi.Reply{Text: "Tea."})
		r.send(t, "m1", "hello")
		runs(t, home, r.bot)
	})

	t.Run("timers.77 a bot moved to another model is no longer held", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake, env...)
		r.patch(t, r.bot, `{"model":"opus"}`)
		fake.Queue(rateLimited(reset))
		addFollowup(t, home, r.bot, "tea", "Remind Sam of tea.", time.Now())
		hit(t, home)
		held(t, home, r.bot)
		fake.Queue(fakeapi.Reply{Text: "Tea."})
		r.patch(t, r.bot, `{"model":"sonnet"}`)
		runs(t, home, r.bot)
	})
}
