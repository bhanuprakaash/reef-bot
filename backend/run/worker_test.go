package run

import (
	"context"
	"errors"
	"testing"
	"time"

	"reefbot/engine"
	"reefbot/jobs"
	"reefbot/prompt"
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

func TestEnd_noInternet(t *testing.T) {
	t.Parallel()
	// claude 2.1's own words; the three without an E code are only read in its binary, never triggered.
	for _, tt := range []struct {
		message string
		offline bool
	}{
		{"API Error: Connection refused — a firewall or proxy may be blocking it (ECONNREFUSED)", true},
		{"API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)", true},
		{"API Error: Can't reach the API server — check your internet or DNS (EAI_AGAIN)", true},
		{"API Error: No internet route — check your connection or VPN (ENETUNREACH)", true},
		{"API Error: No internet route — check your connection or VPN (ENETDOWN)", true},
		{"API Error: No internet route — check your connection or VPN (EHOSTUNREACH)", true},
		{"API Error: No internet route — check your connection or VPN (EHOSTDOWN)", true},
		{"API Error: Unable to connect to API (FailedToOpenSocket)", true},
		{"API Error: Unable to connect to API. Check your internet connection", true},
		{"API Error: Connection lost while your computer was asleep", true},
		{"API Error: Connection dropped (ECONNRESET). Check the gateway set in ANTHROPIC_BASE_URL, then try again.", false},
		{"API Error: 500 status code (no body). This is a server-side issue, usually temporary — try again in a moment.", false},
		{"Request timed out. If the API is slow to answer, or a proxy or gateway holds responses, set API_TIMEOUT_MS above 8000.", false},
	} {
		t.Run("timers.70 "+tt.message, func(t *testing.T) {
			t.Parallel()
			wk, id := worker(t)
			wk.waits = []time.Duration{0}
			r, err := wk.store.CreateRoutine(t.Context(), id,
				store.NewRoutine{Name: "Standup", Schedule: "daily 09:00", Prompt: "Read."})
			if err != nil {
				t.Fatal(err)
			}
			if err := wk.store.RunNow(t.Context(), id, r.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
			// One server-error wait, so a second server error ends the fire.
			for range 2 {
				c, err := wk.store.Claim(t.Context(), id, store.KindTimer)
				if err != nil || c.RunID == 0 {
					t.Fatalf("Claim = %+v, %v, want the fire", c, err)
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
		})
	}
}
