// Package e2e runs the real reefd, engine and claude against a fake Anthropic API, over HTTP and SSE.
// Test names claim behaviour ids from run/behaviours.md and store/behaviours.md.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// TestMain builds reefd and fails, never skips, when claude or the engine binary is missing.
// REEF_ENGINE defaults to the binary make builds, so go test ./e2e works without make. reefd is
// built to one path in the checkout, so a killed run leaves no copy behind. REEF_REEFD names one to
// test instead of building it: make e2e-app gives the one inside the Mac app.
func TestMain(m *testing.M) {
	if _, err := exec.LookPath("claude"); err != nil {
		fmt.Println("e2e: claude is not on PATH")
		os.Exit(1)
	}
	if os.Getenv("REEF_ENGINE") == "" {
		engine, err := filepath.Abs("../../engine/dist/reef-engine")
		if err != nil {
			fmt.Println("e2e:", err)
			os.Exit(1)
		}
		_ = os.Setenv("REEF_ENGINE", engine)
	}
	if _, err := os.Stat(os.Getenv("REEF_ENGINE")); err != nil {
		fmt.Println("e2e: REEF_ENGINE:", err, "(run make test)")
		os.Exit(1)
	}
	if err := fakeslack.ForgetLeftovers(); err != nil {
		fmt.Println("e2e:", err)
		os.Exit(1)
	}
	if _reefd = os.Getenv("REEF_REEFD"); _reefd != "" {
		os.Exit(m.Run())
	}
	var err error
	if _reefd, err = filepath.Abs("../../.dev/test/reefd"); err != nil {
		fmt.Println("e2e:", err)
		os.Exit(1)
	}
	out, err := exec.Command("go", "build", "-o", _reefd, "reefbot/cmd/reefd").CombinedOutput()
	if err != nil {
		fmt.Printf("e2e: build reefd: %v\n%s", err, out)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestStartUp(t *testing.T) {
	t.Parallel()

	t.Run("chat.1 the ready line is the first output once reefd serves", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		if !regexp.MustCompile(`^\{"ready":true,"port":[0-9]+\}$`).MatchString(r.ready) {
			t.Fatalf("first line %q", r.ready)
		}
		if res := r.get(t, "/api/bots"); res.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/bots after ready: %d", res.StatusCode)
		}
	})

	t.Run("chat.2 the right token becomes an HttpOnly cookie that works alone", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		res := request(t, noRedirect(nil), http.MethodGet, r.url+"/?token="+r.token, "")
		if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/" {
			t.Fatalf("status %d, location %q", res.StatusCode, res.Header.Get("Location"))
		}
		cookies := res.Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Value != r.token {
			t.Fatalf("cookies %+v", cookies)
		}
		req, _ := http.NewRequest(http.MethodGet, r.url+"/api/bots", nil)
		req.AddCookie(cookies[0])
		if res := do(t, http.DefaultClient, req); res.StatusCode != http.StatusOK {
			t.Fatalf("/api with the cookie alone: %d", res.StatusCode)
		}
	})

	t.Run("chat.3 a wrong token or no cookie gets 401 and no cookie", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		for _, path := range []string{"/?token=wrong", "/?token=", "/api/bots"} {
			res := request(t, noRedirect(nil), http.MethodGet, r.url+path, "")
			if res.StatusCode != http.StatusUnauthorized || len(res.Cookies()) != 0 {
				t.Errorf("%s: status %d, cookies %v", path, res.StatusCode, res.Cookies())
			}
		}
		req, _ := http.NewRequest(http.MethodGet, r.url+"/api/bots", nil)
		req.AddCookie(&http.Cookie{Name: "reef_session", Value: "wrong"})
		if res := do(t, http.DefaultClient, req); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("wrong cookie: %d", res.StatusCode)
		}
	})

	t.Run("chat.4 reefd exits when its stdin closes", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		_ = r.stdin.Close()
		if err := r.wait(10 * time.Second); err != nil {
			t.Fatalf("exit: %v", err)
		}
	})

	t.Run("home.1 a second reefd on the same home exits with a clear error", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		start(t, home, fakeapi.New(t))
		var stderr bytes.Buffer
		cmd := exec.Command(_reefd, "--home", home)
		cmd.Env = append(os.Environ(), "REEF_TOKEN=x")
		cmd.Stderr = &stderr
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() == 0 {
			t.Fatalf("second reefd: %v", err)
		}
		if !strings.Contains(stderr.String(), "another reefd is using this home") {
			t.Fatalf("stderr %q", stderr.String())
		}
	})

	t.Run("home.8 reefd refuses a database newer than it knows, before any backup or write", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		_ = r.stdin.Close()
		if err := r.wait(10 * time.Second); err != nil {
			t.Fatalf("exit: %v", err)
		}
		db := openDB(t, home)
		var known int
		if err := db.QueryRow("PRAGMA user_version").Scan(&known); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", known+1)); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		before, err := os.ReadFile(filepath.Join(home, "reef.db"))
		if err != nil {
			t.Fatal(err)
		}

		var stderr bytes.Buffer
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, _reefd, "--home", home)
		cmd.Env = append(os.Environ(), "REEF_TOKEN=x")
		cmd.Stderr = &stderr
		// reefd quits when its stdin closes; the app holds it open, so the test does too.
		if _, err := cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		err = cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() == 0 {
			t.Fatalf("reefd on a newer database: %v", err)
		}
		line := fmt.Sprintf("the database is version %d but this reefd knows up to %d; install a newer Reef", known+1, known)
		if got, want := stderr.String(), "reefd: open "+home+": "+line+"\n"; got != want {
			t.Errorf("stderr %q, want %q", got, want)
		}
		logged, err := os.ReadFile(filepath.Join(home, "logs", "reefd.log"))
		if err != nil || !strings.Contains(string(logged), line) {
			t.Errorf("reefd.log %q, %v, want it to contain %q", logged, err, line)
		}
		after, err := os.ReadFile(filepath.Join(home, "reef.db"))
		if err != nil || !bytes.Equal(before, after) {
			t.Errorf("reef.db changed: %d bytes before, %d after, %v", len(before), len(after), err)
		}
	})

	t.Run("a full reefd.log at start is rotated and reefd keeps logging to a new one", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		logs := filepath.Join(home, "logs")
		old := "old log line\n" + strings.Repeat("x", 10<<20-len("old log line\n")-1)
		writeFile(t, filepath.Join(logs, "reefd.log"), old)
		writeFile(t, filepath.Join(logs, "reefd.log.1"), "was .1")
		writeFile(t, filepath.Join(logs, "reefd.log.2"), "was .2")
		writeFile(t, filepath.Join(logs, "reefd.log.3"), "was .3")
		r := start(t, home, fakeapi.New(t))

		r.quit(t)

		live := readFile(t, filepath.Join(logs, "reefd.log"))
		for _, want := range []string{"msg=ready", "msg=stopped"} {
			if !strings.Contains(live, want) {
				t.Errorf("reefd.log %.200q, want it to contain %q", live, want)
			}
		}
		for n, want := range map[string]string{"1": old, "2": "was .1", "3": "was .2"} {
			if got := readFile(t, filepath.Join(logs, "reefd.log."+n)); got != want {
				t.Errorf("reefd.log.%s is %d bytes starting %.20q, want %d bytes starting %.20q", n, len(got), got, len(want), want)
			}
		}
		if _, err := os.Stat(filepath.Join(logs, "reefd.log.4")); !os.IsNotExist(err) {
			t.Errorf("reefd.log.4: %v, want it absent", err)
		}
	})

	t.Run("home.5 a fresh home lists one seeded bot", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		var bots []api.Bot
		decode(t, r.get(t, "/api/bots"), &bots)
		if len(bots) != 1 || bots[0].Name != "Reef" {
			t.Fatalf("bots %+v", bots)
		}
	})
}

