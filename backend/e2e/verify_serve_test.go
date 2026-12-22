//go:build ui && verify

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"bufio"

	"reefbot/artifacts"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// TestVerifyServe serves the real app on a fixed port, with a scripted model, a fake Slack and data
// that fills every screen of the design, until it gets SIGTERM. The port and the token never change,
// so a Bombadil trace of one run replays on the next. VERIFY_SEED is full, empty or firstrun.
func TestVerifyServe(t *testing.T) {
	port := envOr("VERIFY_PORT", "7801")
	seed := envOr("VERIFY_SEED", "full")
	fake := fakeapi.New(quietTB{t})
	fakeslack.New(t, fake, fakeslack.Config{})
	home := t.TempDir()
	r := startOn(t, home, fake, port, "reef-verify")
	if seed != "firstrun" {
		put(t, r, "/api/owner", `{"name":"Sam"}`)
	}
	if seed == "full" {
		seedVerify(t, r)
	}
	// Enough scripted replies for a long exploration: text, a memory save, a me.md card, a question.
	for i := range 3000 {
		switch i % 4 {
		case 0, 2:
			fake.Queue(fakeapi.Reply{Text: fmt.Sprintf("Reply %d.", i)})
		case 1:
			c := remember("people.md", fmt.Sprintf("Person %d leads infra", i))
			fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i), Name: c.name, Input: c.input}},
				fakeapi.Reply{Text: "Noted."})
		case 3:
			c := remember("me.md", fmt.Sprintf("Likes tea number %d", i))
			fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i), Name: c.name, Input: c.input}},
				fakeapi.Reply{Text: "Card's up."})
		}
	}
	fmt.Printf("VERIFY READY %s/?token=reef-verify seed=%s home=%s\n", r.url, seed, home)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	select {
	case <-stop:
	case <-r.exited:
		t.Errorf("reefd exited: %v", r.err)
	}
}

// quietTB keeps the fake API from failing the server for replies left in its queue.
type quietTB struct{ *testing.T }

func (q quietTB) Errorf(format string, args ...any) { q.Logf("fake: "+format, args...) }

func envOr(k, v string) string {
	if s := os.Getenv(k); s != "" {
		return s
	}
	return v
}

func put(t *testing.T, r *reefd, path, body string) {
	t.Helper()
	if res := request(t, r.client, http.MethodPut, r.url+path, body); res.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT %s: %d", path, res.StatusCode)
	}
}

// startOn is start with a port and a token of the caller's.
func startOn(t *testing.T, home string, fake *fakeapi.Server, port, token string) *reefd {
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
	cmd := exec.Command(_reefd, "--home", home, "--port", port)
	cmd.Env = append([]string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"TZ=" + _zone,
		"REEF_TOKEN=" + token,
		"REEF_ENGINE=" + filepath.Join(bin, "reef-engine"),
	}, fake.Env()...)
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
	if !lines.Scan() {
		t.Fatal("reefd printed nothing: is the port taken?")
	}
	go func() {
		for lines.Scan() {
		}
		r.err = cmd.Wait()
		close(r.exited)
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = r.wait(15 * time.Second)
	})
	r.url = "http://127.0.0.1:" + port
	jar, _ := cookiejar.New(nil)
	r.client = &http.Client{Jar: jar}
	request(t, noRedirect(jar), http.MethodGet, r.url+"/?token="+token, "")
	var bots []struct {
		ID int64 `json:"id"`
	}
	decode(t, r.get(t, "/api/bots"), &bots)
	r.bot = bots[0].ID
	return r
}

