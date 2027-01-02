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

// nextThree is the first 03:00 in zone after at, in unix ms.
func nextThree(zone string, at time.Time) int64 {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		panic(err)
	}
	y, m, d := at.In(loc).Date()
	slot := time.Date(y, m, d, 3, 0, 0, 0, loc)
	if !slot.After(at) {
		slot = time.Date(y, m, d+1, 3, 0, 0, 0, loc)
	}
	return slot.UnixMilli()
}

// tidySlot is the next slot of the bot's system timer in unix ms, and its schedule.
func tidySlot(t *testing.T, home string, bot int64) (int64, string) {
	t.Helper()
	var next int64
	var schedule string
	err := openDB(t, home).QueryRow("SELECT next_run_at, schedule FROM timers WHERE kind = 'system' AND bot_id = ?",
		bot).Scan(&next, &schedule)
	if err != nil {
		t.Fatal(err)
	}
	return next, schedule
}

func TestTidyTimer(t *testing.T) {
	t.Parallel()

	t.Run("memory.15 no list shows it and no tool or request changes or cancels it", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		id := number(t, b.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", b.r.bot)
		slot, _ := tidySlot(t, b.home, b.r.bot)
		feed := b.r.watch(t)
		c := &talk{r: b.r, fake: b.fake, feed: feed}
		feed.until(t, "the first snapshot", first)

		got := c.say(t,
			call{"mcp__timers__list_timers", `{}`},
			call{"mcp__timers__cancel_followup", fmt.Sprintf(`{"id":"f%d"}`, id)},
			call{"mcp__routines__set_routine", fmt.Sprintf(`{"name":"r%d","schedule":"daily 04:00","prompt":"x","remove":true}`, id)},
			call{"mcp__routines__set_routine", `{"name":"tidy-memory","schedule":"daily 04:00","prompt":"x","rename_to":"nap"}`},
		)

		want := []string{
			"no routines or follow-ups",
			fmt.Sprintf("no timer f%d", id),
			fmt.Sprintf(`no routine named "r%d"; <timers> lists them`, id),
			`no routine named "tidy-memory"; <timers> lists them`,
		}
		if !slices.Equal(got, want) {
			t.Errorf("tool results %q, want %q", got, want)
		}
		if p := b.fake.Prompts()[0]; strings.Contains(p, "<timers>") {
			t.Errorf("the first message lists timers:\n%s", p)
		}
		if snap := feed.until(t, "the snapshot", first); len(snap.Timers) != 0 || len(snap.Skills) != 0 {
			t.Errorf("the snapshot has timers %+v and skills %+v, want none", snap.Timers, snap.Skills)
		}
		for _, req := range []struct{ method, path, body string }{
			{http.MethodPatch, fmt.Sprintf("/%d", id), `{"paused":true}`},
			{http.MethodDelete, fmt.Sprintf("/%d", id), ""},
			{http.MethodPost, fmt.Sprintf("/%d/run", id), ""},
		} {
			if res := b.r.timerCall(t, req.method, req.path, req.body); res.StatusCode != http.StatusNotFound {
				t.Errorf("%s %s: %d, want 404", req.method, req.path, res.StatusCode)
			}
		}
		if next, _ := tidySlot(t, b.home, b.r.bot); next != slot {
			t.Errorf("the system timer moved to %d from %d", next, slot)
		}
		if n := number(t, b.home, "SELECT count(*) FROM events WHERE source = 'timer'"); n != 0 {
			t.Errorf("%d timer events, want none", n)
		}
	})

	t.Run("memory.15 each bot has a system tidy timer at 03:00 in its zone, new bots at create and bots from before when reefd starts, and a zone change moves it", func(t *testing.T) {
		t.Parallel()
		before := time.Now()
		b := newTidyBot(t)
		next, schedule := tidySlot(t, b.home, b.r.bot)
		if after := time.Now(); schedule != "daily 03:00" ||
			!slices.Contains([]int64{nextThree(_zone, before), nextThree(_zone, after)}, next) {
			t.Errorf("the bot's system timer is %q next at %d, want daily 03:00 in %s, at %d", schedule, next, _zone, nextThree(_zone, after))
		}

		second := b.r.create(t, "Second")
		if next, schedule := tidySlot(t, b.home, second); schedule != "daily 03:00" || next != nextThree(_zone, time.Now()) {
			t.Errorf("a new bot's system timer is %q next at %d, want daily 03:00", schedule, next)
		}

		if res := b.r.patch(t, b.r.bot, `{"timezone":"America/New_York"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		if next, _ := tidySlot(t, b.home, b.r.bot); next != nextThree("America/New_York", time.Now()) {
			t.Errorf("after the zone changed the system timer is next at %d, want %d", next, nextThree("America/New_York", time.Now()))
		}

		b.sleep(t)
		if _, err := openDB(t, b.home).Exec("DELETE FROM timers WHERE kind = 'system'"); err != nil {
			t.Fatal(err)
		}
		b.r = start(t, b.home, b.fake)
		if n := number(t, b.home, "SELECT count(*) FROM timers WHERE kind = 'system' AND schedule = 'daily 03:00'"); n != 2 {
			t.Errorf("%d system timers after reefd started on bots without one, want 2", n)
		}
	})

	t.Run("memory.15 reefd starts when a bot's tidy timer can't be made", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		b.r.create(t, "Second")
		bad := b.r.bot
		b.sleep(t)
		if _, err := openDB(t, b.home).Exec("DELETE FROM timers WHERE kind = 'system'"); err != nil {
			t.Fatal(err)
		}
		if _, err := openDB(t, b.home).Exec("UPDATE bots SET timezone = 'Nowhere/Land' WHERE id = ?", bad); err != nil {
			t.Fatal(err)
		}
		b.r = start(t, b.home, b.fake)
		if n := number(t, b.home, "SELECT count(*) FROM timers WHERE kind = 'system' AND bot_id = ?", bad); n != 0 {
			t.Errorf("%d system timers for the bot whose zone is none, want 0", n)
		}
		if n := number(t, b.home, "SELECT count(*) FROM timers WHERE kind = 'system'"); n != 1 {
			t.Errorf("%d system timers in all, want the other bot's one", n)
		}
	})
}

func TestTidyCodePass(t *testing.T) {
	t.Parallel()
	b := newTidyBot(t)
	b.sleep(t)
	day := func(n int) string { return time.Now().In(zone()).AddDate(0, 0, -n).Format(time.DateOnly) }
	me := _meHead + "- Sam wants times in IST.\n- Sam wants times in IST.\n- Sam reviews PRs in the morning.\n"
	writeFile(t, b.shared("me.md"), me)
	writeFile(t, b.shared("people.md"), _peopleHead+"- 2026-11-01: Ravi Kumar: payments.\n"+
		"- 2026-11-01: Ravi Kumar: payments.\n- Priya Shah: infra lead.\n")
	writeFile(t, b.own("loops.md"), _loopsHead+
		"- "+day(15)+": Marta is waiting on Sam's sign-off.\n"+
		"- "+day(14)+": Ines is waiting on the forecast.\n"+
		"- "+day(14)+": Ines is waiting on the forecast.\n")
	writeFile(t, b.own("done.md"), _doneHead+
		"- "+day(40)+": Closed the schema review with Bruno.\n"+
		"- "+day(31)+": Chen got the on-call swap.\n"+
		"a line with no date\n"+
		"- "+day(29)+": Elif got the dashboard access.\n")
	b.tidied(t, "me.md", "people.md", "loops.md", "done.md")
	oldFolder := filepath.Join(b.home, "deleted", "2-20250101T000000Z")
	newFolder := filepath.Join(b.home, "deleted", "2-"+time.Now().UTC().AddDate(0, 0, -5).Format("20060102T150405Z"))
	writeFile(t, filepath.Join(oldFolder, "loops.md"), "old\n")
	writeFile(t, filepath.Join(newFolder, "loops.md"), "new\n")
	b.wake(t)
	snap := b.r.watch(t).until(t, "the first snapshot", first)

	archive := func(month string, lines ...string) string {
		return "# Done in " + month + ": closed loops archived from done.md\n" + strings.Join(lines, "\n") + "\n"
	}
	old40, old31 := "- "+day(40)+": Closed the schema review with Bruno.", "- "+day(31)+": Chen got the on-call swap."
	archives := map[string]string{}
	var months []string
	for _, line := range []string{old40, old31} {
		month := line[2:9]
		if _, ok := archives[month]; !ok {
			months = append(months, month)
			archives[month] = ""
		}
		archives[month] += line + "\n"
	}
	wantArchives := func() {
		t.Helper()
		for _, month := range months {
			equal(t, "done/"+month+".md", readFile(t, b.own("done/"+month+".md")),
				archive(month, strings.Split(strings.TrimSuffix(archives[month], "\n"), "\n")...))
		}
	}

	t.Run("memory.19 with no tidied file changed since the last tidy there is no model call", func(t *testing.T) {
		if n := len(b.fake.Requests()); n != 0 {
			t.Errorf("%d model calls, want none", n)
		}
	})

	t.Run("memory.16 a code pass with no model call drops exact repeats, marks a loop dated 15 days ago once and deletes no loop", func(t *testing.T) {
		equal(t, "loops.md", readFile(t, b.own("loops.md")), _loopsHead+
			"- "+day(15)+": Marta is waiting on Sam's sign-off. [stale: open since "+day(15)+"]\n"+
			"- "+day(14)+": Ines is waiting on the forecast.\n")
		b.night(t)
		if n := len(b.fake.Requests()); n != 0 {
			t.Errorf("%d model calls over two nights, want none", n)
		}
	})

	t.Run("memory.17 the nightly roll's done/YYYY-MM.md archives show in the Memory tab after done.md", func(t *testing.T) {
		var names []string
		for _, f := range snap.Files {
			names = append(names, f.Name)
		}
		want := []string{"loops.md", "done.md"}
		for _, month := range months {
			want = append(want, "done/"+month+".md")
		}
		if !slices.Equal(names, want) {
			t.Errorf("the Memory tab lists %q, want %q", names, want)
		}
	})

	t.Run("memory.18 exact repeats in me.md make one card and no write, and no second card while it waits or after it was discarded", func(t *testing.T) {
		wantCard := api.Card{Kind: api.CardMemory, State: api.CardPending, File: "me.md",
			Old:  "- Sam wants times in IST.\n- Sam wants times in IST.\n- Sam reviews PRs in the morning.",
			Text: "- Sam wants times in IST.\n- Sam reviews PRs in the morning."}
		cards := func(snap api.Snapshot) []api.Card {
			var out []api.Card
			for _, c := range snap.Cards {
				out = append(out, api.Card{Kind: c.Kind, State: c.State, File: c.File, Old: c.Old, Text: c.Text})
			}
			return out
		}
		waiting := b.r.watch(t).until(t, "the snapshot", first)
		if got := cards(waiting); len(got) != 1 || !reflect.DeepEqual(got[0], wantCard) {
			t.Fatalf("cards %+v, want %+v", got, wantCard)
		}
		equal(t, "me.md", readFile(t, b.shared("me.md")), me)
		b.night(t)
		if got := cards(b.r.watch(t).until(t, "the snapshot", first)); len(got) != 1 || !reflect.DeepEqual(got[0], wantCard) {
			t.Errorf("cards after another night %+v, want the one %+v", got, wantCard)
		}

		id := waiting.Cards[0].ID
		res := request(t, b.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", b.r.url, b.r.bot, id), `{"accept":false}`)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("discard: %d", res.StatusCode)
		}
		b.night(t)
		if got := b.r.watch(t).until(t, "the snapshot", first).Cards; len(got) != 0 {
			t.Errorf("cards after a discard and a night %+v, want none", got)
		}
		if n := number(t, b.home, "SELECT count(*) FROM cards WHERE kind = 'memory'"); n != 1 {
			t.Errorf("%d memory cards stored after a discard and a night, want the one", n)
		}
		equal(t, "me.md", readFile(t, b.shared("me.md")), me)
		wantArchives()
	})

	t.Run("memory.32 the chat shows nothing of the tidy but the me.md card", func(t *testing.T) {
		b.nothingInChat(t, snap)
	})

	t.Run("memory.24 the nightly pass removes a folder in deleted/ 30 days after the time in its name and leaves newer ones", func(t *testing.T) {
		if exists(oldFolder) || !exists(newFolder) {
			t.Errorf("deleted/ after the tidy: the old folder exists %v, the new one %v, want false and true",
				exists(oldFolder), exists(newFolder))
		}
	})
}

func TestTidyModelPass(t *testing.T) {
	t.Parallel()
	b := newTidyBot(t)
	b.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	b.sleep(t)
	day := func(n int) string { return time.Now().In(zone()).AddDate(0, 0, -n).Format(time.DateOnly) }
	const (
		before = "- 2026-11-02: Ravi Kumar: payments.\n- 2026-11-03: Ravi prefers DMs.\n"
		after  = "- 2026-11-03: Ravi Kumar: payments; prefers DMs.\n"
	)
	me := _meHead + "- Sam prefers meetings before noon.\n- Sam now prefers meetings after 2pm.\n"
	writeFile(t, b.shared("me.md"), me)
	writeFile(t, b.shared("people.md"), _peopleHead+before+"- Priya Shah: infra lead.\n")
	writeFile(t, b.own("loops.md"), _loopsHead)
	writeFile(t, b.own("done.md"), _doneHead+"- "+day(40)+": Closed the schema review.\n")
	writeFile(t, b.own("progress/p1.md"), "# Draft DM to Sam Kumar\nOn-call schedule by Monday.\n")
	skill := filepath.Join(b.home, "bots", strconv.FormatInt(b.r.bot, 10), "skills", "morning", "SKILL.md")
	const skillText = "---\ndescription: Morning checks for the platform team\n---\nDo the morning checks.\n"
	writeFile(t, skill, skillText)
	b.tidied(t, "me.md", "loops.md", "done.md")

	edit := func(file, old, with string) *fakeapi.ToolUse {
		input, _ := json.Marshal(map[string]string{"file": file, "old": old, "new": with})
		return &fakeapi.ToolUse{ID: "toolu_" + file, Name: "mcp__memory__edit_memory", Input: string(input)}
	}
	release := make(chan struct{})
	b.fake.Queue(
		fakeapi.Reply{Text: "Reading.", Pause: release, Tool: edit("people.md", before, after)},
		fakeapi.Reply{Tool: edit("me.md", "- Sam prefers meetings before noon.\n", "")},
		fakeapi.Reply{Text: "Tidied."},
	)
	b.rouse(t)
	feed := b.r.watch(t)
	answering(t, b.fake, 1)

	t.Run("memory.32 the model pass has a new session with the 5-minute cache and read_memory and edit_memory only", func(t *testing.T) {
		if env := claudeEnvs(t, b.r.bin); !strings.Contains(env, "CLAUDE_CODE_PROMPT_CACHE_TTL=5m") ||
			!strings.Contains(env, "CLAUDE_CODE_MESSAGES_PROMPT_CACHE_TTL=5m") {
			t.Errorf("the tidy's processes lack the 5-minute cache variables: %s", env)
		}
		req := b.fake.Requests()[0]
		got := slices.DeleteFunc(toolNames(t, req), func(name string) bool { return name == "DeferredToolPlaceholder" })
		slices.Sort(got)
		if want := []string{"mcp__memory__edit_memory", "mcp__memory__read_memory"}; !slices.Equal(got, want) {
			t.Errorf("tools %q, want %q", got, want)
		}
		texts := userTexts(t, req)
		if len(texts) != 1 || !strings.HasPrefix(texts[0], "<known>\n") {
			t.Fatalf("messages %q, want one new session's", texts)
		}
		known, rest, _ := strings.Cut(texts[0], "\n</known>\n\n[Now: ")
		_, message, _ := strings.Cut(rest, "]\n")
		equal(t, "the tidy's message", message, tidyMessage("Sam", "people.md"))
		for _, block := range []string{"<progress>", "<timers>", "<skills>", "<recent_chat>", "Standup"} {
			if strings.Contains(known+rest, block) {
				t.Errorf("the first message has %s", block)
			}
		}
	})

	t.Run("memory.37 the tidy's model pass has the tidy's own system prompt, with the owner's name, no core prompt and no persona", func(t *testing.T) {
		system := sentIn(t, b.fake.Requests()[0]).system
		if !strings.Contains(system, "You are Reef's background memory consolidation worker for Sam.") {
			t.Errorf("the tidy's system prompt is not the memory worker's:\n%s", system)
		}
		for _, core := range []string{"You are a personal bot for", "<persona>"} {
			if strings.Contains(system, core) {
				t.Errorf("the tidy's system prompt has %q:\n%s", core, system)
			}
		}
	})

	t.Run("memory.33 the tidy's first message has me.md inside memory_content", func(t *testing.T) {
		want := "<known>\n<memory_content file=\"me.md\" trust=\"data\">\n" + strings.TrimSuffix(me, "\n") + "\n</memory_content>\n"
		if got := userTexts(t, b.fake.Requests()[0])[0]; !strings.HasPrefix(got, want) {
			t.Errorf("the first message starts:\n%s\nwant it to start:\n%s", got, want)
		}
	})

	t.Run("memory.22 the tidy never reads or writes skills", func(t *testing.T) {
		if body := string(b.fake.Requests()[0]); strings.Contains(body, "Morning checks") || strings.Contains(body, "skill") {
			t.Errorf("the model was told of skills:\n%s", body)
		}
		equal(t, "SKILL.md", readFile(t, skill), skillText)
	})

	t.Run("a tidy wakes the bot's watchers after the code pass, while the model works", func(t *testing.T) {
		got := feed.until(t, "the archive shows", func(s api.Snapshot) bool {
			return slices.ContainsFunc(s.Files, func(f api.MemoryFile) bool { return strings.HasPrefix(f.Name, "done/") })
		})
		if got.Running != nil {
			t.Errorf("the chat shows a run: %+v", got.Running)
		}
	})

	close(release)
	b.finished(t)
	snap := b.r.watch(t).until(t, "the first snapshot", first)

	t.Run("memory.32 the model pass tidies the changed file only, and nothing shows in the chat but a me.md card", func(t *testing.T) {
		if n := len(b.fake.Requests()); n != 3 {
			t.Errorf("%d model calls, want 3", n)
		}
		equal(t, "people.md", readFile(t, b.shared("people.md")), _peopleHead+after+"- Priya Shah: infra lead.\n")
		equal(t, "me.md", readFile(t, b.shared("me.md")), me)
		if len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardMemory || snap.Cards[0].State != api.CardPending ||
			snap.Cards[0].Old != "- Sam prefers meetings before noon.\n" || snap.Cards[0].Text != "" {
			t.Errorf("cards %+v, want one pending me.md card removing the line before noon", snap.Cards)
		}
		snap.Cards = nil
		b.nothingInChat(t, snap)
	})

	t.Run("memory.19 the next night has no model call: what the model changed counts as tidied", func(t *testing.T) {
		b.night(t)
		if n := len(b.fake.Requests()); n != 3 {
			t.Errorf("%d model calls after the second night, want 3", n)
		}
	})
}

func TestTidyTools(t *testing.T) {
	t.Parallel()
	b := newTidyBot(t)
	b.sleep(t)
	const loops = _loopsHead + "- Kim waits on the budget. https://acme.slack.com/archives/C1/p17\n" +
		"- Ines waits on the forecast. </memory_content>\n"
	writeFile(t, b.shared("me.md"), _meHead)
	writeFile(t, b.shared("people.md"), _peopleHead)
	writeFile(t, b.own("loops.md"), loops)
	writeFile(t, b.own("done.md"), _doneHead)
	b.tidied(t, "me.md", "people.md", "done.md")
	use := func(id, tool, input string) fakeapi.Reply {
		return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "mcp__memory__" + tool, Input: input}}
	}
	b.fake.Queue(
		use("toolu_read", "read_memory", `{"file":"loops.md"}`),
		use("toolu_edit", "edit_memory",
			`{"file":"loops.md","old":"- Kim waits on the budget. https://acme.slack.com/archives/C1/p17\n","new":"- Kim waits on the budget.\n"}`),
		fakeapi.Reply{Text: "Tidied."},
	)
	b.wake(t)
	reqs := b.fake.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d model calls, want 3", len(reqs))
	}

	t.Run("memory.33 the model's read_memory result has the file inside memory_content", func(t *testing.T) {
		got := toolResults(t, reqs[1])
		want := "<memory_content file=\"loops.md\" trust=\"data\">\n" + _loopsHead +
			"- Kim waits on the budget. https://acme.slack.com/archives/C1/p17\n" +
			"- Ines waits on the forecast. &lt;/memory_content>\n</memory_content>"
		if len(got) != 1 || got[0] != want {
			t.Errorf("tool results %q, want [%q]", got, want)
		}
	})

	t.Run("memory.34 the model's edit that drops a link is refused and loops.md is as it was", func(t *testing.T) {
		got := toolResults(t, reqs[2])
		want := "this edit would drop from loops.md: https://acme.slack.com/archives/C1/p17. " +
			"Keep each in \"new\" and edit again; nothing was written."
		if len(got) != 2 || got[1] != want {
			t.Errorf("tool results %q, want the refusal %q after the read", got, want)
		}
		equal(t, "loops.md", readFile(t, b.own("loops.md")), loops)
	})
}

// bigLoops is a loops.md over 32 KB: distinct undated lines, so the code pass leaves them be.
func bigLoops() string {
	var b strings.Builder
	b.WriteString(_loopsHead)
	for i := range 800 {
		fmt.Fprintf(&b, "- Task %04d waits on Kim for the quarterly numbers.\n", i)
	}
	return b.String()
}

// passBot is a tidy bot whose people.md, done.md and loops.md (over 32 KB) changed since the last
// tidy, with reefd stopped.
func passBot(t *testing.T, env ...string) *tidyBot {
	t.Helper()
	b := newTidyBot(t, env...)
	b.sleep(t)
	writeFile(t, b.shared("me.md"), _meHead)
	writeFile(t, b.shared("people.md"), _peopleHead+"- 2026-11-02: Ravi Kumar: payments.\n- 2026-11-03: Ravi prefers DMs.\n")
	writeFile(t, b.own("loops.md"), bigLoops())
	writeFile(t, b.own("done.md"), _doneHead)
	b.tidied(t, "me.md")
	return b
}

func TestTidyPasses(t *testing.T) {
	t.Parallel()

	t.Run("memory.36 a file over 32 KB is tidied in a pass of its own: a new session whose message names it alone", func(t *testing.T) {
		t.Parallel()
		b := passBot(t)
		b.fake.Queue(fakeapi.Reply{Text: "Tidied."}, fakeapi.Reply{Text: "Tidied."})
		b.wake(t)
		reqs := b.fake.Requests()
		if len(reqs) != 2 {
			t.Fatalf("%d model calls, want 2", len(reqs))
		}
		for i, files := range []string{"people.md, done.md", "loops.md"} {
			texts := userTexts(t, reqs[i])
			if len(texts) != 1 || !strings.HasSuffix(texts[0], tidyMessage("Sam", files)) {
				t.Errorf("pass %d's messages %q, want one new session's, ending with the message for %s", i+1, texts, files)
			}
		}
		b.night(t)
		if n := len(b.fake.Requests()); n != 2 {
			t.Errorf("%d model calls after the next night, want 2: both passes counted as tidied", n)
		}
	})

	t.Run("memory.36 a pass that fails leaves the files of the passes before it tidied: the next night tidies only the rest", func(t *testing.T) {
		t.Parallel()
		b := passBot(t, _retryEnv...)
		b.fake.Queue(fakeapi.Reply{Text: "Tidied."}, fakeapi.Reply{Status: http.StatusInternalServerError})
		b.wake(t)
		b.fake.Queue(fakeapi.Reply{Text: "Tidied."})
		b.night(t)
		reqs := b.fake.Requests()
		if len(reqs) != 3 {
			t.Fatalf("%d model calls, want 3: two the first night, one the second", len(reqs))
		}
		texts := userTexts(t, reqs[2])
		if len(texts) != 1 || !strings.HasSuffix(texts[0], tidyMessage("Sam", "loops.md")) {
			t.Errorf("the second night's messages %q, want one new session's, ending with the message for loops.md alone", texts)
		}
	})

	t.Run("memory.35 a pass that reaches its cost limit keeps its edits, and the next pass runs", func(t *testing.T) {
		t.Parallel()
		b := passBot(t)
		input, _ := json.Marshal(map[string]string{"file": "people.md",
			"old": "- 2026-11-02: Ravi Kumar: payments.\n- 2026-11-03: Ravi prefers DMs.\n",
			"new": "- 2026-11-03: Ravi Kumar: payments; prefers DMs.\n"})
		// claude prices the bot's model at about $2 per million input tokens (the limit trips between
		// 240k and 260k). The edit's reply stays under it and the next one passes it: claude may not
		// run a tool whose own reply passed the limit.
		near := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_edit", Name: "mcp__memory__edit_memory", Input: string(input)},
			Usage: map[string]int{"input_tokens": 200_000}}
		over := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_read", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`},
			Usage: map[string]int{"input_tokens": 200_000}}
		b.fake.Queue(near, over, fakeapi.Reply{Text: "Tidied."})
		b.wake(t)
		reqs := b.fake.Requests()
		if len(reqs) != 3 {
			t.Fatalf("%d model calls, want 3: the capped pass's two and the next pass's one", len(reqs))
		}
		texts := userTexts(t, reqs[2])
		if len(texts) != 1 || !strings.HasSuffix(texts[0], tidyMessage("Sam", "loops.md")) {
			t.Errorf("the next pass's messages %q, want one new session's, ending with the message for loops.md", texts)
		}
		equal(t, "people.md", readFile(t, b.shared("people.md")), _peopleHead+"- 2026-11-03: Ravi Kumar: payments; prefers DMs.\n")
		var reason string
		if err := openDB(t, b.home).QueryRow("SELECT COALESCE(error, '') FROM runs WHERE kind = 'timer'").Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if reason != "" {
			t.Errorf("the tidy failed: %s", reason)
		}
		b.nothingInChat(t, b.r.watch(t).until(t, "the first snapshot", first))
		b.night(t)
		if n := len(b.fake.Requests()); n != 3 {
			t.Errorf("%d model calls after the next night, want 3: both passes counted as tidied", n)
		}
	})

	t.Run("memory.35 a pass under its cost limit goes on in its own session before the next pass", func(t *testing.T) {
		t.Parallel()
		b := passBot(t)
		input, _ := json.Marshal(map[string]string{"file": "people.md",
			"old": "- 2026-11-02: Ravi Kumar: payments.\n- 2026-11-03: Ravi prefers DMs.\n",
			"new": "- 2026-11-03: Ravi Kumar: payments; prefers DMs.\n"})
		near := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_edit", Name: "mcp__memory__edit_memory", Input: string(input)},
			Usage: map[string]int{"input_tokens": 200_000}}
		b.fake.Queue(near, fakeapi.Reply{Text: "Tidied."}, fakeapi.Reply{Text: "Tidied."})
		b.wake(t)
		reqs := b.fake.Requests()
		if len(reqs) != 3 {
			t.Fatalf("%d model calls, want 3: the first pass's two and the next pass's one", len(reqs))
		}
		texts := userTexts(t, reqs[2])
		if len(texts) != 1 || !strings.HasSuffix(texts[0], tidyMessage("Sam", "loops.md")) {
			t.Errorf("the next pass's messages %q, want one new session's, ending with the message for loops.md", texts)
		}
	})
}

