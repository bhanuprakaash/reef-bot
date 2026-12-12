package e2e

import (
	"fmt"
	"math"
	"net/http"
	"path/filepath"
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

	t.Run("sessions.1 a message within 60 minutes of the last, after a small run, resumes the session", func(t *testing.T) {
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

	t.Run("sessions.3 after a run whose last model call was over 40k tokens the next message starts a new session", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		c := newChat(t, start(t, t.TempDir(), fake), fake)
		// Input, cache reads and cache writes all count: 1 + 20000 + 19998 is 39999. In over any two of
		// them stay under 40k, so a sum that drops one term misses it.
		under := fakeapi.Reply{Text: "One.", Usage: map[string]int{
			"cache_read_input_tokens": 20_000, "cache_creation_input_tokens": 19_998}}
		over := fakeapi.Reply{Text: "Two.", Usage: map[string]int{
			"input_tokens": 14_000, "cache_read_input_tokens": 13_000, "cache_creation_input_tokens": 13_500}}

		newSession(t, c.ask(t, "first", under), "first")
		resumed(t, c.ask(t, "second", over), 2, "second")
		newSession(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), "third")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 2, "fourth")

		// A run's size is its last model call: a first call over 40k and a last one under it resumes.
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: "toolu_big", Name: "mcp__memory__read_memory", Input: `{"file":"loops.md"}`,
		}, Usage: over.Usage})
		resumed(t, c.ask(t, "fifth", fakeapi.Reply{Text: "Five."}), 3, "fifth")
		resumed(t, c.ask(t, "sixth", fakeapi.Reply{Text: "Six."}), 4, "sixth")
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
		r, fake, slack := startSlack(t, fakeslack.Config{NeedsAuth: true})
		c := newChat(t, r, fake)

		// Slack stays signed out, so the run sends the same system prompt and tools as the last, which
		// had no Slack tools: a resume would keep them gone.
		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		newSession(t, c.ask(t, "second", fakeapi.Reply{Text: "Two."}), "second")
		slack.SignIn(t)
		r.connections(t, http.MethodPost)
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
				"- p1: Draft DM to Dana: on-call schedule\n</progress>" + r.artifactsBlock("Sam") + "\n</known>\n\n" +
				"<recent_chat>\nThe last messages of this chat:\n\n" +
				"Sam: q2\nYou: a2\n\nSam: q3\nYou: a3\n\nSam: q4\nYou: a4\n\nSam: q5\nYou: a5\n\nSam: q6\nYou: a6\n" +
				"</recent_chat>\n\n[Now: " + clock + " GMT+5:30 (Asia/Kolkata)]\nq7"
		}
		if len(texts) != 1 || (texts[0] != want(before) && texts[0] != want(after)) {
			t.Errorf("first message of the new session:\n%q\nwant:\n%q", texts, want(before))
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
				_starterKnown+r.artifactsBlock("")+"\n</known>\n\nsecond")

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
				"before acting on it):\n- p1: Draft DM to Dana\n</progress>"+r.artifactsBlock("")+"\n</known>\n\nfifth")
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
				_starterKnown+r.artifactsBlock("")+"\n</known>\n\nthird")
	})

	const changedKnown = "<known>\nChanged since you last saw them: skills, routines, cards, Slack links and " +
		"GitHub settings. This copy replaces the earlier one; read a changed file again before relying on what " +
		"you read before:\n"
	samChat := func(t *testing.T) (*reefd, *fakeapi.Server, *chat) {
		t.Helper()
		fake := fakeapi.New(t)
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
			changedKnown+_starterKnown+r.artifactsBlock("Sam")+"\n<timers>\nRoutines (change with set_routine):\n"+
				fmt.Sprintf("- r%d Morning brief, weekdays 08:30\n", rt.ID)+"</timers>\n</known>\n\nsecond")
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3, "third")
	})

	t.Run("sessions.13 a resumed run gets <known> again, with a card the last run proposed", func(t *testing.T) {
		t.Parallel()
		r, fake, c := samChat(t)

		newSession(t, c.ask(t, "first", fakeapi.Reply{Text: "One."}), "first")
		coffee := remember("me.md", "Prefers coffee")
		fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_me", Name: coffee.name, Input: coffee.input}})
		resumed(t, c.ask(t, "second", fakeapi.Reply{Text: "Got it."}), 2, "second")
		day := time.Now().UTC().Format(time.DateOnly)
		resumed(t, c.ask(t, "third", fakeapi.Reply{Text: "Three."}), 3,
			changedKnown+_starterKnown+r.artifactsBlock("Sam")+"\n<cards>\nWaiting for an answer: don't propose "+
				"these again.\n- card waiting for Sam's answer since "+day+`: change me.md to "Prefers coffee"`+
				"\n</cards>\n</known>\n\nthird")
		resumed(t, c.ask(t, "fourth", fakeapi.Reply{Text: "Four."}), 4, "fourth")
	})
}
