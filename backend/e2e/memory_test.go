package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func readMemory(file string) call {
	return call{"mcp__memory__read_memory", fmt.Sprintf(`{"file":%q}`, file)}
}

func readProgress(id string) call {
	return call{"mcp__progress__read_progress", fmt.Sprintf(`{"id":%q}`, id)}
}

func searchChat(query string) call {
	return call{"mcp__memory__search_chat", fmt.Sprintf(`{"query":%q}`, query)}
}

func TestMemory(t *testing.T) {
	t.Parallel()

	t.Run("memory.46 search_chat gives an exchange older than the recent chat with its date, and says when none has the words", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		seedChat(t, home, r.bot, 13)
		if _, err := openDB(t, home).Exec("UPDATE outbox SET reply = ? WHERE prompt = 'm2'",
			strings.Repeat("é", 2000)+" the walrus costs 900 "+strings.Repeat("é", 2000)); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-48 * time.Hour)
		said := "ugh, the plumber quoted 14,500 for the kitchen tap. feels steep, right?"
		if _, err := openDB(t, home).Exec("UPDATE outbox SET prompt = ?, reply = ?, created_at = ? WHERE prompt = 'm1'",
			said, " "+strings.Repeat("é", 1600)+"\n", at.UnixMilli()); err != nil {
			t.Fatal(err)
		}

		got := newTalk(t, r, fake).say(t, searchChat("the Plumber’s tap?"), searchChat("what did I say about the landlord"),
			searchChat("a, of the"), searchChat("walrus"), searchChat("answer"))
		if first := string(fake.Requests()[0]); strings.Contains(first, "14,500") {
			t.Fatalf("the exchange is in the recent chat, so the search proves nothing: %s", first)
		}
		equal(t, "found", got[0], "["+botTime(at)+"]\nSam: "+said+"\nYou: "+strings.Repeat("é", 1500)+"…")
		equal(t, "no match", got[1], "no answered message in this chat has those words")
		equal(t, "no words", got[2], "give a few key words to search for, e.g. plumber quote tap")
		if !strings.Contains(got[3], "\nYou: …") || !strings.Contains(got[3], "the walrus costs 900") || len([]rune(got[3])) > 1700 {
			t.Errorf("a long reply isn't cut around its match: %q", got[3])
		}
		if n := strings.Count(got[4], "\nYou: "); n != 10 {
			t.Errorf("a search gave %d exchanges, want 10", n)
		}
		var notices int
		if err := openDB(t, home).QueryRow("SELECT count(*) FROM notices").Scan(&notices); err != nil || notices != 0 {
			t.Errorf("a search left %d notices, %v", notices, err)
		}
	})

	t.Run("memory.47 a search that returns an exchange that read from outside makes a later people.md save wait on a card", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		seedChat(t, home, r.bot, 7)
		if _, err := openDB(t, home).Exec(`UPDATE runs SET reads = '["slack"]'
			WHERE id = (SELECT run_id FROM outbox WHERE prompt = 'm1')`); err != nil {
			t.Fatal(err)
		}
		people := filepath.Join(home, "memory", "people.md")
		c := newTalk(t, r, fake)

		got := c.say(t, searchChat("002"), remember("people.md", "Omar covers billing."))
		equal(t, "save after a clean result", got[1], "saved to people.md. A save is not the answer.")
		got = c.say(t, searchChat("001"), remember("people.md", "Dana is on call."))
		if !strings.Contains(got[0], "Answer 001") || !strings.Contains(got[1], "pending_approval") {
			t.Errorf("a save after an outside result must wait: %q", got)
		}
		if body := readFile(t, people); !strings.Contains(body, "Omar") || strings.Contains(body, "Dana") {
			t.Errorf("people.md %q, want the first save only", body)
		}
	})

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
		want := "saved to notes.md. A save is not the answer."
		equal(t, "first result", got[0], want)
		equal(t, "second result", got[1], want)
		body := readFile(t, filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory", "notes.md"))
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
		equal(t, "one match", got[2], "updated people.md. A save is not the answer.")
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
		writeFile(t, filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory", "big.md"), file)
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
		dir := filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory", "progress")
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
		if _, err := os.Stat(filepath.Join(home, "bots", strconv.FormatInt(id, 10))); err == nil {
			t.Error("the bot's folder is still there")
		}
		if body := readFile(t, filepath.Join(home, "memory", "people.md")); !strings.Contains(body, ": Dana Li is on call\n") {
			t.Errorf("shared people.md %q", body)
		}

		again := r.create(t, "Third")
		if again == id {
			t.Fatalf("the new bot has the deleted bot's id %d", id)
		}
		got := newTalk(t, r.as(again), fake).say(t, readMemory("loops.md"), readProgress("p1"))
		equal(t, "the new bot's loops.md", got[0], "# Loops: open promises and people waiting\n")
		equal(t, "the new bot's progress", got[1], "no item p1")
	})
	t.Run("memory.28 the snapshot lists the bot's own memory files and GET reads one; any other name is a 400", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		own := filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory")
		writeFile(t, filepath.Join(own, "done", "2026-10.md"), "# Done in 2026-10\n")
		writeFile(t, filepath.Join(own, "before-tidy", "loops.md"), "# Loops\n")
		talk := newTalk(t, r, fake)
		talk.say(t, remember("loops.md", "Call Dana back"), remember("restaurants.md", "Bar Tartine"),
			remember("books.md", "Dune"), call{"mcp__progress__save_progress", `{"about":"Draft","text":"Hi"}`})
		snap := talk.feed.until(t, "the files", func(s api.Snapshot) bool {
			return slices.ContainsFunc(s.Files, func(f api.MemoryFile) bool { return f.Name == "progress/p1.md" })
		})
		want := []api.MemoryFile{
			{Name: "loops.md", About: "Loops: open promises and people waiting", Lines: 2},
			{Name: "done.md", About: "Done: closed loops and how they closed", Lines: 1},
			{Name: "books.md", About: "books", Lines: 2},
			{Name: "restaurants.md", About: "restaurants", Lines: 2},
			{Name: "progress/p1.md", About: "Draft", Lines: 2},
			{Name: "done/2026-10.md", About: "Done in 2026-10", Lines: 1},
		}
		if !reflect.DeepEqual(snap.Files, want) {
			t.Errorf("files %+v, want %+v", snap.Files, want)
		}
		get := func(file string) *http.Response {
			return request(t, r.client, http.MethodGet, fmt.Sprintf("%s/api/bots/%d/memory?file=%s", r.url, r.bot, file), "")
		}
		var text api.MemoryText
		decode(t, get("progress/p1.md"), &text)
		equal(t, "progress/p1.md", text.Text, "# Draft\nHi\n")
		decode(t, get("restaurants.md"), &text)
		if !strings.HasPrefix(text.Text, "# restaurants\n- ") || !strings.HasSuffix(text.Text, ": Bar Tartine\n") {
			t.Errorf("restaurants.md %q", text.Text)
		}
		for _, name := range []string{"me.md", "people.md", "before-tidy/loops.md", "../bots/1/memory/loops.md", "progress/nope.md", ""} {
			refusedWith(t, get(name), http.StatusBadRequest, fmt.Sprintf("invalid request: %q is not one of this bot's memory files", name))
		}
	})
}

