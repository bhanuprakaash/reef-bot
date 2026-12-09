package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// _unseen ends the result of every remember and edit_memory.
const _unseen = " The owner hasn't seen anything from this turn yet, not even what you wrote before this " +
	"call: your message after your last tool call is all they see, so the whole answer goes there. A save " +
	"is not the answer."

type call struct{ name, input string }

// talk is one bot's chat in a test. Each say sends a message, has the scripted model make the calls
// one after another and then answer, and returns the calls' results in order.
type talk struct {
	r    *reefd
	fake *fakeapi.Server
	feed *feed
	n    int // exchanges so far, those the bot had when the test began to talk included
	base int // messages besides those exchanges: a greeting
}

func newTalk(t *testing.T, r *reefd, fake *fakeapi.Server) *talk {
	t.Helper()
	f := r.watch(t)
	ms := f.until(t, "the first snapshot", first).Messages
	n := len(ms) / 2
	return &talk{r: r, fake: fake, feed: f, n: n, base: len(ms) - 2*n}
}

func (c *talk) say(t *testing.T, calls ...call) []string {
	t.Helper()
	c.n++
	for i, tc := range calls {
		id := fmt.Sprintf("toolu_%d_%d", c.n, i)
		c.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: tc.name, Input: tc.input}})
	}
	c.fake.Queue(fakeapi.Reply{Text: "Done."})
	c.r.send(t, fmt.Sprintf("m%d", c.n), "go")
	c.feed.until(t, "the run commits", committed(c.base+2*c.n))
	reqs := c.fake.Requests()
	return toolResults(t, reqs[len(reqs)-1])
}

