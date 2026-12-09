// Package e2e runs the real reefd, engine and claude against a fake Anthropic API, over HTTP and SSE.
// Test names claim behaviour ids from run/behaviours.md and store/behaviours.md.
package e2e

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// _reefd is the binary TestMain builds once.
var _reefd string

// TestMain builds reefd and fails, never skips, when claude or the engine binary is missing.
// REEF_ENGINE defaults to the binary make builds, so go test ./e2e works without make. reefd is
// built to one path in the checkout, so a killed run leaves no copy behind.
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
		r := start(t, home, fakeapi.New(t))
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
		if res := r.get(t, "/api/bots"); res.StatusCode != http.StatusOK {
			t.Fatalf("first reefd after the second: %d", res.StatusCode)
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
		r.send(t, "m1", "hello") // after the run too
		got = r.watch(t).until(t, "the chat after the third send", first)
		if got.Running != nil {
			t.Fatalf("the third send started run %+v", got.Running)
		}
		assertMessages(t, got.Messages, want)
		if p := fake.Prompts(); len(p) != 1 {
			t.Fatalf("prompts %q", p)
		}
	})

	t.Run("chat.7 no text or a body that isn't JSON is a 400 and stores nothing", func(t *testing.T) {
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

	t.Run("chat.30 each memory and progress tool call shows its sentence", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ tool, input, want string }{
			{"mcp__memory__read_memory", `{"file":"people.md"}`, "Checking your notes…"},
			{"mcp__memory__remember", `{"file":"people.md","line":"Tomas leads infra"}`, "Updating your notes…"},
			{"mcp__memory__edit_memory", `{"file":"people.md","old":"x","new":"y"}`, "Updating your notes…"},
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
		if len(snap.Cards) != 2 || snap.Cards[0].State != api.CardDone || snap.Cards[1].State != api.CardPending {
			t.Fatalf("snapshot cards %+v, want the pending one and the one that ended since the window began",
				snap.Cards)
		}

		older := r.before(t, snap.Messages[0].ID)
		assertIDs(t, older.Messages, ids[20:60])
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
		if b := oldest.Messages[10].Brief; b == nil ||
			!slices.Equal(b.Lines, []string{"Late: ran at 16:00, the Mac was asleep at 14:30"}) {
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
		home := t.TempDir()
		r := start(t, home, fake)
		feed := r.watch(t)
		r.send(t, "m1", "hi")
		got := feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return len(s.Messages) == 1 && s.Messages[0].Status == api.StatusFailed
		})
		if !strings.Contains(got.Messages[0].Error, "fakeapi: scripted status 403") {
			t.Fatalf("error %q", got.Messages[0].Error)
		}
		r.quit(t)

		// fakeapi fails the test on any model call with nothing queued.
		again := start(t, home, fake).watch(t).until(t, "the first snapshot", first)
		if again.Running != nil || again.Messages[0].Status != api.StatusFailed {
			t.Fatalf("after restart %+v", again)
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

// reefd is one running reefd. Its stdin stays open until the test ends, as Tauri's pipe does.
type reefd struct {
	home   string
	url    string
	token  string
	ready  string       // the first line it printed
	bin    string       // a dir only this reefd's engine and claude run from, to find its processes
	client *http.Client // carries the session cookie
	bot    int64        // the seeded bot
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	fake   *fakeapi.Server
	exited chan struct{} // closed once reefd has exited; err is then set
	err    error
	killed bool // the test killed it on purpose
}

// start runs reefd on home with the fake's env, or the owner's claude login when fake is nil, and a
// token; reads the ready line; swaps the token for the cookie; finds the seeded bot. The engine and claude are reached through symlinks in a dir
// of this reefd's own, so their command lines name it. Cleanup closes stdin and waits. env is added
// last, so it wins over the rest.
func start(t *testing.T, home string, fake *fakeapi.Server, env ...string) *reefd {
	t.Helper()
	bin := t.TempDir()
	claude, _ := exec.LookPath("claude")
	for name, target := range map[string]string{"claude": claude, "reef-engine": os.Getenv("REEF_ENGINE")} {
		if err := os.Symlink(target, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(bin, "open"), "#!/bin/sh\necho \"$@\" >> "+filepath.Join(bin, "opened")+"\n")
	if err := os.Chmod(filepath.Join(bin, "open"), 0o755); err != nil {
		t.Fatal(err)
	}
	if fake != nil {
		env = append(fake.Env(), env...)
	}
	token := fmt.Sprintf("%x", time.Now().UnixNano())
	cmd := exec.Command(_reefd, "--home", home)
	cmd.Env = append([]string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"TZ=" + _zone,
		"REEF_TOKEN=" + token,
		"REEF_ENGINE=" + filepath.Join(bin, "reef-engine"),
	}, env...)
	cmd.Stderr = testWriter{t}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := &reefd{home: home, token: token, bin: bin, fake: fake, cmd: cmd, stdin: stdin, exited: make(chan struct{})}
	lines := bufio.NewScanner(stdout)
	ok := lines.Scan()
	go func() {
		for lines.Scan() {
			t.Logf("reefd stdout: %s", lines.Text())
		}
		r.err = cmd.Wait()
		close(r.exited)
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		if err := r.wait(15 * time.Second); err != nil && !r.killed {
			t.Errorf("reefd on quit: %v", err)
		}
	})
	if !ok {
		t.Fatal("reefd printed nothing")
	}
	r.ready = lines.Text()
	var ready struct {
		Port int `json:"port"`
	}
	if err := json.Unmarshal([]byte(r.ready), &ready); err != nil {
		t.Fatalf("ready line %q: %v", r.ready, err)
	}
	r.url = fmt.Sprintf("http://127.0.0.1:%d", ready.Port)

	jar, _ := cookiejar.New(nil)
	r.client = &http.Client{Jar: jar}
	request(t, noRedirect(jar), http.MethodGet, r.url+"/?token="+token, "")
	var bots []api.Bot
	decode(t, r.get(t, "/api/bots"), &bots)
	r.bot = bots[0].ID
	return r
}

func (r *reefd) get(t *testing.T, path string) *http.Response {
	t.Helper()
	return request(t, r.client, http.MethodGet, r.url+path, "")
}

// send posts a chat message and wants 202.
func (r *reefd) send(t *testing.T, id, text string) {
	t.Helper()
	body, _ := json.Marshal(api.SendRequest{ID: id, Text: text})
	res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/messages", r.url, r.bot), string(body))
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("send %s: %d", id, res.StatusCode)
	}
}

// stop posts Stop for runID and wants 204.
func (r *reefd) stop(t *testing.T, runID int64) {
	t.Helper()
	body, _ := json.Marshal(api.StopRequest{RunID: runID})
	res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/stop", r.url, r.bot), string(body))
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("stop %d: %d", runID, res.StatusCode)
	}
}