func TestBotWritesNoSecret(t *testing.T) {
	t.Parallel()
	const (
		secret  = "Staging box password: Tr0ub4dor-stg-77"
		refused = "Not saved: this looks like a password or key, and memory is plain text. Tell them, and " +
			"suggest a password manager."
	)
	edit := func(path, old, with string, all bool) call {
		in, _ := json.Marshal(map[string]any{"file_path": path, "old_string": old, "new_string": with, "replace_all": all})
		return call{"Edit", string(in)}
	}

	t.Run("memory.41 the bot's skills, follow-ups, routines, personas and artifacts refuse a password or key, as memory does", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, written, _ := inDays(2)
		note := filepath.Join(d.r.artifactsDir(), "staging.md")
		calls := []call{
			setSkillCall("staging", "Logs in to staging.", secret),
			setSkillCall("staging", secret, "Log in to staging."),
			scheduleCall("staging", written, secret),
			scheduleCall(secret, written, "Log in to staging."),
			setRoutine("Staging", "daily 09:00", secret, ""),
			setRoutine(secret, "daily 09:00", "Log in to staging.", ""),
			setPersona("You keep the staging box. " + secret),
			writeFileCall(note, secret+"\n"),
		}
		// Without an outside read a skill and a follow-up need no card, and after one they do.
		for _, read := range [][]call{nil, {slackCall("read_channel", `{"channel_id":"eng"}`)}} {
			snap := d.ask(t, "keep the staging password", append(slices.Clone(read), calls...)...)
			got := d.results(t)[len(read):]
			if len(got) != len(calls) {
				t.Fatalf("results %q, want %d", got, len(calls))
			}
			for i, answer := range got {
				if !strings.Contains(answer, refused) {
					t.Errorf("%s %s was answered %q", calls[i].name, calls[i].input, answer)
				}
			}
			if len(snap.Cards) != 0 {
				t.Errorf("cards %+v, want none", snap.Cards)
			}
		}
		for _, path := range []string{skillPath(d.home, d.r.bot, "staging"), note} {
			if exists(path) {
				t.Errorf("%s was written", path)
			}
		}
		if n := number(t, d.home, "SELECT count(*) FROM cards"); n != 0 {
			t.Errorf("%d cards stored, want none", n)
		}
		if n := number(t, d.home, "SELECT count(*) FROM timers WHERE kind != 'system'"); n != 0 {
			t.Errorf("%d follow-ups and routines stored, want none", n)
		}
	})

	t.Run("memory.44 a Zoom link with its passcode is saved in memory, a routine, a follow-up and an artifact", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		_, written, _ := inDays(2)
		link := "Standup: https://us02web.zoom.us/j/81234567890?uname=Sam&pwd=abcDEF123ghiJKL456.1"
		note := filepath.Join(d.r.artifactsDir(), "meetings.md")
		snap := d.ask(t, "keep the standup link", remember("me.md", link), setRoutine("Standup", "weekdays 09:25", link, ""),
			scheduleCall("standup", written, link), writeFileCall(note, link+"\n"))
		equal(t, "the artifact", readFile(t, note), link+"\n")
		if got := readFile(t, filepath.Join(d.home, "memory", "me.md")); !strings.Contains(got, link) {
			t.Errorf("me.md %q, want the link", got)
		}
		if len(snap.Timers) != 2 || snap.Timers[0].Prompt != link || snap.Timers[1].Prompt != link {
			t.Errorf("timers %+v, want the routine and the follow-up", snap.Timers)
		}
	})

	t.Run("memory.41 an edit that keeps a password the text already holds passes, and one that adds it again is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		seedSkill(t, d.home, d.r.bot, "staging", "Logs in to staging.", secret)
		note := filepath.Join(d.r.artifactsDir(), "staging.md")
		writeFile(t, note, secret+"\nStatus: TBD\nDoor passcode: TBD\n")
		d.r.newRoutine(t, api.NewRoutine{Name: "Staging", Schedule: "daily 09:00", Prompt: secret})
		if res := d.r.patch(t, d.r.bot, `{"persona":`+quote("You keep the staging box. "+secret)+`}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}

		snap := d.ask(t, "tidy those up",
			setSkillCall("staging", "Logs in to staging.", secret+"\nThen read the logs."),
			readFileCall(note),
			edit(note, "Staging box", "Staging machine", false),
			_listTimers,
			setRoutine("Staging", "daily 10:00", secret, ""),
			setPersona("You keep the staging box. "+secret+" Be brief."))
		if got := readFile(t, skillPath(d.home, d.r.bot, "staging")); !strings.Contains(got, "Then read the logs.") {
			t.Errorf("the skill %q, want the edit saved; results %q", got, d.results(t))
		}
		kept := "Staging machine password: Tr0ub4dor-stg-77\nStatus: TBD\nDoor passcode: TBD\n"
		equal(t, "the artifact", readFile(t, note), kept)
		if len(snap.Cards) != 3 {
			t.Errorf("cards %+v, want the skill's, the routine's and the persona's; results %q", snap.Cards, d.results(t))
		}

		// Only the second place replace_all writes is labelled as a passcode.
		d.ask(t, "and the door", readFileCall(note), edit(note, "TBD", "Tr0ub4dor-stg-77", true),
			writeFileCall(note, kept+secret+"\n"))
		got := d.results(t)
		for _, answer := range got[len(got)-2:] {
			if !strings.Contains(answer, refused) {
				t.Errorf("answered %q, want the refusal", answer)
			}
		}
		equal(t, "the artifact after the refusals", readFile(t, note), kept)

		// Edit matches curly quotes with straight ones, and line ends of either kind.
		loose := "The “staging” box\r\nis up\r\nDoor passcode: TBD (it’s temporary)\r\nGate passcode:\r\nTBD\r\nBye\r\n"
		writeFile(t, note, loose)
		d.ask(t, "add it", readFileCall(note), edit(note, "The \"staging\" box", secret, false),
			edit(note, "box\nis up", secret, false),
			// The label stands outside what these replace.
			edit(note, "TBD (it's temporary)", "Tr0ub4dor-stg-77 (it's temporary)", false),
			edit(note, "TBD\nBye", "Tr0ub4dor-stg-77\nBye", false))
		got = d.results(t)
		for _, answer := range got[len(got)-4:] {
			if !strings.Contains(answer, refused) {
				t.Errorf("a loose match was answered %q, want the refusal", answer)
			}
		}
		equal(t, "the artifact after the loose matches", readFile(t, note), loose)
	})
}
