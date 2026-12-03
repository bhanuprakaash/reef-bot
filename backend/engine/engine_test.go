package engine_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"reefbot/engine"
	"reefbot/internal/fakeapi"
)

func TestRun(t *testing.T) {
	t.Run("a scripted reply comes back through the engine and claude", func(t *testing.T) {
		t.Parallel()
		api := fakeapi.New(t)
		api.Queue(fakeapi.Reply{Text: "Hello from the fake."})

		var streamed string
		res, err := engine.Run(context.Background(), config(t, api), engine.Spec{Prompt: "hi", Model: "sonnet"},
			func(u engine.Update) { streamed += u.Text })
		if err != nil {
			t.Fatal(err)
		}
		if res.Reply != "Hello from the fake." || streamed != "Hello from the fake." {
			t.Fatalf("reply %q, streamed %q", res.Reply, streamed)
		}
		if got := api.Prompts(); len(got) != 1 || got[0] != "hi" {
			t.Fatalf("prompts %q", got)
		}
	})

	t.Run("stop leaves no claude behind", func(t *testing.T) {
		t.Parallel()
		api := fakeapi.New(t)
		api.Queue(fakeapi.Reply{Text: "This goes on and on", Pause: make(chan struct{})})
		cfg := config(t, api)
		stopped := errors.New("stopped")
		ctx, stop := context.WithCancelCause(context.Background())

		var during int
		_, err := engine.Run(ctx, cfg, engine.Spec{Prompt: "talk", Model: "sonnet"}, func(engine.Update) {
			if during == 0 {
				during = len(processes(t, cfg.Claude))
			}
			stop(stopped)
		})
		if !errors.Is(err, stopped) {
			t.Fatalf("err %v, want stopped", err)
		}
		if during == 0 {
			t.Fatal("found no claude while the reply streamed, so the check below proves nothing")
		}
		if left := processes(t, cfg.Claude); len(left) != 0 {
			t.Fatalf("claude left after Stop: %q", left)
		}
	})

	t.Run("an API error fails the run with its message", func(t *testing.T) {
		t.Parallel()
		api := fakeapi.New(t)
		api.Queue(fakeapi.Reply{Status: 403})

		_, err := engine.Run(context.Background(), config(t, api), engine.Spec{Prompt: "hi", Model: "sonnet"},
			func(engine.Update) {})
		if err == nil || !strings.Contains(err.Error(), "fakeapi: scripted status 403") {
			t.Fatalf("err %v, want the API's message", err)
		}
	})
}

// config fails the test, never skips it, when the engine binary or claude is missing. claude is
// reached through a symlink in a temp dir, so its command line names this test alone.
func config(t *testing.T, api *fakeapi.Server) engine.Config {
	t.Helper()
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal("claude is not on PATH")
	}
	path := os.Getenv("REEF_ENGINE") // the Makefile points it at engine/dist/reef-engine
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("REEF_ENGINE %q: %v (run make test)", path, err)
	}
	link := filepath.Join(t.TempDir(), "claude")
	if err := os.Symlink(claude, link); err != nil {
		t.Fatal(err)
	}
	return engine.Config{
		Path:   path,
		Claude: link,
		Dir:    t.TempDir(),
		Env:    append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}, api.Env()...),
		Stderr: testWriter{t},
	}
}

// processes lists the running processes whose command line contains s.
func processes(t *testing.T, s string) []string {
	t.Helper()
	out, err := exec.Command("pgrep", "-fl", s).Output()
	if err != nil && len(out) != 0 {
		t.Fatal(err)
	}
	return strings.Fields(strings.TrimSpace(string(out)))
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) { w.t.Log(string(p)); return len(p), nil }