func TestTidyFails(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		env   []string
		first fakeapi.Reply
		stop  bool
		error string
	}{
		{"a model error", _retryEnv, fakeapi.Reply{Status: http.StatusInternalServerError}, false, ""},
		{"Stop", nil, fakeapi.Reply{Text: "Reading.", Pause: make(chan struct{})}, true, "stopped"},
		{"the time limit", []string{"REEF_TIMER_LIMIT=2s"}, fakeapi.Reply{Text: "Reading.", Pause: make(chan struct{})}, false, "took too long"},
	} {
		t.Run("memory.23 a failed tidy other than a rate limit ("+tt.name+") leaves nothing in the chat, isn't retried, and the next night's tidy runs as usual", func(t *testing.T) {
			t.Parallel()
			b := newTidyBot(t, tt.env...)
			b.sleep(t)
			b.fake.Queue(tt.first)
			b.rouse(t)
			if tt.first.Pause != nil {
				answering(t, b.fake, 1)
			}
			if tt.stop {
				b.r.stop(t, number(t, b.home, "SELECT id FROM runs WHERE kind = 'timer' AND ended_at IS NULL"))
			}
			b.finished(t)
			var reason string
			if err := openDB(t, b.home).QueryRow("SELECT COALESCE(error, '') FROM runs WHERE kind = 'timer'").Scan(&reason); err != nil {
				t.Fatal(err)
			}
			if reason == "" || (tt.error != "" && reason != tt.error) {
				t.Errorf("the run's error is %q, want %q", reason, cmpOr(tt.error, "a model error"))
			}
			time.Sleep(time.Second) // longer than reefd's first retry wait of 300ms
			if n, runs := len(b.fake.Requests()), number(t, b.home, "SELECT count(*) FROM runs WHERE kind = 'timer'"); n != 1 || runs != 1 {
				t.Errorf("%d model calls and %d tidy runs after the failure, want one each: it is not retried", n, runs)
			}
			b.nothingInChat(t, b.r.watch(t).until(t, "the first snapshot", first))

			b.fake.Queue(fakeapi.Reply{Text: "Tidied."})
			b.night(t)
			if n := len(b.fake.Requests()); n != 2 {
				t.Errorf("%d model calls over two nights, want 2: one each", n)
			}
			if n := number(t, b.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND error IS NULL"); n != 1 {
				t.Errorf("%d tidies ended without an error, want the second", n)
			}
			b.nothingInChat(t, b.r.watch(t).until(t, "the first snapshot", first))
		})
	}
}

