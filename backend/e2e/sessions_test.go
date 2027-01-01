package e2e

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// TestSessionCost: claude reports a resumed session's running total, and a run records only its own.
func TestSessionCost(t *testing.T) {
	t.Parallel()
	fake, home := fakeapi.New(t), t.TempDir()
	c := newChat(t, start(t, home, fake), fake)
	same := fakeapi.Reply{Text: "Ok.", Usage: map[string]int{"input_tokens": 5_000}}
	for _, text := range []string{"one", "two", "three"} {
		c.ask(t, text, same)
	}

	db := openDB(t, home)
	rows, err := db.Query("SELECT meta->>'usd' FROM outbox ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var usd []float64
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		usd = append(usd, v)
	}
	if len(usd) != 3 || usd[0] <= 0 || math.Abs(usd[1]-usd[0]) > 1e-9 || math.Abs(usd[2]-usd[0]) > 1e-9 {
		t.Errorf("each run's cost should be the same, got %v", usd)
	}
}

func TestSessions(t *testing.T) {
	t.Parallel()

	t.Run("sessions.16 a message within 60 minutes of the last, after a run inside the growth limit and the ceiling, resumes the session", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2, "second")
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, "third")
	})

	t.Run("sessions.2 a message over 60 minutes after the last starts a new session", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		c := newChat(t, start(t, home, fake), fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		ageLastRun(t, home, 59*time.Minute)
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2, "second")
		ageLastRun(t, home, 61*time.Minute)
		newSession(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), "third")
	})

	t.Run("sessions.4 a message on a new local date in the bot's zone starts a new session", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		c := newChat(t, r, fake)
		// These zones are 25 hours apart, so at any moment their local dates differ.
		setZone := func(zone string) {
			if res := r.patch(t, r.bot, fmt.Sprintf(`{"timezone":%q}`, zone)); res.StatusCode != http.StatusOK {
				t.Fatalf("set zone %s: %d", zone, res.StatusCode)
			}
		}
		setZone("Pacific/Pago_Pago")

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2, "second")
		setZone("Pacific/Kiritimati")
		newSession(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), "third")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 2, "fourth")
	})

	t.Run("sessions.10 every engine reefd starts for a bot has auto-memory off: a chat run, a tidy run and a Send run", func(t *testing.T) {
		t.Parallel()
		claudeLine := func(t *testing.T, bin string) string {
			t.Helper()
			var lines []string
			for _, p := range processes(t, bin) {
				if strings.Contains(p, filepath.Join(bin, "claude")+" ") {
					lines = append(lines, p)
				}
			}
			if len(lines) != 1 {
				t.Fatalf("%d claude processes under %s, want 1: %q", len(lines), bin, lines)
			}
			return lines[0]
		}
		off := `--settings {"autoMemoryEnabled":false}`

		t.Run("chat", func(t *testing.T) {
			t.Parallel()
			fake := fakeapi.New(t)
			fake.Queue(fakeapi.Reply{Text: "Long", Pause: make(chan struct{})})
			r := start(t, t.TempDir(), fake)
			r.send(t, "m1", "talk")
			answering(t, fake, 1)
			if line := claudeLine(t, r.bin); !strings.HasSuffix(line, off) {
				t.Errorf("a chat run's claude: %s, want it to end %s", line, off)
			}
		})

		t.Run("tidy", func(t *testing.T) {
			t.Parallel()
			b := newTidyBot(t)
			b.sleep(t)
			writeFile(t, b.shared("people.md"), _peopleHead+"- Ravi runs payments\n")
			b.fake.Queue(fakeapi.Reply{Text: "Tidying.", Pause: make(chan struct{})})
			b.rouse(t)
			answering(t, b.fake, 1)
			if line := claudeLine(t, b.r.bin); !strings.HasSuffix(line, off) {
				t.Errorf("a tidy run's claude: %s, want it to end %s", line, off)
			}
		})

		t.Run("send", func(t *testing.T) {
			t.Parallel()
			d := newDeck(t)
			c := newest(t, d.propose(t, sendCall(_ship)))
			d.fake.Queue(fakeapi.Reply{Text: "Sending.", Pause: make(chan struct{}), Tool: &fakeapi.ToolUse{
				ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: _shipOut}})
			go func() {
				res, err := d.r.client.Post(fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, c.ID),
					"application/json", strings.NewReader(`{"accept":true}`))
				if err == nil {
					_ = res.Body.Close()
				}
			}()
			answering(t, d.fake, 3)
			if line := claudeLine(t, d.r.bin); !strings.HasSuffix(line, off) {
				t.Errorf("a Send run's claude: %s, want it to end %s", line, off)
			}
		})
	})

	t.Run("sessions.9 after the persona changes the next message starts a new session", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2, "second")
		if res := r.patch(t, r.bot, `{"persona":"Plan the owner's week."}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		newSession(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), "third")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 2, "fourth")
	})

	t.Run("sessions.9 after the owner's name changes the next message starts a new session", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		setOwner := func(name string) {
			if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", fmt.Sprintf(`{"name":%q}`, name)); res.StatusCode != http.StatusNoContent {
				t.Fatalf("set owner %s: %d", name, res.StatusCode)
			}
		}
		setOwner("Xanthe")
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2, "second")
		setOwner("Zephyr")
		newSession(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), "third")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 2, "fourth")
	})

	t.Run("sessions.9 after a run whose connection needed sign-in the next message starts a new session", func(t *testing.T) {
		t.Parallel()
		r, fake, slack := startSlack(t, fakeslack.Config{})
		c := newChat(t, r, fake)

		// Slack rejects the run's token, so its session has no Slack tools: a resume would keep them
		// gone.
		slack.Revoke()
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		newSession(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), "second")
		r.signInSlack(t)
		newSession(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), "third")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 2, "fourth")
	})

	t.Run("sessions.5 after a failed run the next run starts a new session without its message", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		c.lose(t, "lost words")
		texts := c.ask(t, "third", fakeapi.Reply{Text: "Three."})
		newSession(t, texts, "third")
		if strings.Contains(texts[0], "lost words") {
			t.Errorf("the failed message is in the new session: %q", texts[0])
		}
	})

	t.Run("sessions.5 after a stopped run the next run starts a new session without its message", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		c.cut(t, "stopped words")
		texts := c.ask(t, "third", fakeapi.Reply{Text: "Three."})
		newSession(t, texts, "third")
		if strings.Contains(texts[0], "stopped words") {
			t.Errorf("the stopped message is in the new session: %q", texts[0])
		}
	})

	t.Run("sessions.5 after a run put back to wait the next run starts a new session without its message", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake, _retryEnv...), fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		c.hold(t, "waiting words")
		texts := c.ask(t, "third", fakeapi.Reply{Text: "Three."})
		newSession(t, texts, "third")
		if strings.Contains(texts[0], "waiting words") {
			t.Errorf("the waiting message is in the new session: %q", texts[0])
		}
	})

	t.Run("sessions.5 after a run cut off by a crash the next run starts a new session", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		fake.Queue(fakeapi.Reply{Text: "Half, then more", Pause: make(chan struct{})}, fakeapi.Reply{Text: "Two."})
		call := len(fake.Requests()) + 1
		r.send(t, "m2", "second")
		answering(t, fake, call)
		r.kill(t)

		start(t, home, fake).watch(t).until(t, "the retry commits", committed(4))
		reqs := fake.Requests()
		newSession(t, userTexts(t, reqs[len(reqs)-1]), "second")
	})

	t.Run("sessions.6 after a reefd restart the next message resumes the session", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		newSession(t, newChat(t, r, fake).ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		r.quit(t)

		c := newChat(t, start(t, home, fake), fake)
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2, "second")
	})

	t.Run("sessions.7 a new session's first message is <known>, the last 5 exchanges and [Now: …], then the message", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		if res := r.patch(t, r.bot, `{"timezone":"Asia/Kolkata"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("set zone: %d", res.StatusCode)
		}
		writeFile(t, filepath.Join(home, "memory", "me.md"),
			"# Me: who the owner is and how they like things\n- 2026-12-01: Likes short answers\n")
		writeFile(t, filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory", "progress", "p1.md"),
			"# Draft DM to Dana: on-call schedule\nHi Dana\n")
		c := newChat(t, r, fake)

		// Six exchanges: the new session after the wait recalls the last five.
		for i := 1; i <= 6; i++ {
			c.ask(t, fmt.Sprintf("q%d", i), fakeapi.Reply{Text: fmt.Sprintf("a%d", i)})
		}
		ageLastRun(t, home, 61*time.Minute)
		kolkata, _ := time.LoadLocation("Asia/Kolkata")
		const layout = "Mon, Jan 2, 2006, 15:04"
		before := time.Now().In(kolkata).Format(layout)
		texts := c.ask(t, "q7", fakeapi.Reply{Text: "a7"})
		after := time.Now().In(kolkata).Format(layout)

		want := func(clock string) string {
			return "<known>\n<file name=\"me.md\">\n# Me: who the owner is and how they like things\n" +
				"- 2026-12-01: Likes short answers\n</file>\n" +
				"Memory files (read with read_memory):\n" +
				"- done.md: Done: closed loops and how they closed\n" +
				"- loops.md: Loops: open promises and people waiting\n" +
				"- people.md: People: who's who and how to reach them\n" +
				"<progress>\nUnfinished work, one item each (read one with read_progress before acting on it):\n" +
				"- p1: Draft DM to Dana: on-call schedule\n</progress>" + r.artifactsBlock("Sam") + unusable("Sam", _allOff) + "\n</known>\n\n" +
				"<recent_chat>\nThe last messages of this chat:\n\n" +
				"Sam: q2\nYou: a2\n\nSam: q3\nYou: a3\n\nSam: q4\nYou: a4\n\nSam: q5\nYou: a5\n\nSam: q6\nYou: a6\n" +
				"</recent_chat>\n\n[Now: " + clock + " GMT+5:30 (Asia/Kolkata)]\nq7"
		}
		if len(texts) != 1 || (texts[0] != want(before) && texts[0] != want(after)) {
			t.Errorf("first message of the new session:\n%q\nwant:\n%q", texts, want(before))
		}
	})

	t.Run("sessions.21 a resumed session's message has the time its run starts, right before its words", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		if res := r.patch(t, r.bot, `{"timezone":"Asia/Kolkata"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("set zone: %d", res.StatusCode)
		}
		c := newChat(t, r, fake)
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")

		kolkata, _ := time.LoadLocation("Asia/Kolkata")
		want := func() string {
			return "[Now: " + time.Now().In(kolkata).Format("Mon, Jan 2, 2006, 15:04") + " GMT+5:30 (Asia/Kolkata)]\nsecond"
		}
		before := want()
		texts := c.ask(t, "second", fakeapi.Reply{Text: "Two."})
		if len(texts) != 2 || (texts[1] != before && texts[1] != want()) {
			t.Errorf("the resumed session's messages: %q, want the second %q", texts, before)
		}
	})

	t.Run("sessions.22 a message a limit held for hours has the time it was sent, and the next one has none", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake, append(_retryEnv,
			"ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		if res := r.patch(t, r.bot, `{"timezone":"Asia/Kolkata"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("set zone: %d", res.StatusCode)
		}
		feed := r.watch(t)
		fake.Queue(rateLimited(3*time.Second), fakeapi.Reply{Text: "Set."}, fakeapi.Reply{Text: "Hi."})
		r.send(t, "m1", "remind me in 30 minutes to call Priya")
		feed.until(t, "the message waits for the reset", waiting)
		sent := time.Now().Add(-3 * time.Hour)
		if _, err := openDB(t, home).Exec("UPDATE events SET created_at = ?", sent.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		feed.until(t, "the held message is answered", committed(2))
		r.send(t, "m2", "thanks")
		feed.until(t, "the next one is answered", committed(4))

		kolkata, _ := time.LoadLocation("Asia/Kolkata")
		want := "(Asia/Kolkata)]\\n[Sent: " + sent.In(kolkata).Format("Mon, Jan 2, 2006, 15:04") +
			" GMT+5:30 (Asia/Kolkata). Times in it count from then]\\nremind me in 30 minutes to call Priya"
		requests := fake.Requests()
		if got := string(requests[len(requests)-2]); !strings.Contains(got, want) {
			t.Errorf("the held message's request has no %q", want)
		}
		if got := string(requests[len(requests)-1]); !strings.Contains(got, `(Asia/Kolkata)]\nthanks`) {
			t.Error("the next message doesn't follow [Now: …] directly")
		}
	})

	t.Run("sessions.8 a resumed run names a memory file changed since its session saw it, another bot's write included", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		other := newChat(t, r.as(r.create(t, "Second")), fake)
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: "toolu_other", Name: "mcp__memory__remember", Input: `{"file":"people.md","line":"Tomas Ruiz leads infra"}`}})
		other.ask(t, "note this", fakeapi.Reply{Text: "Noted."})

		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2,
			"<known>\nChanged since you last saw them: people.md. This copy replaces the earlier one; "+
				"read a changed file again before relying on what you read before:\n"+
				_starterKnown+r.artifactsBlock("")+unusable("", _allOff)+"\n</known>\n\nsecond")

		// The bot's own write is in its session already, and people.md was named once.
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: "toolu_own", Name: "mcp__memory__remember", Input: `{"file":"loops.md","line":"Reply to Dana"}`}})
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, "third")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 4, "fourth")

		writeFile(t, filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory", "progress", "p1.md"),
			"# Draft DM to Dana\nHi\n")
		resumed(t, c.ask(t, "fifth", fakeapi.Reply{Text: "Five."}), 5,
			"<known>\nChanged since you last saw them: progress/p1.md. This copy replaces the earlier one; "+
				"read a changed file again before relying on what you read before:\n"+
				_starterKnown+"\n<progress>\nUnfinished work, one item each (read one with read_progress "+
				"before acting on it):\n- p1: Draft DM to Dana\n</progress>"+r.artifactsBlock("")+unusable("", _allOff)+"\n</known>\n\nfifth")
	})

	t.Run("sessions.8 a resumed run still names a file another bot wrote during the run that wrote it too", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		other := newChat(t, r.as(r.create(t, "Second")), fake)
		c := newChat(t, r, fake)
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")

		// The bot's run holds its tool call until the second bot has written people.md, then writes
		// the same file.
		release := make(chan struct{})
		write := func(id, line string) fakeapi.Reply {
			save := remember("people.md", line)
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: save.name, Input: save.input}}
		}
		held := write("toolu_own", "Dana Li is on call")
		held.Pause = release
		fake.Queue(held, write("toolu_other", "Tomas Ruiz leads infra"), fakeapi.Reply{Text: "Noted."},
			fakeapi.Reply{Text: "Done."})
		c.sent++
		c.msgs += 2
		r.send(t, fmt.Sprintf("m%d", c.sent), "note this")
		for end := time.Now().Add(15 * time.Second); len(fake.Requests()) < 2; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the bot's run made no model call")
			}
		}
		other.send(t, "note this too")
		close(release)
		c.feed.until(t, "the bot's run commits", committed(c.msgs))

		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3,
			"<known>\nChanged since you last saw them: people.md. This copy replaces the earlier one; "+
				"read a changed file again before relying on what you read before:\n"+
				_starterKnown+r.artifactsBlock("")+unusable("", _allOff)+"\n</known>\n\nthird")
	})

	const changedKnown = "<known>\nChanged since you last saw them: skills, routines, cards, Slack links and " +
		"what you can't use now. This copy replaces the earlier one; read a changed file again before relying on what " +
		"you read before:\n"
	// samChat has a fake Slack, signed in, for each slack.
	samChat := func(t *testing.T, slack ...fakeslack.Config) (*reefd, *fakeapi.Server, *chat) {
		t.Helper()
		fake := fakeapi.New(t)
		for _, cfg := range slack {
			newSlack(t, fake, cfg)
		}
		r := start(t, t.TempDir(), fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		return r, fake, newChat(t, r, fake)
	}

	t.Run("sessions.13 a resumed run gets <known> again, with a routine made since its session saw it", func(t *testing.T) {
		t.Parallel()
		r, _, c := samChat(t)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		rt := r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: "Read #eng."})
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2,
			changedKnown+_starterKnown+r.artifactsBlock("Sam")+unusable("Sam", _allOff)+"\n<timers>\nRoutines (change with set_routine):\n"+
				fmt.Sprintf("- r%d Morning brief, weekdays 08:30\n", rt.ID)+"</timers>\n</known>\n\nsecond")
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, "third")
	})

	t.Run("sessions.13 a resumed run gets <known> again, with a card the last run proposed", func(t *testing.T) {
		t.Parallel()
		r, fake, c := samChat(t, fakeslack.Config{})
		// After an outside read a me.md change waits on a card.
		r.connect(t, `["slack"]`)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		coffee := remember("me.md", "Prefers coffee")
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_read", Name: "mcp__slack__slack_read_channel",
			Input: `{"channel_id":"eng"}`}},
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_me", Name: coffee.name, Input: coffee.input}})
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Got it."}), 2, "second")
		day := time.Now().UTC().Format(time.DateOnly)
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3,
			changedKnown+_starterKnown+r.artifactsBlock("Sam")+unusable("Sam", _gitHubOut+_codingOff+_webOff)+
				"\nSlack links: https://example.slack.com/archives/<channel id>/p<ts without the dot>\n<cards>\nWaiting for an answer: don't propose "+
				"these again.\n- card waiting for Sam's answer since "+day+`: change me.md to "Prefers coffee"`+
				"\n</cards>\n</known>\n\nthird")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 4, "fourth")
	})
	// calls is a reply whose model call used n input tokens in all: the three kinds add up, and a sum
	// that drops one of them is off by its share.
	calls := func(text string, n int) fakeapi.Reply {
		return fakeapi.Reply{Text: text, Usage: map[string]int{"input_tokens": n / 5,
			"cache_read_input_tokens": n / 2, "cache_creation_input_tokens": n - n/5 - n/2}}
	}
	readMemory := func(n int) fakeapi.Reply {
		r := calls("", n)
		r.Tool = &fakeapi.ToolUse{ID: "toolu_big", Name: "mcp__memory__read_memory", Input: `{"file":"loops.md"}`}
		return r
	}

	t.Run("sessions.14 a session starts anew when its last call is over 35,000 tokens past its first call", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)

		// The first run's first call, 10,000, is the base; its last call, 20,000, is not.
		fake.Queue(readMemory(10_000))
		newSession(t, c.ask(t, "first", calls("One.", 20_000)), "first")
		// 45,000 is the base plus 35,000, and the base stays the first run's: a base moved to this
		// run's first call would let the next run grow by 35,000 more.
		resumed(t, c.ask(t, "second", calls("Two.", 45_000)), 2, "second")
		resumed(t, c.ask(t, "third", calls("Three.", 45_001)), 3, "third")
		newSession(t, c.ask(t, "fourth", calls("Four.", 1_000)), "fourth")
		resumed(t, c.ask(t, "fifth", calls("Five.", 1_000)), 2, "fifth")
	})

	t.Run("sessions.14 a session's size is its last call, though an earlier call of the run was larger", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)

		newSession(t, c.ask(t, "first", calls("One.", 10_000)), "first")
		// 50,000 is over the base plus 35,000, but the run ends on a call of 20,000.
		fake.Queue(readMemory(50_000))
		resumed(t, c.ask(t, "second", calls("Two.", 20_000)), 2, "second")
		resumed(t, c.ask(t, "third", calls("Three.", 20_000)), 3, "third")
	})

	t.Run("sessions.15 a session starts anew when its last call is over 80,000 tokens, however little it has grown", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)

		newSession(t, c.ask(t, "first", calls("One.", 60_000)), "first")
		resumed(t, c.ask(t, "second", calls("Two.", 80_000)), 2, "second")
		resumed(t, c.ask(t, "third", calls("Three.", 80_001)), 3, "third")
		newSession(t, c.ask(t, "fourth", calls("Four.", 1_000)), "fourth")
	})

	t.Run("sessions.17 a new session has the last 10 exchanges when the last run ended under 15 minutes ago, else 5", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		seedChat(t, home, r.bot, 10)
		c := newChat(t, r, fake)
		recent := func(texts []string, lines string) {
			t.Helper()
			want := "<recent_chat>\nThe last messages of this chat:\n\n" + lines + "\n</recent_chat>\n\n"
			if len(texts) != 1 || !strings.Contains(texts[0], want) {
				t.Errorf("first message %q lacks %q", texts, want)
			}
		}
		// seeded are the seeded exchanges from the nth on: their Say is the message id.
		seeded := func(from int) string {
			var lines []string
			for i := from; i <= 10; i++ {
				lines = append(lines, fmt.Sprintf("Sam: m%d\nYou: Answer %03d", i, i))
			}
			return strings.Join(lines, "\n\n")
		}

		// The seeded chat ended an hour ago. Each run is over the ceiling, so the next is a new session.
		recent(c.ask(t, "q1", calls("a1", 80_001)), seeded(6))
		recent(c.ask(t, "q2", calls("a2", 80_001)), seeded(2)+"\n\nSam: q1\nYou: a1")
		ageLastRun(t, home, 15*time.Minute)
		recent(c.ask(t, "q3", calls("a3", 1_000)), seeded(8)+"\n\nSam: q1\nYou: a1\n\nSam: q2\nYou: a2")
	})
	// told scripts a routine run that tells the owner text, and returns the line the next resumed
	// run's <since_last_turn> holds for it.
	told := func(fake *fakeapi.Server, text string) string {
		tool := notify("toolu_notify", text, "[]")
		fake.Queue(fakeapi.Reply{Tool: &tool}, fakeapi.Reply{Text: "That is everything."})
		return "<since_last_turn>\nPosted in this chat since your last turn:\n\n(Routine \"Morning brief\")\nYou: " +
			text + "\n</since_last_turn>\n\n"
	}
	morning := api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: "Read #eng."}

	t.Run("sessions.11 a routine's brief posted between two resumed messages is in the next run's prompt, once", func(t *testing.T) {
		t.Parallel()
		r, fake, c := samChat(t)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		rt := r.newRoutine(t, morning)
		since := told(fake, "Two PRs wait for you.")
		r.runNow(t, rt.ID)
		c.feed.until(t, "the brief shows", hasBriefs(1))
		c.msgs++

		// <known> changed with the routine, so the prompt has both: <known>, then the brief, then the message.
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), 2,
			changedKnown+_starterKnown+r.artifactsBlock("Sam")+unusable("Sam", _allOff)+"\n<timers>\nRoutines (change with set_routine):\n"+
				fmt.Sprintf("- r%d Morning brief, weekdays 08:30\n", rt.ID)+"</timers>\n</known>\n\n"+since+"second")
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, "third")
	})

	t.Run("sessions.11 a brief is in the next run's prompt when the bot with the highest outbox ids was deleted meanwhile", func(t *testing.T) {
		t.Parallel()
		r, fake, c := samChat(t)
		rt := r.newRoutine(t, morning)
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")

		scout := r.as(r.create(t, "Scout"))
		other := newChat(t, scout, fake)
		other.ask(t, "hello", fakeapi.Reply{Text: "Hi."})
		other.ask(t, "again", fakeapi.Reply{Text: "Hi again."})

		// The run is built while Scout's rows hold the highest ids; Scout goes before it commits.
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "Two.", Pause: release})
		call := len(fake.Requests()) + 1
		c.sent++
		c.msgs += 2
		r.send(t, fmt.Sprintf("m%d", c.sent), "second")
		answering(t, fake, call)
		if res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, scout.bot), ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		close(release)
		c.feed.until(t, "the run commits", committed(c.msgs))

		since := told(fake, "Two PRs wait for you.")
		r.runNow(t, rt.ID)
		c.feed.until(t, "the brief shows", hasBriefs(1))
		c.msgs++
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, since+"third")
	})
	t.Run("sessions.12 a brief committed while a chat run's engine works is in the run after it", func(t *testing.T) {
		t.Parallel()
		r, fake, c := samChat(t)
		rt := r.newRoutine(t, morning)
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")

		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "Two.", Pause: release})
		call := len(fake.Requests()) + 1
		c.sent++
		c.msgs += 2
		r.send(t, fmt.Sprintf("m%d", c.sent), "second")
		answering(t, fake, call)
		since := told(fake, "Two PRs wait for you.")
		r.runNow(t, rt.ID)
		c.feed.until(t, "the brief shows while the run works", func(s api.Snapshot) bool {
			return s.Running != nil && len(briefs(s)) == 1
		})
		c.msgs++
		close(release)
		c.feed.until(t, "the run commits", committed(c.msgs))
		resumed(t, userTexts(t, fake.Requests()[call-1]), 2, "second") // without the brief

		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, since+"third")
	})
	t.Run("sessions.18 a chat run's token counts and its place in its session are stored", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		c := newChat(t, start(t, home, fake), fake)

		// Two model calls, then one: the counts are the run's alone, and each call adds 1 output token.
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_loops", Name: "mcp__memory__read_memory",
			Input: `{"file":"loops.md"}`}, Usage: map[string]int{"input_tokens": 100, "cache_creation_input_tokens": 200}})
		c.ask(t, "first", fakeapi.Reply{Text: "One.", Usage: map[string]int{
			"input_tokens": 3, "cache_read_input_tokens": 400, "cache_creation_input_tokens": 5}})
		c.ask(t, "second", fakeapi.Reply{Text: "Two.", Usage: map[string]int{
			"input_tokens": 7, "cache_read_input_tokens": 9_000, "cache_creation_input_tokens": 11}})

		got := column(t, home, `SELECT input_tokens || ' ' || cache_read_tokens || ' ' || cache_creation_tokens ||
			' ' || output_tokens || ' ' || turn_no FROM runs WHERE kind = 'chat' ORDER BY id`)
		if want := []string{"103 400 205 2 1", "7 9000 11 1 2"}; !slices.Equal(got, want) {
			t.Errorf("input, cache read, cache creation, output tokens and turn %q, want %q", got, want)
		}
	})

	t.Run("sessions.19 a resumed run that read nothing from the prompt cache writes a warning to reefd.log", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		c := newChat(t, start(t, home, fake), fake)
		warned := func() []string {
			logged, err := os.ReadFile(filepath.Join(home, "logs", "reefd.log"))
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, line := range strings.Split(string(logged), "\n") {
				if strings.Contains(line, "resumed run read nothing from the prompt cache") {
					out = append(out, line[strings.LastIndex(line, " turn="):])
				}
			}
			return out
		}

		// A new session has no cache to read from, so its first run says nothing.
		c.ask(t, "first", fakeapi.Reply{Text: "One."})
		if got := warned(); len(got) != 0 {
			t.Errorf("warnings after a new session's run %q, want none", got)
		}
		c.ask(t, "second", fakeapi.Reply{Text: "Two."})
		c.ask(t, "third", fakeapi.Reply{Text: "Three.", Usage: map[string]int{"cache_read_input_tokens": 5_000}})
		if got, want := warned(), []string{" turn=2"}; !slices.Equal(got, want) {
			t.Errorf("warnings after the second and third runs %q, want %q", got, want)
		}
		// A resumed run that failed before its first model call used nothing, so it has nothing to warn about.
		c.lose(t, "fourth")
		if got, want := warned(), []string{" turn=2"}; !slices.Equal(got, want) {
			t.Errorf("warnings after a resumed run that made no model call %q, want %q", got, want)
		}
	})
	t.Run("sessions.20 a failed run's token counts and its place in its session are stored too", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		c := newChat(t, r, fake)

		c.ask(t, "first", fakeapi.Reply{Text: "One."})
		look := fakeapi.ToolUse{ID: "toolu_look", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
		fake.Queue(fakeapi.Reply{Tool: &look, Usage: map[string]int{
			"input_tokens": 70, "cache_read_input_tokens": 8_000, "cache_creation_input_tokens": 30}},
			fakeapi.Reply{Status: http.StatusForbidden})
		c.sent++
		c.msgs++
		r.send(t, fmt.Sprintf("m%d", c.sent), "second")
		c.feed.until(t, "the run fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == c.msgs && s.Messages[c.msgs-1].Status == api.StatusFailed
		})

		got := column(t, home, `SELECT input_tokens || ' ' || cache_read_tokens || ' ' || cache_creation_tokens ||
			' ' || output_tokens || ' ' || turn_no FROM runs WHERE kind = 'chat' AND error IS NOT NULL`)
		if want := []string{"70 8000 30 1 2"}; !slices.Equal(got, want) {
			t.Errorf("input, cache read, cache creation, output tokens and turn %q, want %q", got, want)
		}
	})
}
