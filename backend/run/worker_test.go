package run

import (
	"context"
	"testing"

	"reefbot/engine"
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
			return wk.commit(ctx, c, "hello", engine.Result{Reply: "hi"}, prompt.Plan{}, store.Reads{}, toolset{})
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