// toolResults is the text of each tool_result in a model request's latest turn, in order: a resumed
// session's request carries the earlier turns too.
func toolResults(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range body.Messages {
		var blocks []struct {
			Type    string          `json:"type"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type == "text" && m.Role == "user" {
				out = nil
			}
			if b.Type != "tool_result" {
				continue
			}
			var s string
			var parts []struct {
				Text string `json:"text"`
			}
			switch {
			case json.Unmarshal(b.Content, &s) == nil:
			case json.Unmarshal(b.Content, &parts) == nil:
				for _, p := range parts {
					s += p.Text
				}
			}
			out = append(out, s)
		}
	}
	return out
}

func remember(file, line string) call {
	return call{"mcp__memory__remember", fmt.Sprintf(`{"file":%q,"line":%q}`, file, line)}
}

func readMemory(file string) call {
	return call{"mcp__memory__read_memory", fmt.Sprintf(`{"file":%q}`, file)}
}

func readProgress(id string) call {
	return call{"mcp__progress__read_progress", fmt.Sprintf(`{"id":%q}`, id)}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func equal(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%q\nwant:\n%q", what, got, want)
	}
}

func TestMemory(t *testing.T) {
	t.Parallel()

	t.Run("memory.1 remember adds a line dated in the bot's zone and the same line again adds nothing", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		// 26 hours apart, so the bot's date is never the Mac's; and never UTC's, whichever half of
		// the day it is.
		botZone, macZone := "Etc/GMT+12", "Pacific/Kiritimati"
		if time.Now().UTC().Hour() >= 12 {
			botZone, macZone = macZone, botZone
		}
		r := start(t, home, fake, "TZ="+macZone)
		if res := r.patch(t, r.bot, fmt.Sprintf(`{"timezone":%q}`, botZone)); res.StatusCode != http.StatusOK {
			t.Fatalf("set zone: %d", res.StatusCode)
		}
		zone, _ := time.LoadLocation(botZone)
		before := time.Now().In(zone).Format(time.DateOnly)

		got := newTalk(t, r, fake).say(t,
			remember("notes", "- Omar Haddad covers billing until 2026-12-14"),
			remember("notes.md", "Omar Haddad covers billing until 2026-12-14"),
		)
		after := time.Now().In(zone).Format(time.DateOnly)
		want := "saved to notes.md." + _unseen
		equal(t, "first result", got[0], want)
		equal(t, "second result", got[1], want)
		body := readFile(t, filepath.Join(home, "bots", fmt.Sprint(r.bot), "memory", "notes.md"))
		if body != "# notes\n- "+before+": Omar Haddad covers billing until 2026-12-14\n" &&
			body != "# notes\n- "+after+": Omar Haddad covers billing until 2026-12-14\n" {
			t.Errorf("notes.md %q, want one line dated %s", body, before)
		}
	})

	t.Run("memory.2 edit_memory replaces exact text and writes nothing for 0 or 2+ matches", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		people := filepath.Join(home, "memory", "people.md")
		writeFile(t, people, "# People\n- a: same\n- b: same\n")

		got := newTalk(t, r, fake).say(t,
			call{"mcp__memory__edit_memory", `{"file":"people.md","old":"same","new":"x"}`},
			call{"mcp__memory__edit_memory", `{"file":"people.md","old":"nobody","new":"x"}`},
			call{"mcp__memory__edit_memory", `{"file":"people.md","old":"- a: same","new":"- a: $& $1"}`},
		)
		equal(t, "two matches", got[0], `"old" matched 2 times; it must match exactly once`)
		equal(t, "no match", got[1], `"old" matched 0 times; it must match exactly once`)
		equal(t, "one match", got[2], "updated people.md."+_unseen)
		equal(t, "people.md", readFile(t, people), "# People\n- a: $& $1\n- b: same\n")
	})

	t.Run("memory.3 read_memory with a query returns the first line and the matching lines", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		writeFile(t, filepath.Join(home, "memory", "people.md"),
			"# People: who's who\n- 2026-12-01: Tomas Ruiz leads infra\n- 2026-12-02: Dana Li is on call\n"+
				"- 2026-12-03: TOMAS moved to Lisbon\n")

		got := newTalk(t, r, fake).say(t,
			call{"mcp__memory__read_memory", `{"file":"people.md","query":"tomas"}`})
		equal(t, "result", got[0],
			"# People: who's who\n- 2026-12-01: Tomas Ruiz leads infra\n- 2026-12-03: TOMAS moved to Lisbon")
	})

	t.Run("memory.4 a file over 16k characters reads to the end in pages cut on line ends", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		var b strings.Builder
		for i := range 500 {
			fmt.Fprintf(&b, "%-70s\n", fmt.Sprintf("line %03d", i)) // 71 characters a line
		}
		file := b.String()
		writeFile(t, filepath.Join(home, "bots", fmt.Sprint(r.bot), "memory", "big.md"), file)
		more := "More follows: call this tool again with `cursor` set to next_cursor to read the rest.\n"

		got := newTalk(t, r, fake).say(t,
			readMemory("big.md"),
			call{"mcp__memory__read_memory", `{"file":"big.md","cursor":"15975"}`},
			call{"mcp__memory__read_memory", `{"file":"big.md","cursor":"31950"}`},
			call{"mcp__memory__read_memory", `{"file":"big.md","cursor":"abc"}`},
		)
		equal(t, "first page", got[0],
			file[:15975]+more+`paging: {"has_more":true,"next_cursor":"15975","total_chars":35500}`)
		equal(t, "second page", got[1],
			file[15975:31950]+more+`paging: {"has_more":true,"next_cursor":"31950","total_chars":35500}`)
		equal(t, "last page", got[2], file[31950:]+`paging: {"has_more":false,"total_chars":35500}`)
		equal(t, "bad cursor", got[3], `bad cursor "abc": use the next_cursor of the last page`)
	})

	t.Run("memory.5 a path outside the memory folders is refused", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		writeFile(t, filepath.Join(home, "secret.md"), "# Secret\nhunter2\n")

		got := newTalk(t, r, fake).say(t,
			readMemory("../secret.md"),
			remember("../escape.md", "x"),
			readMemory("bots/1/memory/loops.md"),
			readProgress("../../secret"),
		)
		notFile := func(name string) string {
			return fmt.Sprintf("%q is not a memory file: give a file name from the index, not a path", name)
		}
		equal(t, "read ../", got[0], notFile("../secret.md"))
		equal(t, "remember ../", got[1], notFile("../escape.md"))
		equal(t, "read a folder path", got[2], notFile("bots/1/memory/loops.md"))
		equal(t, "read_progress ../", got[3], "no item ../../secret")
		for _, p := range []string{filepath.Join(home, "escape.md"), filepath.Join(home, "memory", "escape.md")} {
			if _, err := os.Stat(p); err == nil {
				t.Errorf("%s was written", p)
			}
		}
	})

	t.Run("memory.6 save_progress, read_progress and drop_progress round-trip", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		c := newTalk(t, r, fake)

		got := c.say(t,
			call{"mcp__progress__save_progress", `{"about":"Draft DM  to Sam:\non-call","text":" Hi Sam "}`},
			call{"mcp__progress__save_progress", `{"about":"Finish the report","text":"Half done"}`},
			call{"mcp__progress__save_progress", `{"about":"Draft DM to Sam","text":"Hi Sam, the schedule is attached","id":"p1"}`},
			readProgress("p1"),
			call{"mcp__progress__drop_progress", `{"id":"p2"}`},
			call{"mcp__progress__drop_progress", `{"id":"p2"}`},
			readProgress("p2"),
			call{"mcp__progress__save_progress", `{"about":"x","text":"y","id":"p9"}`},
		)
		want := []string{
			"saved as p1", "saved as p2", "saved as p1",
			"# Draft DM to Sam\nHi Sam, the schedule is attached\n",
			"dropped p2", "p2 is already gone", "no item p2", "no item p9",
		}
		for i := range want {
			equal(t, fmt.Sprintf("result %d", i), got[i], want[i])
		}
		dir := filepath.Join(home, "bots", fmt.Sprint(r.bot), "memory", "progress")
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "p1.md" {
			t.Fatalf("progress folder %v, %v", entries, err)
		}

		// The next new session's first message lists what is left.
		ageLastRun(t, home, 61*time.Minute)
		c.say(t)
		reqs := fake.Requests()
		texts := userTexts(t, reqs[len(reqs)-1])
		list := "<progress>\nUnfinished work, one item each (read one with read_progress before " +
			"acting on it):\n- p1: Draft DM to Sam\n</progress>"
		if len(texts) != 1 || !strings.Contains(texts[0], list) {
			t.Errorf("a new session's first message %q, want it to hold %q", texts, list)
		}
	})

	t.Run("memory.7 two bots writing people.md at once both land", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		second := r.as(r.create(t, "Second"))
		release := make(chan struct{})
		tool := func(id, line string) fakeapi.Reply {
			call := remember("people.md", line)
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: call.name, Input: call.input}, Pause: release}
		}
		// Both model calls wait until both bots have made theirs, so both tools run together.
		fake.Queue(tool("toolu_1", "Tomas Ruiz leads infra"), tool("toolu_2", "Dana Li is on call"),
			fakeapi.Reply{Text: "Done."}, fakeapi.Reply{Text: "Done."})
		feeds := []*feed{r.watch(t), second.watch(t)}
		r.send(t, "m1", "go")
		second.send(t, "m1", "go")
		for end := time.Now().Add(15 * time.Second); len(fake.Requests()) < 2; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d model calls, want both bots' first", len(fake.Requests()))
			}
		}
		close(release)
		for i, f := range feeds {
			f.until(t, "both runs commit", committed(2+i)) // the second has its greeting too
		}
		body := readFile(t, filepath.Join(home, "memory", "people.md"))
		for _, line := range []string{": Tomas Ruiz leads infra\n", ": Dana Li is on call\n"} {
			if !strings.Contains(body, line) {
				t.Errorf("people.md lacks %q:\n%s", line, body)
			}
		}
	})

	t.Run("memory.8 me.md and people.md are the same for every bot and memory survives a restart", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		secondID := r.create(t, "Second")

		// A write to me.md is a card, so the owner's own edit puts the line there.
		writeFile(t, filepath.Join(home, "memory", "me.md"),
			"# Me: who the owner is and how they like things\n- 2026-12-01: Prefers short answers\n")
		newTalk(t, r, fake).say(t,
			remember("people.md", "Tomas Ruiz leads infra"),
			remember("loops.md", "Reply to Dana"),
		)
		got := newTalk(t, r.as(secondID), fake).say(t, readMemory("people.md"), readMemory("me.md"), readMemory("loops.md"))
		if !strings.Contains(got[0], ": Tomas Ruiz leads infra\n") || !strings.Contains(got[1], ": Prefers short answers\n") {
			t.Errorf("the second bot reads %q and %q", got[0], got[1])
		}
		equal(t, "the second bot's own loops.md", got[2], "# Loops: open promises and people waiting\n")
		r.quit(t)

		again := start(t, home, fake)
		got = newTalk(t, again.as(secondID), fake).say(t, readMemory("people.md"))
		if !strings.Contains(got[0], ": Tomas Ruiz leads infra\n") {
			t.Errorf("people.md after the restart %q", got[0])
		}
		got = newTalk(t, again.as(r.bot), fake).say(t, readMemory("loops.md"))
		if !strings.Contains(got[0], ": Reply to Dana\n") {
			t.Errorf("loops.md after the restart %q", got[0])
		}
	})

	t.Run("memory.9 each save shows as a notice in the chat, also after a reload", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		release := make(chan struct{})
		tools := []call{
			remember("people.md", "Tomas Ruiz leads infra"),
			remember("people.md", "Tomas Ruiz leads infra"),
			{"mcp__memory__edit_memory", `{"file":"people.md","old":"leads infra","new":"leads platform"}`},
			readMemory("people.md"),
			{"mcp__progress__save_progress", `{"about":"Draft","text":"Hi"}`},
			{"mcp__progress__drop_progress", `{"id":"p1"}`},
			{"mcp__memory__edit_memory", `{"file":"people.md","old":"leads nothing","new":"x"}`},
			{"mcp__progress__save_progress", `{"about":"Draft","text":"Hi","id":"p9"}`},
		}
		for i, tc := range tools {
			fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprint("toolu_", i), Name: tc.name, Input: tc.input}})
		}
		fake.Queue(fakeapi.Reply{Text: "Noted.", Pause: release})
		files := func(s api.Snapshot) []string {
			var got []string
			for _, n := range s.Notices {
				got = append(got, n.After+" "+n.File)
			}
			return got
		}
		want := []string{"m1 people.md", "m1 people.md", "m1 progress/p1.md", "m1 progress/p1.md"}

		feed := r.watch(t)
		r.send(t, "m1", "go")
		during := feed.until(t, "four notices while the run works", func(s api.Snapshot) bool {
			return s.Running != nil && len(s.Notices) == len(want)
		})
		if got := files(during); !slices.Equal(got, want) {
			t.Errorf("notices during the run %q, want %q", got, want)
		}
		if got := files(r.watch(t).until(t, "the first snapshot", first)); !slices.Equal(got, want) {
			t.Errorf("notices on a reconnect during the run %q, want %q", got, want)
		}

		close(release)
		done := feed.until(t, "the run commits", committed(2))
		if got := files(done); !slices.Equal(got, want) {
			t.Errorf("notices after the run %q, want %q", got, want)
		}
		reqs := fake.Requests()
		got := toolResults(t, reqs[len(reqs)-1])
		if len(got) != len(tools) {
			t.Fatalf("%d tool results, want %d", len(got), len(tools))
		}
		equal(t, "the failed edit", got[6], `"old" matched 0 times; it must match exactly once`)
		equal(t, "the failed save", got[7], "no item p9")
		r.quit(t)
		again := start(t, home, fake)
		if got := files(again.watch(t).until(t, "the first snapshot", first)); !slices.Equal(got, want) {
			t.Errorf("notices after a restart %q, want %q", got, want)
		}
	})

	t.Run("memory.10 deleting a bot moves its memory to deleted and the shared memory stays", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		id := r.create(t, "Second")
		bot := r.as(id)
		newTalk(t, bot, fake).say(t,
			remember("loops.md", "Call Dana back"),
			remember("people.md", "Dana Li is on call"),
			call{"mcp__progress__save_progress", `{"about":"Draft","text":"Hi"}`},
		)

		res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, id), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		moved, _ := filepath.Glob(filepath.Join(home, "deleted", fmt.Sprintf("%d-*Z", id)))
		if len(moved) != 1 {
			t.Fatalf("deleted folders %v", moved)
		}
		if body := readFile(t, filepath.Join(moved[0], "loops.md")); !strings.Contains(body, ": Call Dana back\n") {
			t.Errorf("moved loops.md %q", body)
		}
		equal(t, "moved progress item", readFile(t, filepath.Join(moved[0], "progress", "p1.md")), "# Draft\nHi\n")
		if _, err := os.Stat(filepath.Join(home, "bots", fmt.Sprint(id))); err == nil {
			t.Error("the bot's folder is still there")
		}
		if body := readFile(t, filepath.Join(home, "memory", "people.md")); !strings.Contains(body, ": Dana Li is on call\n") {
			t.Errorf("shared people.md %q", body)
		}

		// SQLite gives the next bot the deleted bot's id.
		if again := r.create(t, "Third"); again != id {
			t.Fatalf("new bot has id %d, want the reused %d", again, id)
		}
		got := newTalk(t, bot, fake).say(t, readMemory("loops.md"), readProgress("p1"))
		equal(t, "the new bot's loops.md", got[0], "# Loops: open promises and people waiting\n")
		equal(t, "the new bot's progress", got[1], "no item p1")
	})
}