func TestMessage(t *testing.T) {
	t.Parallel()

	t.Run("chat.5 a sent message is stored and shows before its run starts", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "Busy.", Pause: release}, fakeapi.Reply{Text: "Noted."})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "first")
		answering(t, fake, 1) // holds m2's run back

		r.send(t, "m2", "remember the milk")
		got := feed.until(t, "the message shows", func(s api.Snapshot) bool { return len(s.Messages) == 2 })
		if m := got.Messages[1]; m.ID != "m2" || m.Text != "remember the milk" || m.Status != api.StatusPending {
			t.Fatalf("message %+v, want m2 pending", m)
		}
		close(release)
		feed.until(t, "both runs commit", committed(4))
	})

	t.Run("chat.6 the same message id twice is one message and one run", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Once."})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)

		r.send(t, "m1", "hello")
		r.send(t, "m1", "hello")
		got := feed.until(t, "the run commits", committed(2))
		want := []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Once."},
		}
		assertMessages(t, got.Messages, want)
		if p := fake.Prompts(); len(p) != 1 {
			t.Fatalf("prompts %q", p)
		}
	})

	t.Run("chat.7 no text, no id or a body that isn't JSON is a 400 and stores nothing", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		url := fmt.Sprintf("%s/api/bots/%d/messages", r.url, r.bot)
		for _, body := range []string{`{"id":"m1","text":""}`, `{"id":"m1","text":"   "}`, `{"id":"","text":"hi"}`, `not json`} {
			if res := request(t, r.client, http.MethodPost, url, body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: %d", body, res.StatusCode)
			}
		}
		if got := r.watch(t).until(t, "the first snapshot", first); len(got.Messages) != 0 {
			t.Fatalf("messages %+v", got.Messages)
		}
	})

	t.Run("chat.28 while a run works only its status shows, then the whole reply once", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(
			fakeapi.Reply{Text: "Let me look in memory first.", Tool: &fakeapi.ToolUse{
				ID: "toolu_1", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}},
			fakeapi.Reply{Text: "Morning. Nothing urgent today.", Pause: release},
		)
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t) // before sending, so no frame is missed; it fails on any frame but a snapshot

		r.send(t, "m1", "anything urgent?")
		answering(t, fake, 2) // held after the first part of the final reply
		during := feed.until(t, "the status shows", func(s api.Snapshot) bool {
			return s.Running != nil && s.Running.Status != ""
		})
		assertMessages(t, during.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "anything urgent?", Status: api.StatusRunning},
		})
		close(release)
		got := feed.until(t, "the reply is committed", committed(2))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "anything urgent?", Status: api.StatusDone},
			{From: api.FromBot, Text: "Morning. Nothing urgent today."},
		})
	})

	t.Run("chat.84 a run that ends on a memory save replies with the text it wrote beside that save when its own reply is empty or only a save acknowledgement, and with both when the reply says more", func(t *testing.T) {
		t.Parallel()
		saved := fakeapi.Reply{Text: "Booked for 5.", Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__remember",
			Input: `{"file":"notes.md","line":"Dinner is at 5"}`}}
		edited := fakeapi.Reply{Text: "Booked for 5.", Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__memory__edit_memory",
			Input: `{"file":"notes.md","old":"Dinner is at 5","new":"Dinner is at 6"}`}}
		first := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__remember",
			Input: `{"file":"notes.md","line":"Dinner is at 5"}`}}
		read := fakeapi.Reply{Text: "Let me look.", Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__read_memory",
			Input: `{"file":"notes.md"}`}}
		// claude asks once more after a reply with no visible output, so a run ends empty on the second.
		none := fakeapi.Reply{}
		sentSaved := fakeapi.Reply{Text: "I've sent it to Ravi and noted the time.", Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__remember",
			Input: `{"file":"notes.md","line":"Dinner is at 5"}`}}
		longSaved := fakeapi.Reply{Text: "I've sent it to Ravi and noted the time, so you can stop worrying.", Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__remember",
			Input: `{"file":"notes.md","line":"Dinner is at 5"}`}}
		for _, c := range []struct {
			name    string
			replies []fakeapi.Reply
			want    string
		}{
			{"remember", []fakeapi.Reply{saved, none, none}, "Booked for 5."},
			{"edit_memory", []fakeapi.Reply{first, edited, none, none}, "Booked for 5."},
			{"a save acknowledgement of its own gives way to the text beside the save", []fakeapi.Reply{saved, {Text: "I've noted it."}}, "Booked for 5."},
			{"an acknowledgement that names the notes gives way too", []fakeapi.Reply{saved, {Text: "I've added that to your notes."}}, "Booked for 5."},
			{"an acknowledgement that goes on to the answer keeps it", []fakeapi.Reply{saved, {Text: "I've noted it. The review is at 5 PM, not 4."}},
				"Booked for 5.\n\nI've noted it. The review is at 5 PM, not 4."},
			{"an answer that starts like an acknowledgement keeps it", []fakeapi.Reply{saved, {Text: "I put the wrong date in: it is the 9th."}},
				"Booked for 5.\n\nI put the wrong date in: it is the 9th."},
			{"a real one-sentence answer of its own wins", []fakeapi.Reply{sentSaved, {Text: "It hasn't gone out yet."}}, "It hasn't gone out yet."},
			{"a reply of several sentences shorter than the text beside the save wins", []fakeapi.Reply{longSaved, {Text: "Not yet. I'll tell you."}}, "Not yet. I'll tell you."},
			{"another tool is not a save", []fakeapi.Reply{read, none, none}, ""},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				fake := fakeapi.New(t)
				fake.Queue(c.replies...)
				r := start(t, t.TempDir(), fake)
				feed := r.watch(t)
				r.send(t, "m1", "dinner at 5")
				got := feed.until(t, "the run commits", committed(2))
				equal(t, "reply", got.Messages[1].Text, c.want)
			})
		}
	})

	t.Run("chat.75 a chat request asks for adaptive thinking", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Hi."})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "hello")
		feed.until(t, "the run commits", committed(2))

		var req struct {
			Thinking struct {
				Type string `json:"type"`
			} `json:"thinking"`
		}
		if err := json.Unmarshal(fake.Requests()[0], &req); err != nil {
			t.Fatal(err)
		}
		equal(t, "thinking type", req.Thinking.Type, "adaptive")
	})

	t.Run("chat.83 a run of 11 tool calls with no text gets nothing in the conversation but its tool results", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		for i := range 11 {
			fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i),
				Name: "mcp__memory__read_memory", Input: `{"file":"loops.md"}`}})
		}
		fake.Queue(fakeapi.Reply{Text: "Nothing is open."})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "what is open?")
		got := feed.until(t, "the run commits", committed(2))
		equal(t, "reply", got.Messages[1].Text, "Nothing is open.")

		var req struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(fake.Requests()[11], &req); err != nil {
			t.Fatal(err)
		}
		results, called := 0, false
		for _, m := range req.Messages {
			called = called || m.Role == "assistant"
			if !called {
				continue // the owner's message and what claude says of its environment
			}
			var blocks []struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(m.Content, &blocks); err != nil {
				t.Fatalf("a %s message is text: %s", m.Role, m.Content)
			}
			for _, b := range blocks {
				switch b.Type {
				case "tool_use":
				case "tool_result":
					results++
				default:
					t.Errorf("a %s message has a %s block: %s", m.Role, b.Type, m.Content)
				}
			}
		}
		if results != 11 {
			t.Errorf("%d tool results in the last request, want 11", results)
		}
	})

	t.Run("chat.30 each memory and progress tool call shows its sentence", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ tool, input, want string }{
			{"mcp__memory__read_memory", `{"file":"people.md"}`, "Checking your notes…"},
			{"mcp__memory__remember", `{"file":"people.md","line":"Tomas leads infra"}`, "Updating your notes…"},
			{"mcp__memory__edit_memory", `{"file":"people.md","old":"x","new":"y"}`, "Updating your notes…"},
			{"mcp__memory__search_chat", `{"query":"plumber"}`, "Looking through earlier chats…"},
			{"mcp__progress__read_progress", `{"id":"p1"}`, "Opening a saved draft…"},
			{"mcp__progress__save_progress", `{"about":"a draft","text":"Hi"}`, "Saving a draft…"},
			{"mcp__progress__drop_progress", `{"id":"p1"}`, "Removing a draft…"},
		} {
			t.Run(c.tool, func(t *testing.T) {
				t.Parallel()
				fake := fakeapi.New(t)
				release := make(chan struct{})
				fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: c.tool, Input: c.input}},
					fakeapi.Reply{Text: "Done.", Pause: release})
				r := start(t, t.TempDir(), fake)
				feed := r.watch(t)
				r.send(t, "m1", "go")
				answering(t, fake, 2)
				if got := feed.until(t, "the status shows", func(s api.Snapshot) bool {
					return s.Running != nil && s.Running.Status != ""
				}).Running.Status; got != c.want {
					t.Errorf("status %q, want %q", got, c.want)
				}
				close(release)
				feed.until(t, "the run commits", committed(2))
			})
		}
	})

	t.Run("chat.9 the chat shows the run while it works and not after", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "Done.", Pause: release})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)

		r.send(t, "m1", "go")
		during := feed.until(t, "the run shows", func(s api.Snapshot) bool { return s.Running != nil })
		if len(during.Messages) != 1 || during.Messages[0].Status != api.StatusRunning {
			t.Fatalf("during %+v", during)
		}
		close(release)
		after := feed.until(t, "the run ends", committed(2))
		if after.Running != nil {
			t.Fatalf("after %+v", after.Running)
		}
	})

	t.Run("chat.10 messages sent during a run go together in the next run", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "First.", Pause: release}, fakeapi.Reply{Text: "Both."})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)

		r.send(t, "m1", "one")
		answering(t, fake, 1)
		r.send(t, "m2", "two")
		r.send(t, "m3", "three")
		waiting := feed.until(t, "both wait", func(s api.Snapshot) bool { return len(s.Messages) == 3 })
		if waiting.Messages[1].Status != api.StatusPending || waiting.Messages[2].Status != api.StatusPending {
			t.Fatalf("while the first run works: %+v", waiting.Messages)
		}
		close(release)
		got := feed.until(t, "both runs commit", committed(5))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "one", Status: api.StatusDone},
			{From: api.FromBot, Text: "First."},
			{ID: "m2", From: api.FromOwner, Text: "two", Status: api.StatusDone},
			{ID: "m3", From: api.FromOwner, Text: "three", Status: api.StatusDone},
			{From: api.FromBot, Text: "Both."},
		})
		if p := said(fake.Prompts()); len(p) != 2 || p[0] != "one" || p[1] != "two\n\nthree" {
			t.Fatalf("prompts %q", p)
		}
	})
}

