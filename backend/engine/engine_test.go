package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/engine"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
	"reefbot/protocol"
)

func TestRun(t *testing.T) {
	t.Run("a scripted reply comes back through the engine and claude", func(t *testing.T) {
		t.Parallel()
		api := fakeapi.New(t)
		api.Queue(fakeapi.Reply{Text: "Hello from the fake."})

		res, err := engine.Run(context.Background(), config(t, api), engine.Spec{Prompt: "hi", Model: "sonnet"},
			func(engine.Update) {})
		if err != nil {
			t.Fatal(err)
		}
		if res.Reply != "Hello from the fake." {
			t.Fatalf("reply %q", res.Reply)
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

		ran := make(chan error, 1)
		go func() {
			_, err := engine.Run(ctx, cfg, engine.Spec{Prompt: "talk", Model: "sonnet"}, func(engine.Update) {})
			ran <- err
		}()
		select {
		case <-api.Answering(1):
		case <-time.After(30 * time.Second):
			t.Fatal("the model call never began")
		}
		during := len(processes(t, cfg.Claude))
		stop(stopped)
		if err := <-ran; !errors.Is(err, stopped) {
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

// A tool's PostToolUse hook is answered before claude asks canUseTool for the next call, so a flag
// set by the hook is set before anything the tool returned can act. An error result gives
// PostToolUseFailure, not PostToolUse.
func TestRun_hooks(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	slack := fakeslack.New(t, api, fakeslack.Config{})
	for i, call := range []fakeapi.ToolUse{
		{Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"eng"}`},
		{Name: "mcp__slack__slack_read_thread", Input: `{"channel_id":"nowhere","message_ts":"1796115600.000100"}`},
		{Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"releases"}`},
	} {
		call.ID = fmt.Sprintf("toolu_%d", i)
		api.Queue(fakeapi.Reply{Tool: &call})
	}
	api.Queue(fakeapi.Reply{Text: "Read."})

	var seen []string
	_, err := engine.Run(context.Background(), config(t, api), engine.Spec{
		Prompt: "read", Model: "sonnet",
		MCPServers: map[string]json.RawMessage{
			"slack": json.RawMessage(`{"type":"http","url":"` + slack.URL() + `","alwaysLoad":true}`),
		},
		Gate: func(p protocol.CanUseToolParams) protocol.CanUseToolResult {
			seen = append(seen, "can "+p.ToolName)
			return protocol.CanUseToolResult{Behavior: "allow"}
		},
		Hooks: []protocol.HookMatcher{{Event: "PostToolUse", Matcher: "^mcp__slack__"}},
		Hook: func(p protocol.HookParams) protocol.HookResult {
			var in struct {
				Tool string `json:"tool_name"`
			}
			_ = json.Unmarshal(p.Input, &in)
			seen = append(seen, p.Event+" "+in.Tool)
			return protocol.HookResult{}
		},
	}, func(engine.Update) {})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"can mcp__slack__slack_read_channel",
		"PostToolUse mcp__slack__slack_read_channel",
		"can mcp__slack__slack_read_thread", // an error result: no PostToolUse
		"can mcp__slack__slack_read_channel",
		"PostToolUse mcp__slack__slack_read_channel",
	}
	if !slices.Equal(seen, want) {
		t.Fatalf("saw\n%s\nwant\n%s", strings.Join(seen, "\n"), strings.Join(want, "\n"))
	}
}

// Connectors asks claude for the owner's MCP servers, spending no tokens: the fake API has nothing
// queued, so a model call would fail the test.
func TestConnectors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		give fakeslack.Config
		want string
	}{
		{"a connector that answers is connected", fakeslack.Config{}, "connected"},
		{"a connector whose sign-in expired needs auth", fakeslack.Config{NeedsAuth: true}, "needs-auth"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			slack := fakeslack.New(t, api, c.give)

			got, err := engine.Connectors(context.Background(), config(t, api))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Name != fakeslack.Name || got[0].Status != c.want ||
				!strings.Contains(string(got[0].Config), slack.URL()) {
				t.Fatalf("connectors %+v", got)
			}
		})
	}
}

// A probe leaves no claude behind. The check finds claude while the probe runs, so its silence
// after means something.
func TestConnectors_leavesNothing(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeslack.New(t, api, fakeslack.Config{})
	cfg := config(t, api)

	probed := make(chan error, 1)
	go func() {
		_, err := engine.Connectors(context.Background(), cfg)
		probed <- err
	}()
	for len(processes(t, cfg.Claude)) == 0 {
		select {
		case err := <-probed:
			t.Fatalf("the probe ended (%v) before the check found its claude", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := <-probed; err != nil {
		t.Fatal(err)
	}
	if left := processes(t, cfg.Claude); len(left) != 0 {
		t.Fatalf("claude left after the probe: %q", left)
	}
}

// The Stop ladder's later steps, with stand-in engines that ignore interrupt. Each starts a child
// in its group, its output not shared, as the SDK starts claude; the ladder must take it too.
func TestRun_ladder(t *testing.T) {
	for _, c := range []struct {
		name     string
		wait     string // the stand-in's last line: what it does after starting its child
		min, max time.Duration
	}{
		{"an engine that ignores interrupt ends when stdin closes", "cat >/dev/null", 5 * time.Second, 6500 * time.Millisecond},
		{"an engine that ignores stdin closing is killed with its group", "wait", 7 * time.Second, 9 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			child := filepath.Join(dir, "child")
			// A script, not a link to sleep: a multi-call coreutils (Ubuntu's) refuses to run as "child".
			if err := os.WriteFile(child, []byte("#!/bin/sh\nsleep \"$@\"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "engine")
			script := "#!/bin/sh\ntrap '' INT TERM HUP\n" + child + " 3600 >/dev/null &\n" + c.wait + "\n"
			if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			stopped := errors.New("stopped")
			ctx, stop := context.WithCancelCause(context.Background())
			stop(stopped)

			began := time.Now()
			_, err := engine.Run(ctx, engine.Config{Path: path, Stderr: testWriter{t}}, engine.Spec{}, func(engine.Update) {})
			took := time.Since(began)
			if !errors.Is(err, stopped) {
				t.Fatalf("err %v, want stopped", err)
			}
			if took < c.min || took > c.max {
				t.Fatalf("took %s, want %s to %s", took, c.min, c.max)
			}
			if left := processes(t, child); len(left) != 0 {
				t.Fatalf("left: %q", left)
			}
		})
	}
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
