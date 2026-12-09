package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// _retryEnv makes claude give up on the first API error, so reefd's waits are the only retries, and
// shortens them to _retryWaits.
var (
	_retryEnv   = []string{"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=300ms,600ms,900ms"}
	_retryWaits = []time.Duration{300 * time.Millisecond, 600 * time.Millisecond, 900 * time.Millisecond}
)

func TestRetries(t *testing.T) {
	t.Parallel()

	t.Run("chat.23 a rate-limited run waits until the reset, isn't counted as a try, and runs again", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		// claude reports a reset time only to a subscription login, so this one has a token and no key.
		r := start(t, t.TempDir(), fake, append(_retryEnv,
			"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		feed := r.watch(t)
		// The reset must still be ahead when reefd reads it, after claude starts and calls the model:
		// over 2.5 s under load. Whole seconds; 10 s ahead leaves at least 9 s after rounding down.
		reset := time.Now().Add(10 * time.Second).Unix()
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

	t.Run("chat.23 a 429 with no reset, or a reset already past, waits 60 s", func(t *testing.T) {
		t.Parallel()
		past := time.Now().Add(-time.Minute).Unix()
		for _, tt := range []struct {
			name   string
			header map[string]string
		}{
			{"no reset", nil},
			{"past reset", map[string]string{
				"anthropic-ratelimit-unified-status": "rejected",
				"anthropic-ratelimit-unified-reset":  fmt.Sprint(past),
			}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				fake := fakeapi.New(t)
				r := start(t, t.TempDir(), fake, append(_retryEnv,
					"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
				feed := r.watch(t)
				fake.Queue(fakeapi.Reply{Status: http.StatusTooManyRequests, Header: tt.header})

				sent := time.Now()
				r.send(t, "m1", "hello")
				waiting := feed.until(t, "the message waits", func(s api.Snapshot) bool {
					return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].RetryAt != 0
				})
				seen := time.Now()
				m := waiting.Messages[0]
				if m.Status != api.StatusPending || m.RetryAt < sent.Add(time.Minute).UnixMilli() ||
					m.RetryAt > seen.Add(time.Minute).UnixMilli() {
					t.Fatalf("waiting message %+v, want pending until between %d and %d", m,
						sent.Add(time.Minute).UnixMilli(), seen.Add(time.Minute).UnixMilli())
				}
			})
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
		r := start(t, t.TempDir(), fake, _retryEnv...)
		feed := r.watch(t)

		r.send(t, "m1", "hello")
		got := feed.until(t, "the run commits", committed(2))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Back."},
		})
		times := fake.RequestTimes()
		if len(times) != 4 {
			t.Fatalf("%d model calls, want 4", len(times))
		}
		for i, wait := range _retryWaits {
			if gap := times[i+1].Sub(times[i]); gap < wait {
				t.Errorf("call %d came %s after call %d, want at least %s", i+2, gap, i+1, wait)
			}
		}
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
		r := start(t, t.TempDir(), fake, _retryEnv...)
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