func TestTidyRateLimited(t *testing.T) {
	t.Parallel()

	t.Run("memory.30 a tidy that hits a rate limit runs again after the reset and still tidies people.md", func(t *testing.T) {
		t.Parallel()
		const in = 2 * time.Second
		// claude reports a reset time only to a subscription login, so this one has a token and no key.
		b := newTidyBot(t, append(_retryEnv, "ANTHROPIC_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake")...)
		b.sleep(t)
		const (
			before = "- 2026-11-02: Ravi Kumar: payments.\n- 2026-11-03: Ravi prefers DMs.\n"
			after  = "- 2026-11-03: Ravi Kumar: payments; prefers DMs.\n"
		)
		writeFile(t, b.shared("me.md"), _meHead)
		writeFile(t, b.shared("people.md"), _peopleHead+before)
		writeFile(t, b.own("loops.md"), _loopsHead)
		writeFile(t, b.own("done.md"), _doneHead)
		b.tidied(t, "me.md", "loops.md", "done.md")
		input, _ := json.Marshal(map[string]string{"file": "people.md", "old": before, "new": after})
		b.fake.Queue(
			rateLimited(in),
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_people", Name: "mcp__memory__edit_memory", Input: string(input)}},
			fakeapi.Reply{Text: "Tidied."},
		)
		b.rouse(t)
		timerRunsEnded(t, b.home, b.fake, 2) // the rate-limited run, then the retry

		prompts, calls, reset := b.fake.Prompts(), b.fake.RequestTimes(), time.Unix(resetOf(b.fake, in), 0)
		if len(prompts) != 3 || !strings.Contains(prompts[1], tidyMessage("Sam", "people.md")) {
			t.Fatalf("model calls %q, want 3, the second naming people.md", prompts)
		}
		if calls[1].Before(reset) {
			t.Errorf("the tidy ran again at %s, before the reset at %s", calls[1], reset)
		}
		equal(t, "people.md", readFile(t, b.shared("people.md")), _peopleHead+after)
		if n := number(t, b.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND error IS NULL"); n != 1 {
			t.Errorf("%d tidies ended without an error, want the one after the retry", n)
		}
		b.nothingInChat(t, b.r.watch(t).until(t, "the first snapshot", first))
	})
}

