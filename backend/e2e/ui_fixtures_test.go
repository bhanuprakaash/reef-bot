//go:build ui

package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// uiFixture is the data a UI flow finds besides its bot's replies.
type uiFixture struct {
	// seed runs once reefd has started, before the app opens.
	seed func(t *testing.T, r *reefd)
	// hook runs when the flow fetches REEF_HOOK?state=…, with the state it names.
	hook func(t *testing.T, r *reefd, state string)
}

// uiFixtures are the flows' fixtures, by id.
func uiFixtures() map[string]uiFixture {
	exec := func(t *testing.T, r *reefd, q string, args ...any) {
		t.Helper()
		if _, err := openDB(t, r.home).Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// chat gives the bot pairs owner messages, each with a reply: a chat taller than the screen;
	// more than 40 is more than a snapshot holds.
	chat := func(pairs int) func(*testing.T, *reefd) {
		return func(t *testing.T, r *reefd) { seedChat(t, r.home, r.bot, pairs) }
	}
	// wake makes the open chat read the database again: a write to the owner is a change it sees.
	wake := func(t *testing.T, r *reefd) {
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Errorf("PUT /api/owner: %d", res.StatusCode)
		}
	}
	// said gives the bot one owner message and its reply, as a run that answered it leaves them.
	said := func(message, reply string) func(*testing.T, *reefd) {
		return func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			exec(t, r, `UPDATE events SET payload = json_object('text', ?) WHERE source_id = 'm1'`, message)
			exec(t, r, `UPDATE outbox SET reply = ? WHERE prompt = 'm1'`, reply)
		}
	}
	// spent is a run of the seeded bot today that cost 0.42.
	spent := func(t *testing.T, r *reefd) {
		now := time.Now().UnixMilli()
		exec(t, r, `INSERT INTO runs (bot_id, started_at, ended_at, kind, usd)
			VALUES (?, ?, ?, 'chat', ?)`, r.bot, now, now, 0.42)
	}
	// tidied is the latest nightly tidy of three bots: Reef's ended well, Scout's failed, and Ada's
	// was rate-limited, so its run ended with the reason and its event waits, as Defer leaves them.
	tidied := func(t *testing.T, r *reefd) {
		now := time.Now().UnixMilli()
		for _, name := range []string{"Scout", "Ada"} {
			exec(t, r, `INSERT INTO bots (name, created_at) VALUES (?, ?)`, name, now)
		}
		ended := func(bot string, failure any) {
			exec(t, r, `INSERT INTO runs (bot_id, started_at, ended_at, error)
				SELECT id, ?, ?, ? FROM bots WHERE name = ?`, now-1, now, failure, bot)
			exec(t, r, `INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
				SELECT bot_id, 'timer', 'tidy', '{"kind":"system"}', id, ? FROM runs
				WHERE bot_id = (SELECT id FROM bots WHERE name = ?) ORDER BY id DESC LIMIT 1`, now, bot)
		}
		ended("Reef", nil)
		ended("Scout", "took too long")
		ended("Ada", "rate limited")
		exec(t, r, `UPDATE events SET run_id = NULL, not_before = ?
			WHERE bot_id = (SELECT id FROM bots WHERE name = 'Ada')`, now+3600*1000)
	}
	// memory puts these files in the seeded bot's memory folder.
	memory := func(files map[string]string) func(*testing.T, *reefd) {
		return func(t *testing.T, r *reefd) {
			for name, body := range files {
				writeFile(t, filepath.Join(r.home, "bots", strconv.FormatInt(r.bot, 10), "memory", filepath.FromSlash(name)), body)
			}
		}
	}
	loops := map[string]string{
		"loops.md": "# Loops: open promises and people waiting\n\n- 2026-12-01 Sam Kumar waits on the on-call swap\n",
		"done.md":  "# Done: closed loops and how they closed\n\n- 2026-12-02 Sent Priya the Q4 numbers\n",
	}
	// me is me.md with one line under its head.
	me := func(t *testing.T, r *reefd, line string) {
		writeFile(t, filepath.Join(r.home, "memory", "me.md"), _meHead+"- "+line+"\n")
	}
	// stacked has me.md with the line a stacked flow's second change replaces.
	stacked := func(t *testing.T, r *reefd) { me(t, r, "Reviews PRs at 9") }
	running := func(t *testing.T, r *reefd) {
		now := time.Now().UnixMilli()
		exec(t, r, `INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch,
			base, created_at, updated_at, last_event_at) VALUES ('jabc124', ?, 'k1', 'explore',
			'{"goal":"How late runs are skipped"}', '/tmp/x', 'running', '', '', ?, ?, ?)`, r.bot, now, now, now)
	}
	return map[string]uiFixture{
		"look.1": {seed: said("hello", "Hi.")},
		"bots.40": {
			seed: said("Anything new?", "# Today\n\nSee **the** [Slack message](https://acme.slack.com/archives/C1/p1) and `main`:\n\n"+
				"- [x] one\n- two\n\n| a | b |\n|---|---|\n| 2 * 3 | snake_case <b> |"),
			hook: func(t *testing.T, r *reefd, state string) {
				reply := map[string]string{
					"long": strings.Repeat(">", 6000),
					"link": "See [the report](https://example.com/" + strings.Repeat("a", 600) + ") today.",
				}[state]
				if reply == "" {
					reply = "---"
				}
				exec(t, r, `UPDATE outbox SET reply = ? WHERE bot_id = (SELECT min(bot_id) FROM outbox)`, reply)
				wake(t, r)
			},
		},
		"chat.79": {seed: said("Who needs me?", "Sam asked in [the deploy thread](https://acme.slack.com/archives/C1/p1), and "+
			"[the docs](https://notslack.com/slack.com/) changed. Review [the pull request](https://github.com/acme/payments-api/pull/41), "+
			"not [the mirror](https://notgithub.com/github.com/). Or [mail Sam](mailto:sam@example.com).")},
		"chat.35": {seed: said("**plain** from me", "Here is **bold**, *italic* and `inline code`.\n"+
			"See [the docs](https://example.com/docs), [plain http](http://example.com/plain), [mail Sam](mailto:sam@example.com), [this](javascript:alert(1)) or [that](example.com).\n\n"+
			"Hard  \nbreak\n\n"+
			"- first bullet\n- second bullet\n\n1. step one\n2. step two\n\n> a quoted line\n\n"+
			"```go\nfmt.Println(\"fenced\")\n```\n\n"+
			"# Not a heading\n\n| Attempt | Wait |\n|---|---|\n| 1 | `2 s` |\n\nhttps://example.com/bare ~approx~ <b>raw</b> <img src=x onerror=alert(1)>")},
		"chat.48": {seed: said("draft it", "Draft below\n\n---\n\nHi team\n---\nThanks\n\n***\n\nBye\n\n___\n\nEnd")},
		"chat.36": {seed: chat(30)},
		"chat.49": {seed: chat(30)},
		"chat.80": {seed: said("What happened?", strings.Repeat("A long answer that wraps over more lines in a narrow chat. ", 50))},
		"chat.37": {seed: chat(30)},
		"chat.38": {
			seed: chat(30),
			// A card that follows no message, as a timer run's does, then a change that wakes the
			// open chat: the card is all the new snapshot holds.
			hook: func(t *testing.T, r *reefd, _ string) {
				now := time.Now().UnixMilli()
				exec(t, r, `INSERT INTO runs (bot_id, started_at, ended_at) VALUES (?, ?, ?)`, r.bot, now, now)
				exec(t, r, `INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
					SELECT bot_id, 'timer', 'alone', '{}', id, ? FROM runs WHERE bot_id = ? ORDER BY id DESC LIMIT 1`, now, r.bot)
				exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'send', 'alone', 'Later', 'pending', ?, ? FROM events
					WHERE bot_id = ? AND source = 'timer' AND source_id = 'alone'`, now, now, r.bot)
				if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
					t.Errorf("PUT /api/owner: %d", res.StatusCode)
				}
			},
		},
		"chat.39":  {seed: chat(50)},
		"chat.40":  {seed: chat(50)},
		"chat.42":  {seed: chat(50)},
		"chat.46":  {seed: chat(50)},
		"chat.47":  {seed: chat(50)},
		"chat.68":  {seed: chat(50)},
		"chat.72":  {seed: chat(20)},
		"cards.21": {seed: stacked},
		"cards.22": {seed: stacked},
		"cards.24": {seed: stacked},
		"cards.34": {seed: stacked},
		// The hook with no state is a bot rewriting me.md. A write is a temp file renamed over it:
		// a folder in the temp file's place fails the write until it is taken away.
		"cards.23": {
			seed: stacked,
			hook: func(t *testing.T, r *reefd, state string) {
				tmp := filepath.Join(r.home, "memory", "me.md.tmp")
				switch state {
				case "break":
					if err := os.Mkdir(tmp, 0o700); err != nil {
						t.Error(err)
					}
				case "mend":
					if err := os.Remove(tmp); err != nil {
						t.Error(err)
					}
				default:
					me(t, r, "Reviews PRs at noon")
				}
			},
		},
		"cards.5": {seed: func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			// A send the click left unsure: reefd stopped before Slack answered.
			exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, channel, label, text, state,
				result, created_at, updated_at) SELECT bot_id, run_id, id, 'send', 'unsure', 'eng', 'Eng team',
				'Shipping 4.2 today', 'unsure', 'the send run ended before Slack answered; check Slack',
				created_at + 500, created_at + 600 FROM events WHERE source_id = 'm1'`)
		}},
		"chat.41": {seed: func(t *testing.T, r *reefd) {
			chat(50)(t, r)
			// Past the snapshot's window: a notice and an ended card after m15, a pending card, and a
			// setup question after the reply to m16, which m17 answers.
			for _, q := range []string{
				`INSERT INTO notices (run_id, after_event, tool, file, created_at)
					SELECT run_id, id, 'remember', 'people.md', created_at + 500 FROM events WHERE source_id = 'm15'`,
				`INSERT INTO cards (bot_id, run_id, after_event, kind, key, label, text, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'send', 'ended', 'Sam Lee', 'Hi Sam', 'done', created_at + 500, created_at + 600
					FROM events WHERE source_id = 'm15'`,
				`INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'send', 'waiting', 'Later', 'pending', created_at + 500, created_at + 500
					FROM events WHERE source_id = 'm15'`,
				`INSERT INTO questions (run_id, question, options, n, total, created_at)
					SELECT run_id, 'Which tool?', '["a","b"]', 1, 2, created_at + 500 FROM events WHERE source_id = 'm16'`,
			} {
				exec(t, r, q)
			}
		}},
		// An ended card past the window whose change is recent, so the snapshot holds it: it waits
		// for its message, m15, to load.
		"chat.61": {seed: func(t *testing.T, r *reefd) {
			chat(50)(t, r)
			exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, label, text, state, created_at, updated_at)
				SELECT bot_id, run_id, id, 'send', 'dropped', 'Sam Lee', 'Hi Sam', 'discarded', created_at + 500, ?
				FROM events WHERE source_id = 'm15'`, time.Now().UnixMilli())
			// A tidy's me.md change, approved: its run left no reply, so it follows no message.
			now := time.Now().UnixMilli()
			exec(t, r, `INSERT INTO runs (bot_id, kind, started_at, ended_at) VALUES (?, 'timer', ?, ?)`, r.bot, now, now)
			exec(t, r, `INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
				SELECT bot_id, 'timer', 'tidy', '{}', id, ? FROM runs WHERE bot_id = ? ORDER BY id DESC LIMIT 1`, now, r.bot)
			exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
				SELECT bot_id, run_id, id, 'memory', 'tidy', 'Likes oat milk', 'done', ?, ? FROM events
				WHERE bot_id = ? AND source_id = 'tidy'`, now, now, r.bot)
		}},
		// After m15 a pending card, then an ended one that only the older page holds.
		"chat.62": {seed: func(t *testing.T, r *reefd) {
			chat(50)(t, r)
			for _, q := range []string{
				`INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'send', 'waiting', 'Later', 'pending', created_at + 500, created_at + 500
					FROM events WHERE source_id = 'm15'`,
				`INSERT INTO cards (bot_id, run_id, after_event, kind, key, label, text, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'send', 'ended', 'Sam Lee', 'Hi Sam', 'done', created_at + 500, created_at + 600
					FROM events WHERE source_id = 'm15'`,
			} {
				exec(t, r, q)
			}
		}},
		// An answered card after m45. The hook adds 42 messages, so the window moves past m45, and
		// ends the card before the new window: the snapshot no longer has it.
		"chat.63": {
			seed: func(t *testing.T, r *reefd) {
				chat(50)(t, r)
				exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, label, text, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'send', 'answered', 'Sam Lee', 'Hi Sam', 'answered', created_at + 500, created_at + 500
					FROM events WHERE source_id = 'm45'`)
			},
			hook: func(t *testing.T, r *reefd, _ string) {
				base := time.Now().Add(-10 * time.Minute).UnixMilli()
				for i := 1; i <= 21; i++ {
					at := base + int64(2*i)*1000
					exec(t, r, `INSERT INTO runs (bot_id, started_at, ended_at) VALUES (?, ?, ?)`, r.bot, at, at+900)
					exec(t, r, `INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
						SELECT ?, 'chat', ?, ?, id, ? FROM runs WHERE bot_id = ? ORDER BY id DESC LIMIT 1`,
						r.bot, fmt.Sprintf("n%d", i), fmt.Sprintf(`{"text":"New %03d"}`, i), at, r.bot)
					exec(t, r, `INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at)
						SELECT ?, id, ?, ?, '{}', ? FROM runs WHERE bot_id = ? ORDER BY id DESC LIMIT 1`,
						r.bot, fmt.Sprintf("n%d", i), fmt.Sprintf("Reply %03d", i), at+900, r.bot)
				}
				exec(t, r, `UPDATE cards SET state = 'done', updated_at = ? WHERE key = 'answered'`,
					time.Now().Add(-20*time.Minute).UnixMilli())
				wake(t, r)
			},
		},
		"timers.66": {seed: func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			exec(t, r, `INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'cancel_followup', 'skill review', created_at + 500 FROM events WHERE source_id = 'm1'`)
		}},
		"briefs.43": {seed: func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			exec(t, r, `INSERT INTO notices (run_id, after_event, tool, file, created_at)
				SELECT run_id, id, 'resolve_item', 'persona review. You said it''s done.', created_at + 500 FROM events WHERE source_id = 'm1'`)
		}},
		// A follow-up whose fire a rate limit put back, as Defer leaves it: no next time until it runs.
		"panel.7": {seed: func(t *testing.T, r *reefd) {
			now := time.Now()
			id := addFollowup(t, r.home, r.bot, "check-priya", "Did Priya reply?", now)
			exec(t, r, `UPDATE timers SET next_run_at = NULL WHERE id = ?`, id)
			exec(t, r, `INSERT INTO events (bot_id, source, source_id, payload, created_at, not_before)
				VALUES (?, 'timer', ?, json_object('timer', ?, 'kind', 'followup', 'name', 'check-priya'), ?, ?)`,
				r.bot, fmt.Sprintf("%d:%d", id, now.UnixMilli()), id, now.UnixMilli(), now.Add(time.Hour).UnixMilli())
		}},
		"chat.64": {seed: chat(40)},
		// Four other bots' runs hold every engine until the flow releases their replies.
		"chat.82": {seed: func(t *testing.T, r *reefd) {
			for i, id := range moreBots(t, r, 4)[1:] {
				r.as(id).send(t, "m1", fmt.Sprintf("zz-hold-%d", i))
			}
			answering(t, r.fake, 4)
		}},
		// A stale card after m1 and a running job: the controls that can fail are all there.
		"chat.70": {seed: func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, channel, label, text, state,
				created_at, updated_at) SELECT bot_id, run_id, id, 'send', 'old', 'eng', 'Eng team',
				'Shipping 4.2 today', 'stale', created_at + 500, created_at + 600 FROM events WHERE source_id = 'm1'`)
			running(t, r)
		}},
		// A notice on m15 and, once the hook adds it, a pending card after m50 with the same id.
		"chat.67": {
			seed: func(t *testing.T, r *reefd) {
				chat(50)(t, r)
				exec(t, r, `INSERT INTO notices (id, run_id, after_event, tool, file, created_at)
					SELECT 900, run_id, id, 'remember', 'people.md', created_at + 500 FROM events WHERE source_id = 'm15'`)
			},
			hook: func(t *testing.T, r *reefd, _ string) {
				now := time.Now().UnixMilli()
				exec(t, r, `INSERT INTO cards (id, bot_id, run_id, after_event, kind, key, channel, text, state, created_at, updated_at)
					SELECT 900, bot_id, run_id, id, 'send', 'edited', 'eng', 'Shipping 4.2 today', 'pending', ?, ?
					FROM events WHERE source_id = 'm50'`, now, now)
				wake(t, r)
			},
		},
		"cards.25": {seed: func(t *testing.T, r *reefd) {
			chat(50)(t, r)
			// Two me.md changes waiting after m15 and two after m16, past the snapshot's window.
			for _, after := range []string{"m15", "m16"} {
				for _, line := range []string{"Likes oat milk", "Prefers tea"} {
					exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, text,
						state, created_at, updated_at) SELECT bot_id, run_id, id, 'memory', ?, ?, 'pending',
						created_at + 500, created_at + 500 FROM events WHERE source_id = ?`, after+line, line, after)
				}
			}
		}},
		"jobs.82": {seed: func(t *testing.T, r *reefd) { seedJobs(t, r.home, r.bot, 130) }},
		// Claude Code has Slack and the bot's switch is off.
		"cards.60": {seed: func(t *testing.T, r *reefd) {
			r.connect(t, `[]`)
			r.web(t, true)
		}},
		"cards.50": {seed: func(t *testing.T, r *reefd) {
			// Priya's own name holds a comma, and so does the name of the DM with them.
			exec(t, r, `INSERT INTO slack_names (id, name) VALUES
				('U_SHAH', 'Shah, Priya'), ('D_SHAH', 'Bhanu; Shah, Priya'),
				('U_PSHAH', 'Shah, Priya'), ('D_PSHAH', 'Bhanu; Shah, Priya')`)
		}},
		"cards.77": {seed: func(t *testing.T, r *reefd) { r.connect(t, `[]`) }},
		"cards.56": {seed: func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			// After m1: a job card for each brief, in this order.
			for i, brief := range []string{
				`{"goal":"Ship the fix","repo":"app","kind":"code","ref":"release/4.2","check":["go test ./...","make lint"],"limits":{"minutes":60,"usd":5}}`,
				`{"goal":"Compare the fares","kind":"research","limits":{"usd":2.5}}`,
				`{"goal":"Read the logs","repo":"app","kind":"explore","limits":{"minutes":15}}`,
				`{"goal":"Tidy the readme","repo":"app","kind":"code"}`,
			} {
				exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, input, state, created_at, updated_at)
					SELECT bot_id, run_id, id, 'job', ?, json_extract(?, '$.goal'), json_object('brief', json(?)),
					'pending', created_at + 500, created_at + 500 FROM events WHERE source_id = 'm1'`,
					strconv.Itoa(i), brief, brief)
			}
		}},
		"jobs.62": {seed: func(t *testing.T, r *reefd) {
			chat(1)(t, r)
			// After m1: a pending follow-up to a research job and one to a code job, two the owner sent, the
			// first stored with no goal, and one that failed.
			const busy = "Job jabc126 is waiting for a slot with the owner's last message; send more once it runs."
			long := "Find the cheapest fares from Bangalore to Delhi, " + strings.Repeat("with and without a bag, ", 9)
			for i, c := range []struct{ kind, goal, text, state, result string }{
				{"research", long, "Also compare the prices", "pending", ""},
				{"code", "Fix the retry", "Also add a test", "pending", ""},
				{"", "", "Check the 2025 numbers too", "done", "Sent."},
				{"research", long, "And the hotels", "done", "Sent."},
				{"code", "Fix the retry", "And the docs", "failed", busy},
			} {
				exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, text, input, state, result, created_at, updated_at)
					SELECT bot_id, run_id, id, 'job', ?, ?, json_object('job', 'jabc125', 'kind', ?, 'goal', ?, 'events', json('[]')),
					?, ?, created_at + ?, created_at + 600 FROM events WHERE source_id = 'm1'`,
					fmt.Sprintf("f%d", i), c.text, c.kind, c.goal, c.state, c.result, 400+i)
			}
		}},
		"avatar.3": {seed: func(t *testing.T, r *reefd) {
			exec(t, r, `UPDATE settings SET value = 'kraken' WHERE key = 'owner_avatar'`)
		}},
		"chat.34": {seed: func(t *testing.T, r *reefd) {
			// A routine 10 minutes past its slot, a third of its interval: it fires at once, late.
			now := time.Now().UnixMilli()
			exec(t, r, `INSERT INTO timers (bot_id, kind, name, prompt, schedule, next_run_at,
				created_at, updated_at) VALUES (?, 'routine', 'Every thirty', 'Poll Slack.', 'every 30m', ?, ?, ?)`,
				r.bot, now-10*60*1000, now, now)
		}},
		// A copy from yesterday with one exchange, and one from before a restore two hours ago.
		"settings.40": {seed: func(t *testing.T, r *reefd) {
			dayCopy(t, r.home) // this start's copy, of a chat with nothing in it
			seedChat(t, r.home, r.bot, 1)
			copyDB(t, r.home, filepath.Join(r.home, "backups", "daily", "2000-01-01"), 24*time.Hour)
			ago := time.Now().Add(-2 * time.Hour)
			copyDB(t, r.home, filepath.Join(r.home, "backups", fmt.Sprintf("before-restore-%d", ago.UnixMilli())), 0)
		}},
		// A home too big to copy, its only copy one that can't be opened. reefd has quit, so the start
		// the flow asks for makes its daily copy anew.
		"settings.41": {seed: func(t *testing.T, r *reefd) {
			dayCopy(t, r.home)
			r.quit(t)
			daily := filepath.Join(r.home, "backups", "daily")
			if err := os.RemoveAll(daily); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(daily, "2000-01-01", "reef.db"), "no database")
			big := filepath.Join(r.home, "big")
			writeFile(t, big, "")
			if err := os.Truncate(big, 1<<43); err != nil { // sparse
				t.Fatal(err)
			}
		}},
		"settings.18": {seed: func(t *testing.T, r *reefd) {
			root := t.TempDir()
			seedRepo(t, r.home, "payments-api", filepath.Join(root, "payments-api"))
			seedRepo(t, r.home, "billing", filepath.Join(root, "billing"))
		}},
		// A job card waits after m1, with the crab and no Send button.
		"motion.3": {seed: func(t *testing.T, r *reefd) {
			running(t, r)
			chat(1)(t, r)
			exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, channel, text, input, state, created_at, updated_at)
				SELECT bot_id, run_id, id, 'job', 'start', 'payments-api', 'Fix the payments retry backoff',
				'{"brief":{"kind":"code","goal":"Fix the payments retry backoff"},"events":[],"repo":"payments-api","path":"/tmp/payments-api"}',
				'pending', created_at + 500, created_at + 500 FROM events WHERE source_id = 'm1'`)
		}},
		// The hook with state unsure ends the card the hook with no state made, as a send reefd stopped
		// on; either wakes the open chat.
		"motion.6": {
			seed: chat(1),
			hook: func(t *testing.T, r *reefd, state string) {
				if state == "unsure" {
					exec(t, r, `UPDATE cards SET state = 'unsure', updated_at = updated_at + 100 WHERE key = 'later'`)
				} else {
					exec(t, r, `INSERT INTO cards (bot_id, run_id, after_event, kind, key, channel, label, text, state,
						created_at, updated_at) SELECT bot_id, run_id, id, 'send', 'later', 'eng', 'Dana',
						'Ping Dana about the invoice', 'pending', created_at + 500, created_at + 500
						FROM events WHERE source_id = 'm1'`)
				}
				if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
					t.Errorf("PUT /api/owner: %d", res.StatusCode)
				}
			},
		},
		// The hook gives the routines Morning brief and Weekly review the outcomes of a fire at 9:02
		// and 9:01 in the bot's zone, then wakes the open page.
		"panel.4": {hook: func(t *testing.T, r *reefd, _ string) {
			zone, err := time.LoadLocation(_zone)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().In(zone)
			exec(t, r, `UPDATE timers SET last_outcome = 'told', last_outcome_at = ? WHERE name = 'Morning brief'`,
				time.Date(2025, 11, 3, 9, 2, 0, 0, zone).UnixMilli())
			exec(t, r, `UPDATE timers SET last_outcome = 'failed', last_outcome_at = ? WHERE name = 'Weekly review'`,
				time.Date(now.Year(), now.Month(), now.Day(), 9, 1, 0, 0, zone).UnixMilli())
			if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
				t.Errorf("PUT /api/owner: %d", res.StatusCode)
			}
		}},
		"settings.23": {seed: running},
		"settings.24": {seed: tidied},
		"usage.1":     {seed: spent},
		"usage.6": {seed: func(t *testing.T, r *reefd) {
			spent(t, r)
			// A job of the seeded bot today: its session cost 2.00, its verifier 0.50.
			now := time.Now().UnixMilli()
			exec(t, r, `INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch,
				base, usd, verifier_usd, created_at, updated_at, last_event_at, ended_at)
				VALUES ('jabc123', ?, 'k1', 'code', '{}', '/tmp/x', 'done', 'reef/jabc123', 'main', 2.00, 0.50, ?, ?, ?, ?)`,
				r.bot, now, now, now, now)
		}},
		"profile.7": {seed: memory(loops)},
		"skills.36": {seed: func(t *testing.T, r *reefd) {
			seedSkill(t, r.home, r.bot, "Bad_Name", "Not a valid name.", "Never listed.")
			writeFile(t, skillPath(r.home, r.bot, "no-skill-md", "notes.md"), "not a skill")
			seedSkill(t, r.home, r.bot, "standup", "Writes the standup.", "Three bullets.")
			writeFile(t, skillPath(r.home, r.bot, "standup#old", "notes.md"), "not a skill")
			now := time.Now().UnixMilli()
			exec(t, r, `INSERT INTO timers (bot_id, kind, name, prompt, schedule, next_run_at, created_at,
				updated_at, skills) VALUES (?, 'routine', 'Morning brief', 'Read #eng.', 'weekdays 08:30', ?, ?, ?,
				'["no-skill-md"]')`, r.bot, now+24*3600*1000, now, now)
		}},
		"memory.26": {seed: memory(loops)},
		"memory.25": {seed: memory(map[string]string{
			"loops.md":           loops["loops.md"],
			"done.md":            "# Done: closed loops and how they closed\n\n- 2026-12-02 Sent Priya the Q4 numbers\n- 2026-12-03 Replied to Dana\n",
			"progress/dm-sam.md": "# Draft DM to Sam Kumar\n\nHi Sam, the on-call swap is on for Monday.\n",
			"done/2026-10.md":    "# Done in 2026-10\n\n- 2026-10-04 Booked the offsite\n",
		})},
		// 25 messages and replies, the 24th reply asked a setup question that the 25th message
		// answered: the question is in the last 40 and an older page is above it.
		"setup.21": {seed: func(t *testing.T, r *reefd) {
			chat(25)(t, r)
			exec(t, r, `INSERT INTO questions (run_id, question, options, answer, n, total, created_at)
				SELECT run_id, 'What do you write most?', '["Emails","Slack replies","Docs"]', '', 1, 1,
				created_at FROM events WHERE source_id = 'm24' AND bot_id = ?`, r.bot)
		}},
		// Scout asks its first question with no owner message before it: a reply that asked, stored
		// like any other.
		"setup.43": {hook: func(t *testing.T, r *reefd, _ string) {
			db := openDB(t, r.home)
			now := time.Now().UnixMilli()
			res, err := db.Exec(`INSERT INTO runs (bot_id, started_at, ended_at)
				SELECT id, ?1, ?1 FROM bots WHERE name = 'Scout'`, now)
			if err != nil {
				t.Error(err)
				return
			}
			run, _ := res.LastInsertId()
			for _, q := range []string{
				`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at)
					SELECT bot_id, id, '', '', '{}', ?2 FROM runs WHERE id = ?1`,
				`INSERT INTO questions (run_id, question, options, n, total, created_at)
					VALUES (?1, 'What do you write most?', '["Emails","Slack replies","Docs"]', 1, 3, ?2)`,
			} {
				if _, err := db.Exec(q, run, now); err != nil {
					t.Error(err)
				}
			}
		}},
		"settings.13": {hook: func(t *testing.T, r *reefd, _ string) {
			me(t, r, "A bot wrote this")
		}},
	}
}

// copyDB makes dir a copy of home that holds its database, made age ago.
func copyDB(t *testing.T, home, dir string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "reef.db")
	if _, err := openDB(t, home).Exec("VACUUM INTO ?", db); err != nil {
		t.Fatal(err)
	}
	made := time.Now().Add(-age)
	if err := os.Chtimes(db, made, made); err != nil {
		t.Fatal(err)
	}
}
