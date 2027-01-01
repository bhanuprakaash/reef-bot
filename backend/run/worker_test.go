package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/jobs"
	"reefbot/prompt"
	"reefbot/skills"
	"reefbot/store"
)

func TestFinish(t *testing.T) {
	t.Parallel()

	t.Run("chat.15 a run that finishes as Stop lands keeps the stop", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		b := newBot(wk, id)
		wk.bots = map[int64]*bot{id: b}
		if err := wk.store.AddMessage(t.Context(), id, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		c, err := wk.store.Claim(t.Context(), id, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		runCtx, stop := context.WithCancelCause(t.Context())
		defer stop(nil)
		b.started(c.RunID, true, stop)

		// The engine has finished cleanly, so finish commits; the Stop lands just before the commit.
		err = wk.finish(t.Context(), runCtx, b, c, nil, func(ctx context.Context) error {
			if err := wk.Stop(ctx, id, c.RunID); err != nil {
				t.Fatal(err)
			}
			return wk.commit(ctx, c, "hello", engine.Result{Reply: "hi"}, prompt.Plan{}, store.Reads{}, toolset{lands: &jobs.Landings{}})
		})
		if err != nil {
			t.Fatalf("finish = %v, want nil: the stop stands", err)
		}

		chat, err := wk.store.Chat(t.Context(), id, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(chat.Messages) != 1 || chat.Messages[0].Status != "failed" ||
			chat.Messages[0].Error != "stopped" || chat.OpenRun != 0 {
			t.Errorf("Chat = %+v, want the one message failed as stopped, no reply and no open run", chat)
		}
	})
}

func TestEnd_rateLimit(t *testing.T) {
	t.Parallel()
	wk, id := worker(t)
	if err := wk.store.AddMessage(t.Context(), id, "m1", "hello"); err != nil {
		t.Fatal(err)
	}
	c, err := wk.store.Claim(t.Context(), id, store.KindChat)
	if err != nil {
		t.Fatal(err)
	}
	limit := &engine.APIError{Kind: _rateLimit, ResetsAt: time.Now().Add(time.Hour), Message: "limit"}
	if err := wk.end(t.Context(), c, limit); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if release, err := wk.pool.acquire(ctx, true, nil); err == nil {
		release()
		t.Error("a timer run got an engine slot before the rate limit reset")
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timer run acquire = %v, want its ctx's deadline", err)
	}
	release, err := wk.pool.acquire(t.Context(), false, nil)
	if err != nil {
		t.Fatalf("a chat run waits out a rate limit: %v", err)
	}
	release()
}

func TestEnd_offlineWait(t *testing.T) {
	t.Parallel()
	t.Run("timers.71 the tries of an offline routine note its missing skill once, and it no longer waits for a limit", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		b := newBot(wk, id)
		wk.waits, wk.bots = []time.Duration{0}, map[int64]*bot{id: b}
		wk.skills = skills.New(t.TempDir(), wk.log)
		// The chat lists the notices since its oldest message.
		if err := wk.store.AddMessage(t.Context(), id, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		r, err := wk.store.CreateRoutine(t.Context(), id, store.NewRoutine{
			Name: "Standup", Schedule: "daily 09:00", Prompt: "Read.", Skills: []string{"gone"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		outcomes := []string{}
		for try := range 4 {
			c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want the fire", c, err)
			}
			if said, err := wk.said(t.Context(), b, c); err != nil || !strings.Contains(said, "which is gone or broken") {
				t.Errorf("the run is told %q, %v, want the missing skill", said, err)
			}
			if try == 0 {
				err = wk.store.Defer(t.Context(), c.RunID, store.Wait{Until: time.Now(), Reason: _rateLimit})
			} else {
				err = wk.end(t.Context(), c, &engine.APIError{Kind: "server_error",
					Message: "API Error: Unable to connect to API (FailedToOpenSocket)"})
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := wk.store.Routine(t.Context(), id, "Standup")
			if err != nil {
				t.Fatal(err)
			}
			outcomes = append(outcomes, got.LastOutcome)
		}
		if want := []string{"waiting", "", "", ""}; !slices.Equal(outcomes, want) {
			t.Errorf("last outcomes %q after a limit and three offline tries, want %q", outcomes, want)
		}
		chat, err := wk.store.Chat(t.Context(), id, 10)
		if err != nil || len(chat.Notices) != 2 {
			t.Errorf("notices %+v, %v, want one from the limited try and one from the offline ones", chat.Notices, err)
		}
	})
}

func TestEnd_noInternet(t *testing.T) {
	t.Parallel()
	// claude 2.1's own words; of those it waits on, the ones with no E code were only read in its binary.
	const asleep = "API Error: Connection lost while your computer was asleep"
	for _, tt := range []struct {
		message  string
		followup bool
		late     time.Duration // how long ago the fire was due
		offline  bool
	}{
		{message: "API Error: Connection refused — a firewall or proxy may be blocking it (ECONNREFUSED)", offline: true},
		{message: "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)", offline: true},
		{message: "API Error: Can't reach the API server — check your internet or DNS (EAI_AGAIN)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (ENETUNREACH)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (ENETDOWN)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (EHOSTUNREACH)", offline: true},
		{message: "API Error: No internet route — check your connection or VPN (EHOSTDOWN)", offline: true},
		{message: "API Error: Unable to connect to API (FailedToOpenSocket)", offline: true},
		{message: "API Error: Unable to connect to API. Check your internet connection", offline: true},
		{message: asleep, followup: true, late: 72 * time.Hour, offline: true},
		{message: asleep, late: 13 * time.Hour},
		{message: "API Error: Connection dropped (ECONNRESET). Check the gateway set in ANTHROPIC_BASE_URL, then try again."},
		{message: "API Error: 500 status code (no body). This is a server-side issue, usually temporary — try again in a moment."},
		{message: "API Error: 503 Check your internet connection and retry. This is a server-side issue, usually temporary — try again in a moment."},
		{message: "Request timed out. If the API is slow to answer, or a proxy or gateway holds responses, set API_TIMEOUT_MS above 8000."},
		{message: "Request timed out. Check your internet connection and proxy settings"},
	} {
		kind := api.TimerRoutine
		if tt.followup {
			kind = api.TimerFollowup
		}
		t.Run("timers.70 "+kind+" "+tt.message, func(t *testing.T) {
			t.Parallel()
			wk, id := worker(t)
			wk.waits = []time.Duration{0}
			r, err := wk.store.CreateRoutine(t.Context(), id,
				store.NewRoutine{Name: "Standup", Schedule: "daily 09:00", Prompt: "Read."})
			if err != nil {
				t.Fatal(err)
			}
			if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now().Add(-tt.late)); err != nil {
				t.Fatal(err)
			}
			// One server-error wait, so a second server error ends the fire.
			for range 2 {
				c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
				if err != nil || c.RunID == 0 {
					t.Fatalf("Claim = %+v, %v, want the fire", c, err)
				}
				if tt.followup {
					c.Timer.Kind, c.Timer.Schedule = api.TimerFollowup, ""
				}
				if err := wk.end(t.Context(), c, &engine.APIError{Kind: "server_error", Message: tt.message}); err != nil {
					t.Fatal(err)
				}
			}
			c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
			if err != nil {
				t.Fatal(err)
			}
			if waits := c.RunID != 0 && c.Waits == 0; waits != tt.offline {
				t.Errorf("after two tries the fire waits with no server-error wait used: %t, want %t", waits, tt.offline)
			}
			if tt.offline {
				return
			}
			chat, err := wk.store.Chat(t.Context(), id, 10)
			if err != nil {
				t.Fatal(err)
			}
			want := "Couldn't run: Claude's servers kept failing; it runs again at its next time."
			if len(chat.Messages) != 1 || chat.Messages[0].Brief.Error != want {
				t.Errorf("messages %+v, want one brief saying %q", chat.Messages, want)
			}
		})
	}
}