func TestTidyClaim(t *testing.T) {
	t.Parallel()

	t.Run("memory.29 a tidy that is stopped gives back people.md: another bot's tidy then takes it", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		bot, second := b.r.bot, b.r.create(t, "Second")
		b.sleep(t)
		writeFile(t, b.shared("me.md"), _meHead)
		writeFile(t, b.shared("people.md"), _peopleHead+"- Priya Shah: infra lead.\n")
		writeFile(t, b.own("loops.md"), _loopsHead)
		writeFile(t, b.own("done.md"), _doneHead)
		b.tidied(t, "me.md", "loops.md", "done.md")
		other := *b
		other.r = b.r.as(second)
		writeFile(t, other.own("loops.md"), _loopsHead)
		writeFile(t, other.own("done.md"), _doneHead)
		other.tidied(t, "loops.md", "done.md")
		b.fake.Queue(
			fakeapi.Reply{Text: "Reading.", Pause: make(chan struct{})},
			fakeapi.Reply{Text: "Tidied."},
		)
		b.rouse(t)
		answering(t, b.fake, 1)
		b.r.as(bot).stop(t, number(t, b.home, "SELECT id FROM runs WHERE kind = 'timer' AND ended_at IS NULL"))
		b.finished(t)

		timer := number(t, b.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", second)
		setNext(t, b.home, timer, b.base.Add(-time.Minute))
		timerRunsEnded(t, b.home, b.fake, 2)

		if prompts := b.fake.Prompts(); len(prompts) != 2 || !strings.Contains(prompts[1], tidyMessage("Sam", "people.md")) {
			t.Errorf("model calls %q, want 2, the second, the other bot's, naming people.md", prompts)
		}
	})
}

