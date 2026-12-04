package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// retryEnv makes claude give up on the first API error, so reefd's waits are the only retries, and
// shortens them to 100 ms, 200 ms and 300 ms.
var retryEnv = []string{"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=100ms,200ms,300ms"}

func TestRetries(t *testing.T) {
	t.Parallel()

	t.Run("chat.23 a rate-limited run waits until the reset, isn't counted as a try, and runs again", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		// claude reports a reset time only to a subscription login, so this one has a token and no key.
		r := start(t, t.TempDir(), fake, append(retryEnv,
			"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		feed := r.watch(t)
		// The reset is in whole seconds; 2 s ahead leaves at least 1 s after rounding down.
		reset := time.Now().Add(2 * time.Second).Unix()
		// The limit takes no try, so the three server errors after it still leave a try for the reply.
		fake.Queue(
			fakeapi.Reply{Status: http.StatusTooManyRequests, Header: map[string]string{
				"anthropic-ratelimit-unified-status": "rejected",
				"anthropic-ratelimit-unified-reset":  fmt.Sprint(reset),
			}},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Text: "Back."},
		)

		r.send(t, "m1", "hello")
		waiting := feed.until(t, "the message waits for the reset", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].RetryAt != 0
		})
		if m := waiting.Messages[0]; m.Status != api.StatusPending || m.RetryAt != reset*1000 {
			t.Fatalf("waiting message %+v, want pending until %d", m, reset*1000)
		}
		got := feed.until(t, "the run commits", committed(2))
		if time.Now().Before(time.Unix(reset, 0)) {
			t.Errorf("committed at %s, before the reset at %s", time.Now(), time.Unix(reset, 0))
		}
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
		if p := fake.Prompts(); len(p) != 5 {
			t.Fatalf("%d model calls, want 5", len(p))
		}
	})

	t.Run("chat.24 a server error runs again after each wait", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: 529},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Text: "Back."},
		)
		r := start(t, t.TempDir(), fake, retryEnv...)
		feed := r.watch(t)

		r.send(t, "m1", "hello")
		got := feed.until(t, "the run commits", committed(2))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
	})

	t.Run("chat.24 a server error after the last wait fails with one line", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Status: http.StatusInternalServerError},
		)
		r := start(t, t.TempDir(), fake, retryEnv...)
		feed := r.watch(t)

		r.send(t, "m1", "hello")
		got := feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		assertMessages(t, got.Messages, []api.Message{{
			ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusFailed,
			Error: "Claude's servers kept failing; try again later.",
		}})
	})
}