// quit closes stdin, as Tauri's quit does, and waits for reefd to exit cleanly.
func (r *reefd) quit(t *testing.T) {
	t.Helper()
	_ = r.stdin.Close()
	if err := r.wait(15 * time.Second); err != nil {
		t.Fatalf("quit: %v", err)
	}
}

// kill SIGKILLs reefd and waits for it, leaving its home as a crash would. Its engine reads stdin EOF
// and kills its group, claude with it, at once; it fails if they outlive reefd by 1 s, as the old
// graceful abort did (2 s), long enough for a restarted reefd to run the same message beside them.
func (r *reefd) kill(t *testing.T) {
	t.Helper()
	r.killed = true
	_ = r.cmd.Process.Signal(syscall.SIGKILL)
	_ = r.wait(5 * time.Second)
	for end := time.Now().Add(time.Second); len(processes(t, r.bin)) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("left 1 s after reefd was killed: %q", processes(t, r.bin))
		}
	}
}

// wait waits for reefd to exit; a second call returns at once.
func (r *reefd) wait(d time.Duration) error {
	select {
	case <-r.exited:
		return r.err
	case <-time.After(d):
		_ = r.cmd.Process.Kill()
		return fmt.Errorf("still running after %s", d)
	}
}

// watch opens the bot's stream; the connection closes with the test.
func (r *reefd) watch(t *testing.T) *feed {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/bots/%d/stream", r.url, r.bot), nil)
	res, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", res.StatusCode)
	}
	views := make(chan api.Snapshot)
	go func() {
		defer func() { _ = res.Body.Close() }()
		var view api.Snapshot
		var event string
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
				continue
			case !strings.HasPrefix(line, "data: "):
				continue
			}
			data := []byte(strings.TrimPrefix(line, "data: "))
			switch event {
			case api.EventSnapshot:
				view = api.Snapshot{}
				if err := json.Unmarshal(data, &view); err != nil {
					t.Errorf("snapshot %s: %v", data, err)
					return
				}
			default:
				t.Errorf("event %q: %s, want only snapshots", event, data)
				return
			}
			select {
			case views <- view:
			case <-ctx.Done():
				return
			}
		}
	}()
	return &feed{views: views, fake: r.fake}
}

// feed is a client's view of a stream: the last snapshot.
type feed struct {
	views <-chan api.Snapshot
	last  *api.Snapshot
	fake  *fakeapi.Server // its model calls count as progress; nil with the owner's claude login
	wait  time.Duration   // how long until waits with no new view or model call; 30 s when zero
}