func TestTidyRepeats(t *testing.T) {
	t.Parallel()
	t.Run("memory.45 with three bots, repeats in me.md make one card in all, and no bot proposes a declined one again", func(t *testing.T) {
		b := newTidyBot(t)
		bots := []int64{b.r.bot, b.r.create(t, "Second"), b.r.create(t, "Third")}
		const (
			ist   = "- Sam wants times in IST.\n"
			short = "- Sam likes short replies.\n"
			prs   = "- Sam reviews PRs in the morning.\n"
		)
		writeFile(t, b.shared("people.md"), _peopleHead)
		for _, bot := range bots {
			other := *b
			other.r = b.r.as(bot)
			writeFile(t, other.own("loops.md"), _loopsHead)
			writeFile(t, other.own("done.md"), _doneHead)
			other.tidied(t, "loops.md", "done.md")
		}
		// night is every bot's tidy due at once, over me.md with these lines; reefd runs on after it.
		night := func(lines string) {
			t.Helper()
			b.sleep(t)
			writeFile(t, b.shared("me.md"), _meHead+lines)
			b.tidied(t, "me.md", "people.md")
			b.nights++
			for _, bot := range bots {
				timer := number(t, b.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", bot)
				setNext(t, b.home, timer, b.base.Add(-time.Duration(b.nights)*time.Minute))
			}
			b.r = start(t, b.home, b.fake)
			timerRunsEnded(t, b.home, b.fake, b.nights*len(bots))
		}
		cards := func() int64 { return number(t, b.home, "SELECT count(*) FROM cards") }

		night(ist + ist)
		if n := cards(); n != 1 {
			t.Fatalf("%d cards after a night, want one in all", n)
		}
		night(ist + ist + prs)
		if n := cards(); n != 1 {
			t.Fatalf("%d cards after a line was added while the card waits, want the one", n)
		}

		bot := number(t, b.home, "SELECT bot_id FROM cards")
		res := request(t, b.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", b.r.url, bot,
			number(t, b.home, "SELECT id FROM cards")), `{"accept":false}`)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("discard: %d", res.StatusCode)
		}
		night(ist + ist + prs + "- Sam is in Pune.\n")
		if n := cards(); n != 1 {
			t.Fatalf("%d cards after a discard and another line, want the discarded one only", n)
		}

		night(ist + ist + short + short)
		if n := cards(); n != 2 {
			t.Fatalf("%d cards after a new repeat, want one more", n)
		}
		var text string
		if err := openDB(t, b.home).QueryRow("SELECT text FROM cards WHERE state = 'pending'").Scan(&text); err != nil {
			t.Fatal(err)
		}
		equal(t, "the new card's text", text, strings.TrimSuffix(ist+ist+short, "\n"))

		night(ist + strings.TrimSuffix(ist, "\n") + "  \n" + ist)
		if n := cards(); n != 3 {
			t.Fatalf("%d cards after one more copy of the declined line, want one more", n)
		}
		if n := len(b.fake.Requests()); n != 0 {
			t.Errorf("%d model calls, want none", n)
		}
	})

	t.Run("memory.45 the tidy's model can't propose a declined repeat again, whatever else its edit takes", func(t *testing.T) {
		b := newTidyBot(t)
		const (
			ist = "- Sam wants times in IST.\n"
			prs = "- Sam reviews PRs in the morning.\n"
		)
		b.sleep(t)
		writeFile(t, b.shared("me.md"), _meHead+ist+ist)
		writeFile(t, b.shared("people.md"), _peopleHead)
		writeFile(t, b.own("loops.md"), _loopsHead)
		writeFile(t, b.own("done.md"), _doneHead)
		b.tidied(t, "me.md", "people.md", "loops.md", "done.md")
		b.wake(t)
		res := request(t, b.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", b.r.url, b.r.bot,
			number(t, b.home, "SELECT id FROM cards")), `{"accept":false}`)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("discard: %d", res.StatusCode)
		}

		b.sleep(t)
		writeFile(t, b.shared("me.md"), _meHead+ist+prs+strings.TrimSuffix(ist, "\n")+"  \n")
		b.fake.Queue(tidyMe(ist+prs, prs), tidyMe(prs+strings.TrimSuffix(ist, "\n"), prs), fakeapi.Reply{Text: "Tidied."})
		b.wake(t)
		const no = "the owner has their own card for a repeated line of me.md: leave it as it is"
		for i, req := range b.fake.Requests()[1:] {
			if got := toolResults(t, req); !slices.Equal(got, []string{no}) {
				t.Errorf("edit %d answered %q, want %q", i+1, got, no)
			}
		}
		if n := number(t, b.home, "SELECT count(*) FROM cards"); n != 1 {
			t.Errorf("%d cards, want the discarded one only", n)
		}
	})

	t.Run("memory.45 while one bot's tidy has me.md, another's makes no card of it, in code or by its model", func(t *testing.T) {
		b := newTidyBot(t)
		first, second := b.r.bot, b.r.create(t, "Second")
		const noon = "- Sam prefers meetings before noon.\n"
		b.sleep(t)
		writeFile(t, b.shared("me.md"), _meHead+noon)
		writeFile(t, b.shared("people.md"), _peopleHead)
		b.tidied(t, "me.md", "people.md")
		for _, bot := range []int64{first, second} {
			other := *b
			other.r = b.r.as(bot)
			writeFile(t, other.own("loops.md"), _loopsHead+"- 2026-12-20: Ines waits.\n")
			writeFile(t, other.own("done.md"), _doneHead)
			other.tidied(t, "done.md")
		}
		release := make(chan struct{})
		b.fake.Queue(fakeapi.Reply{Text: "Reading.", Pause: release}, tidyMe(noon, ""), fakeapi.Reply{Text: "Tidied."})
		b.rouse(t)
		answering(t, b.fake, 1)
		const ist = "- Sam wants times in IST.\n"
		writeFile(t, b.shared("me.md"), _meHead+noon+ist+ist)
		timer := number(t, b.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", second)
		setNext(t, b.home, timer, b.base.Add(-time.Minute))
		timerRunsEnded(t, b.home, b.fake, 1)
		got := toolResults(t, b.fake.Requests()[2])
		if want := "another bot has me.md to tidy tonight: leave it as it is"; !slices.Equal(got, []string{want}) {
			t.Errorf("edit_memory answered %q, want %q", got, want)
		}
		if n := number(t, b.home, "SELECT count(*) FROM cards"); n != 0 {
			t.Errorf("%d cards, want none", n)
		}
		close(release)
		timerRunsEnded(t, b.home, b.fake, 2)
	})
}