// seedVerify fills the home as the design's boards show it, through the database and files.
func seedVerify(t *testing.T, r *reefd) {
	db := openDB(t, r.home)
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatalf("%v: %s", err, q)
		}
		id, _ := res.LastInsertId()
		return id
	}
	now := time.Now().UnixMilli()
	const minute, hour, day = int64(60_000), int64(3_600_000), int64(86_400_000)
	exec(`UPDATE bots SET name='Catch-up', look='jellyfish', colour='orange', coding='explore', web=1,
		connections='["slack"]', persona=? WHERE id=?`,
		"You keep Sam on top of Slack: what they missed, who is waiting on them, what they promised. Short and plain, the answer first.", r.bot)
	// Through the API: reefd streams only the bots it made or found at its start.
	bot := func(name, look, colour, persona string) int64 {
		id := r.create(t, name)
		exec(`UPDATE bots SET look = ?, colour = ?, persona = ?, created_at = ? WHERE id = ?`, look, colour, persona, now-3*day, id)
		return id
	}
	coder := bot("Coder", "whale", "blue", "You help Sam with code.")
	inbox := bot("Inbox", "octopus", "purple", "You watch Sam's inbox.")
	planner := bot("Planner", "coral", "sky", "")
	travel := bot("Travel", "starfish", "amber", "")
	notes := bot("Notes", "clam", "green", "You keep notes.")
	long := bot("A bot with a very long name that must not push the time or the dot out of its row", "clam", "teal", "You are long.")

	// turn is one owner message and its reply; it returns the message's event and run.
	n := 0
	turn := func(bot int64, at int64, text, reply string) (event, run int64) {
		n++
		run = exec(`INSERT INTO runs (bot_id, started_at, ended_at, usd) VALUES (?, ?, ?, 0.02)`, bot, at, at+900)
		payload, _ := json.Marshal(map[string]string{"text": text})
		id := fmt.Sprintf("m%d", n)
		event = exec(`INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at) VALUES (?, 'chat', ?, ?, ?, ?)`,
			bot, id, string(payload), run, at)
		exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at) VALUES (?, ?, ?, ?, '{}', ?)`, bot, run, id, reply, at+900)
		return event, run
	}
	// card puts a card after an event.
	card := func(bot, run, event, at int64, kind, state, text, more string, args ...any) {
		n++
		id := exec(`INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, bot, run, event, kind, fmt.Sprintf("k%d", n), text, state, at, at)
		if more != "" {
			exec(`UPDATE cards SET `+more+` WHERE id = ?`, append(args, id)...)
		}
	}
	notice := func(run, event, at int64, tool, file string) {
		exec(`INSERT INTO notices (run_id, after_event, tool, file, created_at) VALUES (?, ?, ?, ?, ?)`, run, event, tool, file, at)
	}

	// Routines, one paused, one with an interval the dialog has no choice for, and a follow-up.
	brief := exec(`INSERT INTO timers (bot_id, kind, name, prompt, schedule, next_run_at, created_at, updated_at, skills)
		VALUES (?, 'routine', 'Morning brief', 'Catch me up on Slack since yesterday evening.', 'weekdays 08:30', ?, ?, ?, '["status-update"]')`,
		r.bot, now+20*day, now, now)
	exec(`INSERT INTO timers (bot_id, kind, name, prompt, schedule, next_run_at, created_at, updated_at, last_outcome, last_outcome_at)
		VALUES (?, 'routine', 'Weekly review', 'Review my week.', 'fridays 17:00', ?, ?, ?, 'told', ?)`, r.bot, now+20*day, now, now, now-day)
	exec(`INSERT INTO timers (bot_id, kind, name, prompt, schedule, paused, created_at, updated_at)
		VALUES (?, 'routine', 'Evening wrap-up', 'Wrap up my day.', 'daily 18:07', 1, ?, ?)`, r.bot, now, now)
	exec(`INSERT INTO timers (bot_id, kind, name, prompt, schedule, next_run_at, created_at, updated_at)
		VALUES (?, 'routine', 'Release watch', 'Read #releases.', 'every 45m', ?, ?, ?)`, r.bot, now+20*day, now, now)
	exec(`INSERT INTO timers (bot_id, kind, name, prompt, next_run_at, created_at, updated_at)
		VALUES (?, 'followup', 'Check whether Sam replied', 'Did Sam reply?', ?, ?, ?)`, r.bot, now+2*day, now, now)

	// A long history, then a brief, a card of each kind that waits, and each way a card ends.
	for i := range 45 {
		turn(r.bot, now-5*hour+int64(i)*minute, fmt.Sprintf("Question %03d", i+1), fmt.Sprintf("Answer %03d", i+1))
	}
	at := now - 2*hour
	briefRow := func(at int64, reply string, meta map[string]any) {
		run := exec(`INSERT INTO runs (bot_id, kind, started_at, ended_at, usd) VALUES (?, 'timer', ?, ?, 0.10)`, r.bot, at, at+900)
		n++
		exec(`INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at) VALUES (?, 'timer', ?, '{}', ?, ?)`, r.bot, fmt.Sprintf("t%d", n), run, at)
		b, _ := json.Marshal(meta)
		exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at, label, brief) VALUES (?, ?, '', ?, '{}', ?, 'Morning brief', ?)`,
			r.bot, run, reply, at+900, string(b))
	}
	stamp := func(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }
	briefRow(at, "Three things since last evening. Sam is still waiting on the on-call swap. Priya asked if the billing fix is in Thursday's release.",
		map[string]any{"timer": brief, "kind": "routine", "due": stamp(at - 32*minute), "fired": stamp(at), "started": stamp(at), "failed": []string{}, "half": []string{"#releases"}})
	briefRow(at+minute, "", map[string]any{"timer": brief, "kind": "routine", "due": stamp(at + minute), "fired": stamp(at + minute), "started": stamp(at + minute),
		"failed": []string{}, "half": []string{}, "error": "Couldn't run: Reef needs Claude Code 2.1.332 or newer."})

	at += 5 * minute
	ev, run := turn(r.bot, at, "Remember I take Thursday on-call.", "Noted: **Thursday** on-call, `loops.md` has it.")
	notice(run, ev, at+100, "remember", "loops.md")
	notice(run, ev, at+101, "set_skill", "skill status-update")
	notice(run, ev, at+102, "set_persona", "persona")
	notice(run, ev, at+103, "Write", "artifacts/job-hunt.md")
	at += minute
	ev, run = turn(r.bot, at, "Show me how cards end.", "Here is each way.")
	send := `channel='U1', label='Sam Kumar'`
	for i, c := range []struct{ kind, state, text, more string }{
		{"send", "done", "Hi", send},
		{"send", "done", "Hi", send + `, final='Hi there'`},
		{"memory", "done", "Takes Thursday", `input='{"file":"me.md"}'`},
		{"persona", "done", "You help.", ""},
		{"send", "discarded", "Hi", send},
		{"send", "replaced", "Hi", send},
		{"send", "stale", "Hi", send},
		{"send", "unsure", "Hi", send},
		{"send", "failed", "Hi", send + `, result='Slack refused: channel_not_found'`},
	} {
		card(r.bot, run, ev, at+int64(i)*10, c.kind, c.state, c.text, c.more)
	}
	at += minute
	ev, run = turn(r.bot, at, "Tell Sam I'll take Thursday.", "Here's the reply. It goes out when you send it.")
	card(r.bot, run, ev, at+100, "send", "pending", "I'll take the Thursday on-call. Thanks for swapping.", send)
	card(r.bot, run, ev, at+101, "memory", "pending", "Takes Thursday on-call every other week.", "")
	card(r.bot, run, ev, at+102, "persona", "pending", "You keep Sam on top of Slack. You also track #releases.", "")
	card(r.bot, run, ev, at+103, "job", "pending", "Fix the payments retry backoff",
		`channel='payments-api', input='{"brief":{"kind":"code","goal":"Fix the payments retry backoff"},"events":[],"repo":"payments-api","path":"/tmp/payments-api"}'`)

	// The other bots: a reply with job badges, unread and needs-you, a setup question, setup chips.
	_, run = turn(coder, now-3*hour, "Run both.", "Job 1 is done: draft PR #41 is open. Job 2 failed its checks.")
	exec(`UPDATE outbox SET jobs='[{"id":"j3f2a1","state":"done","kind":"code"},{"id":"j91c04","state":"failed","kind":"code"}]' WHERE run_id=?`, run)
	ev, run = turn(inbox, now-hour, "Anything?", "Two threads need you.")
	card(inbox, run, ev, now-hour+950, "send", "pending", "On it.", send)
	ev, run = turn(notes, now-30*hour, "Send it.", "Sending.")
	card(notes, run, ev, now-30*hour+100, "send", "answered", "On its way.", send)
	q := exec(`INSERT INTO runs (bot_id, started_at, ended_at) VALUES (?, ?, ?)`, planner, now-4*hour, now-4*hour)
	exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at) VALUES (?, ?, '', '', '{}', ?)`, planner, q, now-4*hour)
	exec(`INSERT INTO questions (run_id, question, options, n, total, created_at)
		VALUES (?, 'How often should I remind you?', '["Each morning","Morning and evening","Only when something is due"]', 2, 3, ?)`, q, now-4*hour)
	g := exec(`INSERT INTO runs (bot_id, started_at, ended_at) VALUES (?, ?, ?)`, travel, now-2*day, now-2*day)
	exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at) VALUES (?, ?, '', 'Hi, I''m Travel. What should I do for you?', '{}', ?)`, travel, g, now-2*day)
	turn(long, now-10*day, "https://example.com/a-very-long-address-without-any-space-in-it/"+string(make65('x')), "Yes.")

	// Jobs in every state. A running row has no engine behind it: Stop ends it.
	job := func(id, kind, goal, state string, created, started, ended int64, more string, args ...any) {
		b, _ := json.Marshal(map[string]string{"goal": goal, "kind": kind})
		var end any
		if ended > 0 {
			end = ended
		}
		exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch, base, created_at, started_at, updated_at, last_event_at, ended_at)
			VALUES (?, ?, ?, ?, ?, '/tmp/reef-bot-app', ?, '', 'main', ?, ?, ?, ?, ?)`, id, r.bot, id, kind, string(b), state, created, started, created, created, end)
		if more != "" {
			exec(`UPDATE jobs SET `+more+` WHERE id = ?`, append(args, id)...)
		}
	}
	job("j000001", "explore", "How late runs are skipped", "running", now-3*minute, now-3*minute, 0, `last_activity='Read schedule_test.go'`)
	job("j000002", "code", "Fix the flaky timer test", "queued", now-2*minute, now-2*minute, 0, "")
	job("j000003", "code", "Add retry to the webhook", "needs_input", now-60*minute, now-60*minute, now-50*minute, `report='Which retry limit should I use: 3 like the queue, or 5 like the docs say?'`)
	job("j000004", "code", "Upgrade the Slack SDK", "failed", now-90*minute, now-90*minute, now-78*minute,
		`branch='reef/j000004', checks='[{"command":"make test","exit":1}]', verdict='fail', error='check "make test" exited 1', usd=0.84, report='No report from the job (stopped by its checks). Last activity: Ran make test.'`)
	job("j000005", "code", "Rewrite the importer", "stuck", now-100*minute, now-100*minute, now-59*minute, `usd=1.92, run_no=2, report='No report from the job (stuck).'`)
	job("j000006", "explore", "Explain the cache layer", "stopped", now-110*minute, now-110*minute, now-108*minute, `usd=0.11`)
	job("j000007", "code", "Wait on the fake clock", "done", now-120*minute, now-120*minute, now-114*minute,
		`branch='reef/j000007', checks='[{"command":"make test","exit":0}]', verdict='pass', pr='https://github.com/acme/reef-bot-app/pull/41', push='https://github.com/acme/reef-bot-app/pull/41', usd=0.42, report='Waits on the fake clock instead of sleeping; 212 tests pass.'`)
	// Running code jobs of a bot that isn't there hold every place, or reefd starts the queued one.
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		id := fmt.Sprintf("jhold%02d", i)
		exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch, base, created_at, started_at, updated_at, last_event_at)
			VALUES (?, 999999, ?, 'code', '{}', '/tmp/hold', 'running', '', 'main', ?, ?, ?, ?)`, id, id, now, now, now, now)
	}

	for i, usd := range []float64{1.00, 1.40, 0.40, 0.30, 2.30, 1.96} {
		at := now - int64(6-i)*day
		exec(`INSERT INTO runs (bot_id, started_at, ended_at, usd) VALUES (?, ?, ?, ?)`, []int64{r.bot, coder, inbox}[i%3], at, at, usd)
	}
	seedRepo(t, r.home, "payments-api", "/tmp/verify/payments-api")
	seedRepo(t, r.home, "reef-bot-app", "/tmp/verify/a/very/long/path/that/must/be/cut/before/it/pushes/the/menu/out/reef-bot-app")
	seedSkill(t, r.home, r.bot, "status-update", "Writes the weekly status update.", "1. Read loops.md.\n2. Group by project.")
	mem := filepath.Join(r.home, "bots", strconv.FormatInt(r.bot, 10), "memory")
	writeFile(t, filepath.Join(mem, "loops.md"), "# Loops: open promises and people waiting\n\n- Sam is waiting on the on-call swap\n")
	writeFile(t, filepath.Join(mem, "done.md"), "# Done: closed loops\n\n- Sent Priya the Q4 numbers\n")
	// Travel is the bot with nothing yet.
	if err := os.RemoveAll(filepath.Join(r.home, "bots", strconv.FormatInt(travel, 10), "memory")); err != nil {
		t.Fatal(err)
	}
	store := artifacts.New(r.home)
	for _, e := range []artifactEdit{
		{"job-hunt.md", "# Job hunt\n\n| Company | Stage |\n|---|---|\n| Acme | applied |\n"},
		{"job-hunt.md", "# Job hunt\n\n| Company | Stage |\n|---|---|\n| Acme | interview |\n"},
		{"fares.csv", "route,fare\nBLR-DEL,\"4,200\"\n"},
		{"dashboard.html", "<!doctype html><title>Offers</title><h1>Offers</h1>\n"},
		{"offers.xlsx", "not really"},
	} {
		path := filepath.Join(r.artifactsDir(), e.name)
		writeFile(t, path, e.text)
		if _, err := store.Commit(t.Context(), r.bot, path); err != nil {
			t.Fatal(err)
		}
	}
	put(t, r, "/api/owner", `{"name":"Sam"}`)
}

func make65(c byte) []byte {
	b := make([]byte, 65)
	for i := range b {
		b[i] = c
	}
	return b
}