// until reads frames until ok holds for the current view. It fails with what and the last view
// once f.wait passes with no new view and no new model call, so a chain of claude runs that keeps
// moving is waited for however long it takes.
func (f *feed) until(t *testing.T, what string, ok func(api.Snapshot) bool) api.Snapshot {
	t.Helper()
	if f.last != nil && ok(*f.last) {
		return *f.last
	}
	wait := cmp.Or(f.wait, 30*time.Second)
	moved := time.Now()
	stall := time.NewTimer(wait)
	defer stall.Stop()
	for {
		select {
		case v := <-f.views:
			f.last = &v
			if ok(v) {
				return v
			}
			moved = time.Now()
			stall.Reset(wait)
		case <-stall.C:
			if f.fake != nil {
				if calls := f.fake.RequestTimes(); len(calls) > 0 && calls[len(calls)-1].After(moved) {
					moved = calls[len(calls)-1]
					stall.Reset(time.Until(moved.Add(wait)))
					continue
				}
			}
			t.Fatalf("waited %s with no new view or model call for %s; last view %+v", wait, what, f.last)
		}
	}
}

func first(api.Snapshot) bool { return true }

func running(s api.Snapshot) bool { return s.Running != nil }

// answering waits until the fake's nth model call has begun its reply: the run is in that call.
func answering(t *testing.T, fake *fakeapi.Server, n int) {
	t.Helper()
	select {
	case <-fake.Answering(n):
	case <-time.After(30 * time.Second):
		t.Fatalf("waited 30 s for model call %d to answer", n)
	}
}

// committed holds once no run is open and the chat has n messages.
func committed(n int) func(api.Snapshot) bool {
	return func(s api.Snapshot) bool { return s.Running == nil && len(s.Messages) == n }
}

// seedChat writes pairs owner messages, "m1" on ("Question 001"), each with its bot reply ("Answer
// 001"), as committed runs into
// the home's database, one second apart and ending an hour ago, with no model call. It returns the
// message ids, oldest first, owner then reply. Call it after start, which makes the database.
func seedChat(t *testing.T, home string, bot int64, pairs int) []string {
	t.Helper()
	db := openDB(t, home)
	base := time.Now().Add(-time.Hour).Add(-time.Duration(2*pairs) * time.Second).UnixMilli()
	var ids []string
	for i := 1; i <= pairs; i++ {
		at := base + int64(2*i)*1000
		res, err := db.Exec(`INSERT INTO runs (bot_id, started_at, ended_at) VALUES (?, ?, ?)`, bot, at, at+900)
		if err != nil {
			t.Fatal(err)
		}
		run, _ := res.LastInsertId()
		id := fmt.Sprintf("m%d", i)
		if _, err := db.Exec(`INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
			VALUES (?, 'chat', ?, ?, ?, ?)`, bot, id, fmt.Sprintf(`{"text":"Question %03d"}`, i), run, at); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at)
			VALUES (?, ?, ?, ?, '{}', ?)`, bot, run, id, fmt.Sprintf("Answer %03d", i), at+900); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id, fmt.Sprintf("r%d", run))
	}
	return ids
}

// before reads the page of messages before the id for the seeded bot.
func (r *reefd) before(t *testing.T, id string) api.History {
	t.Helper()
	var h api.History
	decode(t, r.get(t, fmt.Sprintf("/api/bots/%d/messages?before=%s", r.bot, id)), &h)
	return h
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

// assertMessages compares messages ignoring At, and bot IDs (made by the server).
func assertMessages(t *testing.T, got, want []api.Message) {
	t.Helper()
	norm := func(ms []api.Message) string {
		var b strings.Builder
		for _, m := range ms {
			if m.From == api.FromBot {
				m.ID = ""
			}
			m.At = 0
			fmt.Fprintf(&b, "%+v\n", m)
		}
		return b.String()
	}
	if norm(got) != norm(want) {
		t.Fatalf("messages:\n%s\nwant:\n%s", norm(got), norm(want))
	}
}

// said is the owner's words in each model call's prompt. A new session's first message has its
// <known>, recent chat and [Now: …] line before them.
func said(prompts []string) []string {
	out := make([]string, len(prompts))
	for i, p := range prompts {
		out[i] = p
		if _, rest, ok := strings.Cut(p, "\n[Now: "); ok {
			_, out[i], _ = strings.Cut(rest, "\n")
		}
	}
	return out
}

// processes lists the running processes whose command line contains s.
func processes(t *testing.T, s string) []string {
	t.Helper()
	// ps, not pgrep: Linux's pgrep -l prints the name alone, macOS's the whole command line.
	out, err := exec.Command("ps", "-Ao", "pid=,args=").Output()
	if err != nil {
		t.Fatal(err)
	}
	var ps []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); strings.Contains(l, s) && !strings.Contains(l, "ps -Ao") {
			ps = append(ps, l)
		}
	}
	return ps
}

func noRedirect(jar http.CookieJar) *http.Client {
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func request(t *testing.T, c *http.Client, method, url, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return do(t, c, req)
}

func do(t *testing.T, c *http.Client, req *http.Request) *http.Response {
	t.Helper()
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func decode(t *testing.T, res *http.Response, v any) {
	t.Helper()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", res.Request.URL, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}