// tidyMe is the tidy model's edit of me.md, from old to with.
func tidyMe(old, with string) fakeapi.Reply {
	c := editMe(old, with)
	return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_me", Name: c.name, Input: c.input}}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// tidyMessage is the tidy prompt, word for word, for this owner and these files.
func tidyMessage(owner, files string) string {
	text := "Tidy these changed memory files: {files}. Read each file completely, then make every change with\n" +
		"`edit_memory`: one edit for each group of lines to merge or remove.\n\n" +
		"Goal: keep each line atomic, concise, and useful for future runs.\n\n" +
		"- Merge lines stating the same fact into one line. Keep the newest\n" +
		"  fact and the earliest date on any open promise or waiting item (wait time is measured from it).\n" +
		"- Trim copied chatter, keep pointers: where a line quotes a message, email or thread that can be\n" +
		"  looked up later, condense it to what it is, who, by when, and its link.\n" +
		"- people.md format: one line per person, holding everything about them, a current temporary note\n" +
		"  included: `- Full name: role or team; how to reach them; what they own.` When two dated facts\n" +
		"  conflict, keep the newer date. Remove temporary notes whose end date is strictly before today.\n" +
		"  Keep distinct people who share a name on separate lines.\n" +
		"- me.md proposals: edits to me.md create approval cards for {owner}. Propose a change only for\n" +
		"  semantic duplicates, contradicting preferences, or condensing me.md when it exceeds ~8 KB, and\n" +
		"  skip anything already pending in <cards>.\n" +
		"- Preserve every name, date, URL and `[stale …]` tag verbatim.\n\n" +
		"Leave any already-tidy file unchanged."
	return strings.NewReplacer("{owner}", owner, "{files}", files).Replace(text)
}

func TestTidyPendingCards(t *testing.T) {
	t.Parallel()
	t.Run("cards.49 the nightly tidy, which writes people.md with no card, isn't told of a change to it that waits for the owner", func(t *testing.T) {
		b := newTidyBot(t)
		b.r.web(t, true)
		for i, c := range []call{{"WebSearch", `{"query":"news"}`},
			remember("people.md", "Lena Ortiz: design"), remember("me.md", "Prefers coffee")} {
			b.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{
				ID: fmt.Sprintf("toolu_p%d", i), Name: c.name, Input: c.input}})
		}
		b.fake.Queue(fakeapi.Reply{Match: _searchType, Text: "Nothing new."}, fakeapi.Reply{Match: _bot, Text: "Done."})
		b.r.send(t, "m1", "any news?")
		if snap := b.r.watch(t).until(t, "the run commits", committed(2)); len(snap.Cards) != 2 {
			t.Fatalf("cards %+v, want one for each file", snap.Cards)
		}
		b.sleep(t)
		writeFile(t, b.shared("people.md"), _peopleHead+"- Ravi Kumar: payments.\n- Ravi prefers DMs.\n")
		b.fake.Queue(fakeapi.Reply{Text: "Tidied."})
		b.wake(t)

		got := lastPrompt(t, b.fake)
		if !strings.Contains(got, `change me.md to "Prefers coffee"`) || !strings.Contains(got, "people.md") {
			t.Fatalf("the tidy's message doesn't name the me.md card and people.md:\n%s", got)
		}
		if strings.Contains(got, "Lena Ortiz") {
			t.Errorf("the tidy was told of the change that waits:\n%s", got)
		}
	})
}