func TestHistory(t *testing.T) {
	t.Parallel()

	t.Run("chat.11 the reply and the message's done state are written together", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Together."})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)

		r.send(t, "m1", "hi")
		feed.until(t, "every frame agrees, until the commit", func(s api.Snapshot) bool {
			done := len(s.Messages) > 0 && s.Messages[0].Status == api.StatusDone
			if done != (len(s.Messages) == 2) {
				t.Fatalf("done %v with messages %+v", done, s.Messages)
			}
			return done
		})
	})

	t.Run("chat.12 a new connection starts with the messages and replies so far", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Kept."})
		r := start(t, t.TempDir(), fake)
		r.send(t, "m1", "hi")
		r.watch(t).until(t, "the run commits", committed(2))

		got := r.watch(t).until(t, "the first snapshot", first)
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hi", Status: api.StatusDone},
			{From: api.FromBot, Text: "Kept."},
		})
	})

	t.Run("chat.13 history survives a restart", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Still here."})
		home := t.TempDir()
		r := start(t, home, fake)
		r.send(t, "m1", "hi")
		r.watch(t).until(t, "the run commits", committed(2))
		r.quit(t)

		got := start(t, home, fake).watch(t).until(t, "the first snapshot", first)
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hi", Status: api.StatusDone},
			{From: api.FromBot, Text: "Still here."},
		})
	})

	t.Run("chat.29 after a stopped run a reconnect shows its message failed, no run and no reply", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Half a thought that never ends", Pause: make(chan struct{})})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "think")
		answering(t, fake, 1)
		r.stop(t, feed.until(t, "the run shows", running).Running.RunID)
		feed.until(t, "the run fails", func(s api.Snapshot) bool { return s.Running == nil })

		got := r.watch(t).until(t, "the first snapshot", first)
		if got.Running != nil || len(got.Messages) != 1 || got.Messages[0].Status != api.StatusFailed {
			t.Fatalf("after reconnect %+v", got)
		}
	})

	t.Run("chat.43 a page of older messages comes with its notices, questions and ended cards", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		other := r.create(t, "Other")
		ids := seedChat(t, home, r.bot, 50)
		otherIDs := seedChat(t, home, other, 1)
		db := openDB(t, home)
		for _, q := range []string{
			`INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'remember', 'people.md', created_at + 500 FROM events WHERE source_id = 'm15'`,
			`INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'remember', 'loops.md', created_at + 500 FROM events WHERE source_id = 'm3'`,
			`INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
				SELECT bot_id, run_id, id, 'send', 'ended', 'Hi', 'done', created_at + 500,
				       strftime('%s', 'now') * 1000
				FROM events WHERE source_id = 'm15'`,
			`INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
				SELECT bot_id, run_id, id, 'send', 'waiting', 'Later', 'pending', created_at + 500, created_at + 500
				FROM events WHERE source_id = 'm15'`,
			`INSERT INTO questions (run_id, question, options, n, total, created_at)
				SELECT run_id, 'Which?', '["a","b"]', 1, 2, created_at + 500 FROM events WHERE source_id = 'm16'`,
		} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}

		if res := r.patch(t, r.bot, `{"timezone":"Asia/Kolkata"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("set the zone: %d", res.StatusCode)
		}
		res, err := db.Exec(`INSERT INTO runs (bot_id, kind, started_at, ended_at)
			SELECT bot_id, 'timer', created_at + 900, created_at + 950 FROM events WHERE source_id = 'm5'`)
		if err != nil {
			t.Fatal(err)
		}
		run, _ := res.LastInsertId()
		brief := fmt.Sprintf("r%d", run)
		if _, err := db.Exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, label, brief, created_at, seq)
			SELECT bot_id, ?, '', 'Nothing new.', '{}', 'Standup', ?, created_at + 950, id + 0.5
			FROM events WHERE source_id = 'm5'`, run,
			`{"timer":1,"kind":"routine","due":"2026-12-01T09:00:00Z","fired":"2026-12-01T10:30:00Z","failed":[],"half":[]}`); err != nil {
			t.Fatal(err)
		}

		snap := r.watch(t).until(t, "the first snapshot", first)
		if len(snap.Messages) != 40 || snap.Messages[0].ID != ids[60] || snap.Messages[39].ID != ids[99] {
			t.Fatalf("snapshot has %d messages from %q", len(snap.Messages), snap.Messages[0].ID)
		}
		if !snap.More {
			t.Fatal("snapshot says no older message, want one")
		}
		if len(snap.Cards) != 2 || snap.Cards[0].State != api.CardDone || snap.Cards[1].State != api.CardPending {
			t.Fatalf("snapshot cards %+v, want the pending one and the one that ended since the window began",
				snap.Cards)
		}

		older := r.before(t, snap.Messages[0].ID)
		assertIDs(t, older.Messages, ids[20:60])
		if !older.More {
			t.Fatal("the first older page says no older message, want one")
		}
		if len(older.Notices) != 1 || older.Notices[0].After != "m15" || older.Notices[0].File != "people.md" {
			t.Fatalf("notices %+v, want people.md after m15", older.Notices)
		}
		if len(older.Cards) != 1 || older.Cards[0].After != "m15" || older.Cards[0].State != api.CardDone {
			t.Fatalf("cards %+v, want the ended one after m15", older.Cards)
		}
		if len(older.Questions) != 1 || older.Questions[0].After != ids[31] || older.Questions[0].Question != "Which?" {
			t.Fatalf("questions %+v, want one after %s", older.Questions, ids[31])
		}

		oldest := r.before(t, older.Messages[0].ID)
		assertIDs(t, oldest.Messages, slices.Concat(ids[:10], []string{brief}, ids[10:20]))
		if oldest.More {
			t.Fatal("the last page says an older message exists, want none")
		}
		if b := oldest.Messages[10].Brief; b == nil ||
			!slices.Equal(b.Lines, []string{"Late: ran at 16:00, due at 14:30; Reef wasn't running or the Mac was asleep"}) {
			t.Fatalf("brief %+v, want its late line in the bot's zone, Asia/Kolkata", b)
		}
		if len(oldest.Notices) != 1 || oldest.Notices[0].After != "m3" || oldest.Notices[0].File != "loops.md" {
			t.Fatalf("notices %+v, want loops.md after m3", oldest.Notices)
		}
		if oldest.Questions == nil || oldest.Cards == nil || len(oldest.Questions)+len(oldest.Cards) != 0 {
			t.Fatalf("questions %+v, cards %+v, want empty lists", oldest.Questions, oldest.Cards)
		}

		for _, id := range []string{oldest.Messages[0].ID, "nope", otherIDs[1]} {
			none := r.before(t, id)
			if none.Messages == nil || none.Notices == nil || none.Questions == nil || none.Cards == nil ||
				len(none.Messages)+len(none.Notices)+len(none.Questions)+len(none.Cards) != 0 {
				t.Errorf("before %q: %+v, want empty lists", id, none)
			}
		}
		for path, want := range map[string]int{
			fmt.Sprintf("/api/bots/%d/messages", r.bot):                  http.StatusBadRequest,
			fmt.Sprintf("/api/bots/%d/messages?before=", r.bot):          http.StatusBadRequest,
			fmt.Sprintf("/api/bots/%d/messages?before=%s", 999, ids[60]): http.StatusNotFound,
		} {
			if got := r.get(t, path).StatusCode; got != want {
				t.Errorf("GET %s: %d, want %d", path, got, want)
			}
		}
	})

	t.Run("chat.65 a notice comes with its own message, also for a message sent during a run", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		ids := seedChat(t, home, r.bot, 21)
		db := openDB(t, home)
		// m2 was sent while the run that answered m1 worked: it sorts after m1's reply but was made
		// before it, and m1's notice was made after m2.
		for _, q := range []string{
			`UPDATE events SET created_at = (SELECT created_at FROM outbox
				WHERE run_id = (SELECT run_id FROM events WHERE source_id = 'm1')) - 300 WHERE source_id = 'm2'`,
			`INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'remember', 'people.md', created_at + 800 FROM events WHERE source_id = 'm1'`,
			`INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'remember', 'loops.md', created_at + 500 FROM events WHERE source_id = 'm3'`,
		} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}

		snap := r.watch(t).until(t, "the first snapshot", first)
		assertIDs(t, snap.Messages, ids[2:])
		if len(snap.Notices) != 1 || snap.Notices[0].After != "m3" || snap.Notices[0].File != "loops.md" {
			t.Fatalf("snapshot notices %+v, want loops.md after m3 and not m1's", snap.Notices)
		}
		older := r.before(t, "m2")
		assertIDs(t, older.Messages, ids[:2])
		if len(older.Notices) != 1 || older.Notices[0].After != "m1" || older.Notices[0].File != "people.md" {
			t.Fatalf("older notices %+v, want people.md after m1", older.Notices)
		}
	})

	t.Run("chat.66 a routine brief first in the window shows with its notices", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		ids := seedChat(t, home, r.bot, 20)
		db := openDB(t, home)
		res, err := db.Exec(`INSERT INTO runs (bot_id, kind, started_at, ended_at)
			SELECT bot_id, 'timer', created_at + 1100, created_at + 1150 FROM events WHERE source_id = 'm1'`)
		if err != nil {
			t.Fatal(err)
		}
		run, _ := res.LastInsertId()
		brief := fmt.Sprintf("r%d", run)
		for _, q := range []string{
			fmt.Sprintf(`INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
				SELECT bot_id, 'timer', 'fire-1', '{"timer":1}', %d, created_at + 1100 FROM events WHERE source_id = 'm1'`, run),
			`INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'remember', 'people.md', created_at + 20 FROM events WHERE source_id = 'fire-1'`,
			fmt.Sprintf(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, label, brief, created_at, seq)
				SELECT bot_id, %d, '', 'Nothing new.', '{}', 'Standup',
				       '{"timer":1,"kind":"routine","due":"2026-12-01T09:00:00Z","fired":"2026-12-01T10:30:00Z","failed":[],"half":[]}',
				       created_at + 1150, id + 0.5 FROM events WHERE source_id = 'm1'`, run),
		} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		// One more message, so the brief is the 40th from the end.
		if _, err := db.Exec(`INSERT INTO runs (bot_id, started_at, ended_at, error)
			SELECT bot_id, created_at + 5000, created_at + 5100, 'stopped' FROM events WHERE source_id = 'm1'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
			SELECT bot_id, 'chat', 'm21', '{"text":"Question 021"}', (SELECT max(id) FROM runs), created_at + 6000
			FROM events WHERE source_id = 'm1'`); err != nil {
			t.Fatal(err)
		}

		snap := r.watch(t).until(t, "the first snapshot", first)
		assertIDs(t, snap.Messages, slices.Concat([]string{brief}, ids[2:], []string{"m21"}))
		if snap.Messages[0].Brief == nil {
			t.Fatalf("first message %+v, want the brief", snap.Messages[0])
		}
		if len(snap.Notices) != 1 || snap.Notices[0].After != brief || snap.Notices[0].File != "people.md" {
			t.Fatalf("notices %+v, want people.md after %s", snap.Notices, brief)
		}
	})
}

func TestFailedRun(t *testing.T) {
	t.Run("chat.29 after a failed run a reconnect shows its message failed, no run and no reply", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		// claude retries after an error mid-stream; the retry gets the 403.
		fake.Queue(fakeapi.Reply{Text: "Half a thought, then an error", Pause: release, Fail: true},
			fakeapi.Reply{Status: http.StatusForbidden})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "think")
		answering(t, fake, 1)
		close(release)
		got := feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		if !strings.Contains(got.Messages[0].Error, "fakeapi: scripted status 403") {
			t.Fatalf("error %q", got.Messages[0].Error)
		}

		again := r.watch(t).until(t, "the first snapshot", first)
		if again.Running != nil || len(again.Messages) != 1 || again.Messages[0].Status != api.StatusFailed {
			t.Fatalf("after reconnect %+v", again)
		}
	})
}

func TestStop(t *testing.T) {
	t.Parallel()

	t.Run("chat.15 Stop ends the run: no reply, the message shows stopped", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "This goes on and on", Pause: make(chan struct{})})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "talk")
		answering(t, fake, 1)

		r.stop(t, feed.until(t, "the run shows", running).Running.RunID)
		got := feed.until(t, "the run ends", func(s api.Snapshot) bool { return s.Running == nil })
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "talk", Status: api.StatusFailed, Error: "stopped"},
		})
	})

	t.Run("chat.16 a stopped message never runs again, not even after a restart", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Cut", Pause: make(chan struct{})})
		home := t.TempDir()
		r := start(t, home, fake)
		r.send(t, "m1", "first")
		answering(t, fake, 1)
		r.stop(t, r.watch(t).until(t, "the run shows", running).Running.RunID)
		r.kill(t) // a crash right after Stop, while the engine may still be stopping

		fake.Queue(fakeapi.Reply{Text: "Second."})
		r = start(t, home, fake)
		r.send(t, "m2", "second")
		got := r.watch(t).until(t, "the next run commits", committed(3))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "first", Status: api.StatusFailed, Error: "stopped"},
			{ID: "m2", From: api.FromOwner, Text: "second", Status: api.StatusDone},
			{From: api.FromBot, Text: "Second."},
		})
		if p := said(fake.Prompts()); len(p) != 2 || p[1] != "second" {
			t.Fatalf("prompts %q", p)
		}
	})

	t.Run("chat.17 after Stop no claude or engine from the run is left", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Long", Pause: make(chan struct{})})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "talk")
		answering(t, fake, 1)
		if n := len(processes(t, r.bin)); n < 2 {
			t.Fatalf("found %d processes under %s while the run works, want the engine and claude", n, r.bin)
		}

		r.stop(t, feed.until(t, "the run shows", running).Running.RunID)
		feed.until(t, "the run ends", func(s api.Snapshot) bool { return s.Running == nil })
		if left := processes(t, r.bin); len(left) != 0 {
			t.Fatalf("left after Stop: %q", left)
		}
	})

	t.Run("chat.18 Stop with an old run's id does nothing to the current run", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "One."}, fakeapi.Reply{Text: "Two.", Pause: release})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "one")
		first := feed.until(t, "the first run shows", running).Running.RunID
		feed.until(t, "the first run commits", committed(2))
		r.send(t, "m2", "two")
		answering(t, fake, 2)

		r.stop(t, first)
		close(release)
		got := feed.until(t, "the second run commits", committed(4))
		if got.Messages[2].Status != api.StatusDone || got.Messages[3].Text != "Two." {
			t.Fatalf("messages %+v", got.Messages)
		}
	})

	t.Run("chat.25 any other API error fails the run with the error shown, not retried", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Status: http.StatusForbidden})
		r := start(t, t.TempDir(), fake)
		feed := r.watch(t)
		r.send(t, "m1", "hi")
		got := feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		if !strings.Contains(got.Messages[0].Error, "fakeapi: scripted status 403") {
			t.Fatalf("error %q", got.Messages[0].Error)
		}
	})
}

func TestChatLimit(t *testing.T) {
	t.Parallel()

	t.Run("chat.55 a chat run whose engine never answers ends at its limit: the message fails, nothing is left, and it is not run again", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Still thinking", Pause: make(chan struct{})})
		r := start(t, t.TempDir(), fake, "REEF_TIMER_LIMIT=2s")
		feed := r.watch(t)
		r.send(t, "m1", "talk")
		answering(t, fake, 1)
		if n := len(processes(t, r.bin)); n < 2 {
			t.Fatalf("found %d processes under %s while the run works, want the engine and claude", n, r.bin)
		}

		got := feed.until(t, "the message fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "talk", Status: api.StatusFailed, Error: "took too long"},
		})
		if left := processes(t, r.bin); len(left) != 0 {
			t.Errorf("left after the limit: %q", left)
		}
		time.Sleep(time.Second)
		if n := len(fake.Requests()); n != 1 {
			t.Errorf("%d model calls after the limit, want 1: the message is not run again", n)
		}

		fake.Queue(fakeapi.Reply{Text: "Back."})
		r.send(t, "m2", "again")
		got = feed.until(t, "the next message gets its reply", committed(3))
		if got.Messages[2].Text != "Back." {
			t.Errorf("reply %q, want %q", got.Messages[2].Text, "Back.")
		}
	})
}

func TestToolCallLimit(t *testing.T) {
	t.Parallel()

	t.Run("chat.56 a tool call stuck on git ends with its run at the limit", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingExplore, "REEF_TIMER_LIMIT=2s")
		gitBin, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		hung := filepath.Join(c.r.bin, "git")
		writeFile(t, hung, "#!/bin/sh\nfor a; do [ \"$a\" = --show-toplevel ] && exec sleep 606; done\nexec "+gitBin+" \"$@\"\n")
		if err := os.Chmod(hung, 0o755); err != nil {
			t.Fatal(err)
		}

		look := exploreCall("E1 look", c.repo)
		c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_look", Name: look.name, Input: look.input}})
		c.r.send(t, "m1", "look")
		answering(t, c.fake, 1)
		if n := len(processes(t, c.r.bin)); n < 2 {
			t.Fatalf("found %d processes under %s while the call hangs, want the engine and claude", n, c.r.bin)
		}
		end := time.Now().Add(time.Second)
		for len(processes(t, "sleep 606")) == 0 {
			if time.Now().After(end) {
				t.Fatal("the hung git never ran")
			}
			time.Sleep(20 * time.Millisecond)
		}
		got := c.feed.until(t, "the message fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		equal(t, "the error", got.Messages[0].Error, "took too long")
		if left := append(processes(t, c.r.bin), processes(t, "sleep 606")...); len(left) != 0 {
			t.Errorf("left after the limit: %q", left)
		}
	})
}

func TestRecovery(t *testing.T) {
	t.Parallel()

	t.Run("chat.20 a run cut off by a crash runs again once", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Half, then more", Pause: make(chan struct{})}, fakeapi.Reply{Text: "Whole."})
		home := t.TempDir()
		r := start(t, home, fake)
		r.send(t, "m1", "hello")
		answering(t, fake, 1)

		r.kill(t)
		got := start(t, home, fake).watch(t).until(t, "the retry commits", committed(2))
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Whole."},
		})
		if p := said(fake.Prompts()); len(p) != 2 || p[1] != "hello" {
			t.Fatalf("prompts %q", p)
		}
	})

	t.Run("chat.21 a message cut off by a crash for the third time fails without a model call", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		for i := range 3 {
			fake.Queue(fakeapi.Reply{Text: "Cut off", Pause: make(chan struct{})})
			r := start(t, home, fake)
			if i == 0 {
				r.send(t, "m1", "hello")
			}
			answering(t, fake, i+1)
			r.kill(t)
		}

		got := start(t, home, fake).watch(t).until(t, "the first snapshot", first)
		assertMessages(t, got.Messages, []api.Message{
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusFailed, Error: "interrupted"},
		})
		if p := fake.Prompts(); len(p) != 3 {
			t.Fatalf("prompts %q", p)
		}
	})
}

// assertIDs compares the messages' ids with want, in order.
func assertIDs(t *testing.T, got []api.Message, want []string) {
	t.Helper()
	ids := make([]string, len(got))
	for i, m := range got {
		ids[i] = m.ID
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("message ids %q, want %q", ids, want)
	}
}
