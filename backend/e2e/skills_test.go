package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

const (
	_skillLead  = "This is Sam's own way of doing this task. Follow it."
	_skillReply = "In this run, what a skill calls your reply goes to notify_owner."
	_skillsHead = "\n<skills>\nThe owner's own ways of doing tasks (read one with read_skill before doing that task):\n"
	_statusDesc = "Writes Sam's weekly status update. Use when asked for a status or weekly update."
	_statusText = "Three bullets: Done, Next, Blocked.\n\nExample:\n- Done: reviewed the retention change."
	_standupSay = "Writes Sam's standup note. Use when asked for a standup."
	_skillHeld  = `{"status":"pending_approval","action":"skill","visible_to_owner":true,"read":["slack"]}`

	_readSkillWords = "Read one of the owner's skills listed in <skills>: its SKILL.md, or with `file` " +
		"another file in the skill's folder. Read it before doing the task it covers."
	_readSkillSchema = `{"type":"object","properties":{"name":{"type":"string"},"file":{"description":` +
		`"a file in the skill's folder that SKILL.md names; default SKILL.md","type":"string"},` +
		`"cursor":{"description":"next_cursor from the previous page, to read the rest","type":"string"}},` +
		`"required":["name"],"$schema":"http://json-schema.org/draft-07/schema#"}`
	_setSkillWords = "Save one of Sam's skills: their own way of doing a task, which you read before " +
		"doing it. Only when Sam asks for a skill or a change to one. First ask what you need, one " +
		"question at a time and at most four, skipping what they already said: what the task is, " +
		"when it applies, the steps or format they want, and an example of a good result. If they " +
		"already told you everything, draft straight away. Then show the draft and end your turn: " +
		"call this only in a later turn, after they agree to that draft. Give the whole skill each call; an existing name (<skills> lists them) " +
		"changes that skill. Write the text as short steps for yourself, with an example. After you " +
		"have read outside content in this session, it shows Sam a card: " +
		"the skill is saved only if they approve it, after your turn. They see the card, so don't " +
		"describe it. Don't retry, and don't say it is saved. Otherwise it returns \"Saved.\": the " +
		"skill is saved and there is no card, so say it is saved."
	_setSkillSchema = `{"type":"object","properties":{"name":{"type":"string","description":"1-64 ` +
		`lowercase letters, digits and hyphens, no hyphen at either end or two in a row, e.g. ` +
		`writing-status-updates; an existing name changes that skill"},"description":{"type":"string",` +
		`"description":"in the third person: what it does and when to use it, e.g. Writes the owner's ` +
		`weekly status update. Use when asked for a status or weekly update."},"text":{"type":"string",` +
		`"description":"the steps, in markdown, under 8,000 characters"}},"required":["name",` +
		`"description","text"],"$schema":"http://json-schema.org/draft-07/schema#"}`
	_skillsParam = `"skills":{"description":"names from <skills> this run needs; their SKILL.md is put ` +
		`in its first message","type":"array","items":{"type":"string"}}`
)

func setSkillCall(name, description, text string) call {
	return call{"mcp__skills__set_skill", `{"name":` + quote(name) + `,"description":` + quote(description) +
		`,"text":` + quote(text) + `}`}
}

func readSkillCall(name, file, cursor string) call {
	in := `{"name":` + quote(name)
	if file != "" {
		in += `,"file":` + quote(file)
	}
	if cursor != "" {
		in += `,"cursor":` + quote(cursor)
	}
	return call{"mcp__skills__read_skill", in + "}"}
}

// firstMessage is the owner's text of a model call's first user message: a new session's <known>
// and the rest.
func firstMessage(t *testing.T, fake *fakeapi.Server, n int) string {
	t.Helper()
	return userTexts(t, fake.Requests()[n])[0]
}

// toolsOf is the tools of a model request exactly as the model was sent them.
func toolsOf(t *testing.T, req json.RawMessage) string {
	t.Helper()
	var body struct {
		Tools json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	return string(body.Tools)
}

// skillBody is the JSON the Memory tab's dialog sends.
func skillBody(name, description, text string) string {
	b, _ := json.Marshal(api.SkillRequest{Name: name, Description: description, Text: text})
	return string(b)
}

// skillOf is the bot's skill of this name in the chat snapshot, nil when it has none.
func skillOf(s api.Snapshot, name string) *api.Skill {
	for _, sk := range s.Skills {
		if sk.Name == name {
			return &sk
		}
	}
	return nil
}

// refusedWith wants a response with this status whose error is exactly text.
func refusedWith(t *testing.T, res *http.Response, status int, text string) {
	t.Helper()
	var e api.Error
	if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status || e.Error != text {
		t.Fatalf("got %d %q, want %d %q", res.StatusCode, e.Error, status, text)
	}
}

// noFile wants no file at path.
func noFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s: %v, want it not to exist", path, err)
	}
}

// readingDeck is a deck whose bot has had one run with no skills, and then has two skills and a
// folder that is none; another bot has one.
func readingDeck(t *testing.T) *deck {
	t.Helper()
	d := newDeck(t)
	bot := d.r.bot
	other := d.r.create(t, "Other")
	d.ask(t, "hello")
	seedSkill(t, d.home, bot, "status-update", _statusDesc, _statusText)
	writeFile(t, skillPath(d.home, bot, "status-update", "examples", "good.md"), "- Done: reviewed the retention change.")
	seedSkill(t, d.home, bot, "standup", _standupSay, "Write the standup note.")
	writeFile(t, skillPath(d.home, bot, "no-skill-md", "notes.md"), "not a skill")
	seedSkill(t, d.home, other, "secret-way", "Another bot's own way.", "Not for this bot.")
	return d
}

func TestSkills(t *testing.T) {
	t.Parallel()

	t.Run("skills.6 read_skill has its fixed name, description and schema, word for word", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		req := d.fake.Requests()[0]
		words, schema := toolDef(t, req, "mcp__skills__read_skill")
		equal(t, "description", words, _readSkillWords)
		equal(t, "schema", schema, _readSkillSchema)
	})

	t.Run("skills.1 a skill is a folder with its SKILL.md, and a bot sees only its own", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		ageLastRun(t, d.home, 2*1e9*3600)
		n := len(d.fake.Requests())
		snap := d.ask(t, "what do you know?", readSkillCall("secret-way", "", ""), readSkillCall("no-skill-md", "", ""))
		want := _skillsHead + "- standup: " + _standupSay + "\n- status-update: " + _statusDesc + "\n</skills>\n</known>"
		if got := firstMessage(t, d.fake, n); !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
		got := d.results(t)
		equal(t, "another bot's skill", got[0], "no skill secret-way; available: standup, status-update")
		equal(t, "a folder with no SKILL.md", got[1], "no skill no-skill-md; available: standup, status-update")
		if names := []string{snap.Skills[0].Name, snap.Skills[1].Name}; len(snap.Skills) != 2 ||
			!slices.Equal(names, []string{"standup", "status-update"}) {
			t.Errorf("the snapshot's skills %+v, want standup and status-update", snap.Skills)
		}
	})

	t.Run("skills.1 a folder whose name breaks the rule or whose SKILL.md is not a file is no skill, and nothing fails", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		bot := d.r.bot
		seedSkill(t, d.home, bot, "Status_Update", "Not a valid name.", "Never listed.")
		if err := os.MkdirAll(skillPath(d.home, bot, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
		ageLastRun(t, d.home, 2*1e9*3600)
		n := len(d.fake.Requests())
		snap := d.ask(t, "which skills?", readSkillCall("Status_Update", "", ""), readSkillCall("x", "", ""))
		want := _skillsHead + "- standup: " + _standupSay + "\n- status-update: " + _statusDesc + "\n</skills>\n</known>"
		if got := firstMessage(t, d.fake, n); !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
		got := d.results(t)
		equal(t, "a name that breaks the rule", got[0], "no skill Status_Update; available: standup, status-update")
		equal(t, "a SKILL.md that is a folder", got[1], "no skill x; available: standup, status-update")
		if len(snap.Skills) != 2 {
			t.Errorf("the snapshot's skills %+v, want standup and status-update", snap.Skills)
		}
		refusedWith(t, d.r.skillCall(t, http.MethodPut, "/x", skillBody("x", _statusDesc, _statusText)), http.StatusNotFound, "no such skill")
		refusedWith(t, d.r.skillCall(t, http.MethodDelete, "/nope", ""), http.StatusNotFound, "no such skill")
		if after := d.now(t); len(after.Skills) != 2 {
			t.Errorf("the stream's skills %+v, want standup and status-update", after.Skills)
		}
	})

	t.Run("skills.36 a folder with a bad name or no SKILL.md shows as broken with only Delete, the bot never sees it", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		bot := d.r.bot
		seedSkill(t, d.home, bot, "Status_Update", "Not a valid name.", "Never listed.")
		ageLastRun(t, d.home, 2*1e9*3600)
		n := len(d.fake.Requests())
		snap := d.ask(t, "which skills?", readSkillCall("Status_Update", "", ""), readSkillCall("no-skill-md", "", ""))

		want := []api.BrokenSkill{
			{Name: "Status_Update", Reason: "name must be 1-64 lowercase letters, digits and hyphens, with no hyphen at either end or two in a row, e.g. writing-status-updates", UsedBy: []string{}},
			{Name: "no-skill-md", Reason: "no SKILL.md in the folder", UsedBy: []string{}},
		}
		if !reflect.DeepEqual(snap.BrokenSkills, want) {
			t.Errorf("the snapshot's broken skills %+v, want %+v", snap.BrokenSkills, want)
		}
		list := "- standup: " + _standupSay + "\n- status-update: " + _statusDesc + "\n</skills>"
		if got := firstMessage(t, d.fake, n); !strings.Contains(got, _skillsHead+list) || strings.Contains(got, "Status_Update") ||
			strings.Contains(got, "no-skill-md") {
			t.Errorf("first message:\n%s\nwant it to list only the skills that load:\n%s", got, list)
		}
		got := d.results(t)
		equal(t, "a name that breaks the rule", got[0], "no skill Status_Update; available: standup, status-update")
		equal(t, "a folder with no SKILL.md", got[1], "no skill no-skill-md; available: standup, status-update")
		if len(snap.Skills) != 2 {
			t.Errorf("the snapshot's skills %+v, want standup and status-update", snap.Skills)
		}

		refusedWith(t, d.r.skillCall(t, http.MethodPut, "/no-skill-md", skillBody("no-skill-md", _statusDesc, _statusText)), http.StatusNotFound, "no such skill")
		for _, name := range []string{"Status_Update", "no-skill-md"} {
			if res := d.r.skillCall(t, http.MethodDelete, "/"+name, ""); res.StatusCode != http.StatusNoContent {
				t.Errorf("DELETE %s: %d, want 204", name, res.StatusCode)
			}
			noFile(t, filepath.Dir(skillPath(d.home, bot, name)))
		}
		if after := d.now(t); len(after.BrokenSkills) != 0 || len(after.Skills) != 2 {
			t.Errorf("the stream's broken skills %+v and skills %+v, want none broken and two skills", after.BrokenSkills, after.Skills)
		}
	})

	t.Run("skills.2 a new session's <known> lists each skill after <timers>", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		d.r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "weekdays 08:30", Prompt: "Read #eng."})
		ageLastRun(t, d.home, 2*1e9*3600)
		n := len(d.fake.Requests())
		d.ask(t, "and now?")
		got := firstMessage(t, d.fake, n)
		want := "</timers>" + _skillsHead + "- standup: " + _standupSay + "\n- status-update: " + _statusDesc +
			"\n</skills>\n</known>"
		if !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
		if first := firstMessage(t, d.fake, 0); strings.Contains(first, "<skills>") {
			t.Errorf("before any skill a first message held a <skills> block:\n%s", first)
		}
	})

	t.Run("skills.3 the system prompt and tools are byte-identical when a skill is added or edited", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		bot := d.r.bot
		req0 := d.fake.Requests()[0]
		before, toolsBefore := sentIn(t, req0).system, toolsOf(t, req0)
		ageLastRun(t, d.home, 2*1e9*3600)
		d.ask(t, "what do you know?")
		seedSkill(t, d.home, bot, "standup", "Edited: Sam's standup note.", "Write the standup note.")
		ageLastRun(t, d.home, 2*1e9*3600)
		n := len(d.fake.Requests())
		d.ask(t, "once more")
		if got := firstMessage(t, d.fake, n); !strings.Contains(got, "\n- standup: Edited: Sam's standup note.\n") ||
			strings.Contains(got, _standupSay) {
			t.Errorf("the edited description is not what <skills> says:\n%s", got)
		}
		for _, i := range []int{1, n} {
			req := d.fake.Requests()[i]
			equal(t, fmt.Sprintf("system prompt of call %d", i), sentIn(t, req).system, before)
			equal(t, fmt.Sprintf("tools of call %d", i), toolsOf(t, req), toolsBefore)
		}
		if !strings.Contains(toolsBefore, "mcp__skills__read_skill") || !strings.Contains(toolsBefore, "mcp__skills__set_skill") {
			t.Errorf("read_skill and set_skill are not there before the first skill: %s", toolsBefore)
		}
	})

	t.Run("skills.35 a skill created between two resumed messages is in the next prompt's list, in the same session", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.ask(t, "hello")
		before := d.fake.Requests()[0]
		seedSkill(t, d.home, d.r.bot, "status-update", _statusDesc, _statusText)
		d.ask(t, "use my new skill")
		last := d.fake.Requests()[len(d.fake.Requests())-1]
		texts := userTexts(t, last)
		wantHead := "<known>\nChanged since you last saw them: skills, routines, cards, Slack links and what you can't use now. " +
			"This copy replaces the earlier one; read a changed file again before relying on what you read before:\n"
		if len(texts) != 2 || !strings.HasPrefix(texts[1], wantHead) ||
			!strings.Contains(texts[1], _skillsHead+"- status-update: "+_statusDesc+"\n</skills>") ||
			!strings.HasSuffix(_nowLine.ReplaceAllString(texts[1], ""), "\n</known>\n\nuse my new skill") {
			t.Errorf("want the second message of the resumed session to send <known> again with the new skill, got %d messages: %q", len(texts), texts)
		}
		equal(t, "system prompt", sentIn(t, last).system, sentIn(t, before).system)
		equal(t, "tools", toolsOf(t, last), toolsOf(t, before))

		d.ask(t, "and once more")
		resumed(t, userTexts(t, d.fake.Requests()[len(d.fake.Requests())-1]), 3, "and once more")

		if err := os.RemoveAll(filepath.Dir(skillPath(d.home, d.r.bot, "status-update"))); err != nil {
			t.Fatal(err)
		}
		d.ask(t, "it is gone")
		texts = userTexts(t, d.fake.Requests()[len(d.fake.Requests())-1])
		if len(texts) != 4 || !strings.HasPrefix(texts[3], wantHead) || strings.Contains(texts[3], "<skills>") {
			t.Errorf("want the next message to send <known> again without the deleted skill, got %d messages: %q", len(texts), texts)
		}
	})

	t.Run("skills.4 read_skill returns SKILL.md after the lead, another file with file, and pages over 16k", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		bot := d.r.bot
		var big strings.Builder
		for i := range 300 {
			fmt.Fprintf(&big, "line %03d %s\n", i, strings.Repeat("x", 90))
		}
		writeFile(t, skillPath(d.home, bot, "status-update", "big.md"), big.String())
		d.ask(t, "do the status update", readSkillCall("status-update", "", ""),
			readSkillCall("status-update", "examples/good.md", ""), readSkillCall("status-update", "big.md", ""))
		got := d.results(t)
		equal(t, "SKILL.md", got[0], _skillLead+"\n\n"+skillMD("status-update", _statusDesc, _statusText))
		equal(t, "another file", got[1], _skillLead+"\n\n- Done: reviewed the retention change.")

		whole := _skillLead + "\n\n" + big.String()
		page1, rest, _ := strings.Cut(got[2], "\nMore follows: call this tool again with `cursor` set to next_cursor to read the rest.\n")
		next := regexp.MustCompile(`^paging: \{"has_more":true,"next_cursor":"(\d+)","total_chars":(\d+)\}$`).FindStringSubmatch(rest)
		if next == nil || next[2] != strconv.Itoa(len([]rune(whole))) || !strings.HasPrefix(whole, page1+"\n") ||
			len([]rune(page1)) > 16_000 || len([]rune(page1)) < 15_000 {
			t.Fatalf("first page of %d chars ends with %q, want a paging line for a total of %d", len([]rune(page1)), rest, len([]rune(whole)))
		}
		total := len([]rune(whole))
		d.ask(t, "and the rest", readSkillCall("status-update", "big.md", next[1]), readSkillCall("status-update", "big.md", "999999"),
			readSkillCall("status-update", "big.md", strconv.Itoa(total)), readSkillCall("status-update", "big.md", strconv.Itoa(total+1)))
		got = d.results(t)
		page2, last, _ := strings.Cut(got[0], "paging: ")
		equal(t, "the last page's paging line", last, fmt.Sprintf(`{"has_more":false,"total_chars":%d}`, len([]rune(whole))))
		if page1+"\n"+strings.TrimSuffix(page2, "\n") != strings.TrimSuffix(whole, "\n") && page1+"\n"+page2 != whole {
			t.Errorf("the two pages do not make the file")
		}
		equal(t, "a cursor past the end", got[1], `bad cursor "999999": use the next_cursor of the last page`)
		equal(t, "a cursor at the end", got[2], fmt.Sprintf(`bad cursor "%d": use the next_cursor of the last page`, total))
		equal(t, "a cursor one past the end", got[3], fmt.Sprintf(`bad cursor "%d": use the next_cursor of the last page`, total+1))
	})

	t.Run("skills.5 read_skill refuses a path outside the skill's folder, a missing file and an unknown name", func(t *testing.T) {
		t.Parallel()
		d := readingDeck(t)
		bot := d.r.bot
		outside := filepath.Join(d.home, "memory", "me.md")
		if err := os.Symlink(skillPath(d.home, bot, "standup"), skillPath(d.home, bot, "status-update", "link.md")); err != nil {
			t.Fatal(err)
		}
		d.ask(t, "try", readSkillCall("status-update", "../standup/SKILL.md", ""),
			readSkillCall("status-update", "../../secret.md", ""), readSkillCall("status-update", outside, ""),
			readSkillCall("status-update", "link.md", ""), readSkillCall("status-update", "nope.md", ""),
			readSkillCall("status-update", "examples", ""), readSkillCall("nope", "", ""),
			readSkillCall("../standup", "", ""))
		got := d.results(t)
		want := []string{
			"../standup/SKILL.md is outside the folder of skill status-update",
			"../../secret.md is outside the folder of skill status-update",
			outside + " is outside the folder of skill status-update",
			"link.md is outside the folder of skill status-update",
			"no file nope.md in skill status-update",
			"no file examples in skill status-update",
			"no skill nope; available: standup, status-update",
			"no skill ../standup; available: standup, status-update",
		}
		if !slices.Equal(got, want) {
			t.Errorf("results:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("skills.45 set_skill on the owner's ask writes SKILL.md and leaves a done card that survives a reload", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		snap := d.ask(t, "save it", setSkillCall("status-update", _statusDesc, "  "+_statusText+"\n\n"),
			setSkillCall("with-colon", "Writes updates: short ones. Use when asked.", "Be short."))
		equal(t, "the result", d.results(t)[0], "Saved.")
		equal(t, "SKILL.md", readFile(t, path), skillMD("status-update", _statusDesc, _statusText))
		equal(t, "a description with a colon", readFile(t, skillPath(d.home, d.r.bot, "with-colon")),
			"---\nname: with-colon\ndescription: \"Writes updates: short ones. Use when asked.\"\n---\nBe short.\n")
		if len(snap.Notices) != 0 || len(snap.Cards) != 2 {
			t.Fatalf("notices %+v, cards %+v, want no notice and two cards", snap.Notices, snap.Cards)
		}
		for i, name := range []string{"status-update", "with-colon"} {
			if c := snap.Cards[i]; c.Kind != api.CardSkill || c.State != api.CardDone || c.Undo != api.UndoOpen ||
				c.After != "m1" || c.Skill == nil || c.Skill.Name != name {
				t.Errorf("card %+v (skill %+v), want a done one for %s after m1", c, c.Skill, name)
			}
		}
		if sk := skillOf(snap, "with-colon"); sk == nil || sk.Description != "Writes updates: short ones. Use when asked." {
			t.Errorf("the snapshot's skills %+v, want the colon description read back", snap.Skills)
		}
		reloaded := d.r.watch(t).until(t, "the first snapshot", first)
		if len(reloaded.Cards) != 2 || reloaded.Cards[0].Undo != api.UndoOpen {
			t.Errorf("after a reload the cards are %+v", reloaded.Cards)
		}
		ageLastRun(t, d.home, 2*1e9*3600)
		n := len(d.fake.Requests())
		d.ask(t, "next day")
		if got := firstMessage(t, d.fake, n); !strings.Contains(got, "\n- status-update: "+_statusDesc+"\n- with-colon: Writes updates: short ones. Use when asked.\n</skills>") {
			t.Errorf("the next session's first message does not list them:\n%s", got)
		}
	})

	t.Run("skills.8 set_skill with an existing name replaces its description and text whole", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		seedSkill(t, d.home, d.r.bot, "status-update", _statusDesc, _statusText)
		seedSkill(t, d.home, d.r.bot, "with-colon", "Writes updates: short ones. Use when asked.", "Be short.")
		snap := d.ask(t, "numbers first", setSkillCall("status-update", "Writes Sam's status update, numbers first.", "Numbers first."))
		equal(t, "SKILL.md", readFile(t, path), skillMD("status-update", "Writes Sam's status update, numbers first.", "Numbers first."))
		if sk := skillOf(snap, "status-update"); sk == nil || sk.Text != "Numbers first." || len(snap.Skills) != 2 {
			t.Errorf("skills %+v, want status-update replaced and with-colon kept", snap.Skills)
		}
	})

	t.Run("skills.9 a rule-breaking skill is refused with the rule and nothing is written", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		seedSkill(t, d.home, d.r.bot, "status-update", "Writes Sam's status update, numbers first.", "Numbers first.")
		rule := "name must be 1-64 lowercase letters, digits and hyphens, with no hyphen at either end or two in a row, e.g. writing-status-updates"
		var calls []call
		var want []string
		for _, name := range []string{"Bad_Name", "-lead", "trail-", "a--b", "", strings.Repeat("a", 65)} {
			calls, want = append(calls, setSkillCall(name, "ok", "ok")), append(want, rule)
		}
		reserved := "name can't contain anthropic or claude"
		calls = append(calls, setSkillCall("my-anthropic-helper", "ok", "ok"), setSkillCall("claude", "ok", "ok"),
			setSkillCall("no-description", "  ", "ok"), setSkillCall("long-description", strings.Repeat("d", 1_025), "ok"),
			setSkillCall("no-text", "ok", " \n "), setSkillCall("long-text", "ok", strings.Repeat("t", 9_120)), setSkillCall("status-update", "ok", strings.Repeat("t", 8_001)))
		want = append(want, reserved, reserved, "description is required: what it does and when to use it",
			"description is 1,025 characters; keep it under 1,024", "text is required: the steps, in markdown", "text is 9,120 characters; keep it under 8,000",
			"text is 8,001 characters; keep it under 8,000")
		snap := d.ask(t, "bad ones", calls...)
		if got := d.results(t); !slices.Equal(got, want) {
			t.Errorf("results:\n%q\nwant:\n%q", got, want)
		}
		for _, name := range []string{"Bad_Name", "-lead", "trail-", "a--b", "my-anthropic-helper", "claude", "no-description", "long-description", "no-text", "long-text"} {
			noFile(t, filepath.Dir(skillPath(d.home, d.r.bot, name)))
		}
		equal(t, "an existing skill is kept", readFile(t, path), skillMD("status-update", "Writes Sam's status update, numbers first.", "Numbers first."))
		if len(snap.Notices) != 0 {
			t.Errorf("notices %+v, want none", snap.Notices)
		}
		d.ask(t, "exactly 8000", setSkillCall("edge", "ok", strings.Repeat("t", 8_000)))
		equal(t, "the result", d.results(t)[0], "Saved.")
	})

	read := slackCall("read_channel", `{"channel_id":"eng"}`)

	t.Run("skills.10 after an outside read set_skill makes a card and Save it writes once", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		snap := d.ask(t, "read #eng, then save my status skill", read, setSkillCall("status-update", _statusDesc, _statusText))
		card := newest(t, snap)
		want := api.SkillChange{Name: "status-update", Description: _statusDesc, Text: _statusText}
		if len(snap.Cards) != 1 || card.Kind != api.CardSkill || card.State != api.CardPending ||
			card.Text != _statusText || !reflect.DeepEqual(card.Skill, &want) {
			t.Errorf("cards %+v (skill %+v), want one pending skill card holding %+v", snap.Cards, card.Skill, want)
		}
		equal(t, "the answer", d.results(t)[1], _skillHeld)
		noFile(t, path)
		if len(snap.Notices) != 0 || len(snap.Skills) != 0 {
			t.Errorf("notices %+v, skills %+v, want nothing before the click", snap.Notices, snap.Skills)
		}

		if _, got := d.click(t, card.ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		equal(t, "SKILL.md", readFile(t, path), skillMD("status-update", _statusDesc, _statusText))
		writeFile(t, path, "the owner's own edit\n")
		if _, again := d.click(t, card.ID, `{"accept":true}`); again.State != api.CardDone {
			t.Errorf("a second click: %+v", again)
		}
		equal(t, "SKILL.md after a second click", readFile(t, path), "the owner's own edit\n")
		if sk := skillOf(d.now(t), "status-update"); sk == nil || sk.Text != "the owner's own edit" {
			t.Errorf("the snapshot's skill %+v", sk)
		}
		d.ask(t, "what happened?")
		d.heard(t, "what happened?", `[Update: Sam saved your skill "status-update"]`)
	})

	t.Run("skills.13 a card whose skill changed since is stale, and a newer card replaces the older pending one", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		seedSkill(t, d.home, d.r.bot, "status-update", _statusDesc, _statusText)
		old := readFile(t, path)
		snap := d.ask(t, "change it", read, setSkillCall("status-update", _statusDesc, "Numbers first."))
		stale := newest(t, snap)
		if stale.Skill == nil || stale.Skill.Old != old || stale.Skill.Text != "Numbers first." {
			t.Fatalf("card %+v (skill %+v), want one changing the skill from %q", stale, stale.Skill, old)
		}
		writeFile(t, path, "changed by hand\n")
		if _, got := d.click(t, stale.ID, `{"accept":true}`); got.State != api.CardStale {
			t.Errorf("click: %+v, want stale", got)
		}
		equal(t, "SKILL.md", readFile(t, path), "changed by hand\n")
		d.ask(t, "what now?")
		d.heard(t, "what now?", `[Update: your skill "status-update" was stale (the skill changed since), nothing saved]`)

		d.ask(t, "first try", read, setSkillCall("status-update", _statusDesc, "Version A."))
		snap = d.ask(t, "second try", read, setSkillCall("status-update", _statusDesc, "Version B."))
		cards := snap.Cards[len(snap.Cards)-2:]
		if got := []string{cards[0].State, cards[1].State}; !slices.Equal(got, []string{api.CardReplaced, api.CardPending}) ||
			cards[0].Text != "Version A." || cards[1].Text != "Version B." {
			t.Fatalf("cards %+v, want A replaced and B pending", cards)
		}
		if _, got := d.click(t, cards[1].ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		equal(t, "SKILL.md", readFile(t, path), skillMD("status-update", _statusDesc, "Version B."))
		d.ask(t, "and?")
		d.heard(t, "and?", `[Update: the card for the skill "status-update" was replaced by a newer one]`,
			`[Update: Sam saved your skill "status-update"]`)
	})

	t.Run("skills.23 an owner edit to a skill with a pending card makes the card stale", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		seedSkill(t, d.home, d.r.bot, "status-update", _statusDesc, _statusText)
		snap := d.ask(t, "try again", read, setSkillCall("status-update", _statusDesc, "Version C."))
		pending := newest(t, snap)
		res := d.r.skillCall(t, http.MethodPut, "/status-update", skillBody("status-update", "Edited by Sam.", "Sam's own words."))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("owner edit: %d", res.StatusCode)
		}
		if got := newest(t, d.now(t)); got.ID != pending.ID || got.State != api.CardPending {
			t.Errorf("the card is %+v, want it still pending until the click", got)
		}
		if _, got := d.click(t, pending.ID, `{"accept":true}`); got.State != api.CardStale {
			t.Errorf("click: %+v, want stale", got)
		}
		equal(t, "SKILL.md", readFile(t, path), skillMD("status-update", "Edited by Sam.", "Sam's own words."))
	})

	t.Run("skills.31 after an outside read a set_skill equal to the current skill answers as a plain save: no card, no write, no notice", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		path := skillPath(d.home, d.r.bot, "status-update")
		seedSkill(t, d.home, d.r.bot, "status-update", "Edited by Sam.", "Sam's own words.")
		before := d.now(t)
		snap := d.ask(t, "same again", read, setSkillCall("status-update", "Edited by Sam.", "Sam's own words."))
		equal(t, "the answer", d.results(t)[1], "Saved.")
		equal(t, "SKILL.md", readFile(t, path), skillMD("status-update", "Edited by Sam.", "Sam's own words."))
		if len(snap.Cards) != len(before.Cards) || len(snap.Notices) != len(before.Notices) {
			t.Errorf("cards %d and notices %d, want %d and %d as before", len(snap.Cards), len(snap.Notices), len(before.Cards), len(before.Notices))
		}
	})

	t.Run("skills.29 a routine or follow-up card whose skill is gone since is stale and writes nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		seedSkill(t, d.home, d.r.bot, "weekly-status", _statusDesc, _statusText)
		_, written, _ := inDays(2)
		snap := d.ask(t, "set both", read,
			setRoutine("Friday brief", "weekdays 16:00", "Send my status.", `,"skills":["weekly-status"]`),
			call{"mcp__timers__schedule_followup", fmt.Sprintf(
				`{"name":"check-ravi","at":%q,"prompt":"Did Ravi reply?","skills":["weekly-status"]}`, written)})
		pending := snap.Cards[len(snap.Cards)-2:]
		if res := d.r.skillCall(t, http.MethodDelete, "/weekly-status", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		for _, c := range pending {
			if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardStale || got.Result != "the skill changed since" {
				t.Errorf("click on the %s card: %+v, want stale: the skill changed since", c.Kind, got)
			}
		}
		if after := d.now(t); routine(after, "Friday brief") != nil || len(followups(after)) != 0 {
			t.Errorf("timers %+v, want none written", after.Timers)
		}
		d.ask(t, "and?")
		d.heard(t, "and?",
			`[Update: your change to the routine "Friday brief" was stale (the skill changed since), nothing set]`,
			`[Update: your follow-up "check-ravi" was stale (the skill changed since), nothing set]`)
	})

	t.Run("skills.12 Edit first saves the edited text, and a blank edit is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		snap := d.ask(t, "a new one", read, setSkillCall("trip-requests", "Words Sam's trip requests. Use when asked for one.", "Dates first."))
		c := newest(t, snap)
		if status, _ := d.click(t, c.ID, `{"accept":true,"text":"  "}`); status != http.StatusBadRequest {
			t.Errorf("a blank edit: %d, want 400", status)
		}
		if _, got := d.click(t, c.ID, `{"accept":true,"text":"Dates first, then the budget."}`); got.State != api.CardDone || got.Final != "Dates first, then the budget." {
			t.Fatalf("click: %+v", got)
		}
		equal(t, "SKILL.md", readFile(t, skillPath(d.home, d.r.bot, "trip-requests")),
			skillMD("trip-requests", "Words Sam's trip requests. Use when asked for one.", "Dates first, then the budget."))
		d.ask(t, "done?")
		d.heard(t, "done?", `[Update: Sam edited and saved your skill "trip-requests"]`)
	})

	t.Run("skills.44 a retried run that saves the same skill writes once and makes one card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=2s")
		set := setSkillCall("status-update", _statusDesc, _statusText)
		use := func(id string) *fakeapi.ToolUse {
			return &fakeapi.ToolUse{ID: id, Name: set.name, Input: set.input}
		}
		d.fake.Queue(fakeapi.Reply{Tool: use("toolu_1")}, fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Tool: use("toolu_2")}, fakeapi.Reply{Text: "Saved."})
		d.r.send(t, "m1", "save my status skill")
		snap := d.feed.until(t, "the retry commits", committed(2))
		equal(t, "the retry was told", d.results(t)[0], "Saved.")
		equal(t, "SKILL.md", readFile(t, skillPath(d.home, d.r.bot, "status-update")), skillMD("status-update", _statusDesc, _statusText))
		if len(snap.Cards) != 1 || snap.Cards[0].State != api.CardDone || snap.Cards[0].After != "m1" || len(snap.Notices) != 0 {
			t.Errorf("cards %+v, notices %+v, want one done card after m1", snap.Cards, snap.Notices)
		}
	})

	t.Run("skills.44 a retried run that proposes the same skill finds its card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=2s")
		set := setSkillCall("status-update", _statusDesc, _statusText)
		use := func(id string) *fakeapi.ToolUse {
			return &fakeapi.ToolUse{ID: id, Name: set.name, Input: set.input}
		}
		read := func(id string) *fakeapi.ToolUse {
			return &fakeapi.ToolUse{ID: id, Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"eng"}`}
		}
		d.fake.Queue(fakeapi.Reply{Tool: read("toolu_1")}, fakeapi.Reply{Tool: use("toolu_2")},
			fakeapi.Reply{Status: http.StatusInternalServerError},
			fakeapi.Reply{Tool: read("toolu_3")}, fakeapi.Reply{Tool: use("toolu_4")}, fakeapi.Reply{Text: "Card's up."})
		d.r.send(t, "m1", "read #eng, then save my status skill")
		snap := d.feed.until(t, "the retry commits", committed(2))
		if len(snap.Cards) != 1 || snap.Cards[0].State != api.CardPending || snap.Cards[0].Kind != api.CardSkill {
			t.Errorf("cards %+v, want the one pending skill card", snap.Cards)
		}
		equal(t, "the retry was told", d.results(t)[1], "This skill is already waiting for Sam's answer.")
		noFile(t, skillPath(d.home, d.r.bot, "status-update"))
	})

	_, written, _ := inDays(2)
	followup := func(skills string) call {
		return call{"mcp__timers__schedule_followup",
			fmt.Sprintf(`{"name":"check-ravi","at":%q,"prompt":"Did Ravi reply?","skills":%s}`, written, skills)}
	}
	timersDeck := func(t *testing.T) *deck {
		d := newDeck(t)
		seedSkill(t, d.home, d.r.bot, "status-update", _statusDesc, _statusText)
		seedSkill(t, d.home, d.r.bot, "standup", _standupSay, "Write the standup note.")
		return d
	}
	// fridayDeck has the Friday brief routine and the check-ravi follow-up, both naming status-update.
	fridayDeck := func(t *testing.T) (*deck, api.Timer) {
		d := timersDeck(t)
		snap := d.ask(t, "brief me every Friday at 4", setRoutine("Friday brief", "weekdays 16:00", "Send my status.", `,"skills":["status-update"]`),
			followup(`["status-update"]`))
		d.set(t, newest(t, snap), `{"accept":true}`)
		return d, *routine(d.now(t), "Friday brief")
	}

	t.Run("skills.16 set_routine and schedule_followup take skills, and an unknown name makes no card or timer", func(t *testing.T) {
		t.Parallel()
		d := timersDeck(t)
		// The follow-up is set before the read, so it applies at once; the routine after it waits.
		snap := d.ask(t, "brief me every Friday at 4", followup(`["status-update"]`),
			slackCall("read_channel", `{"channel_id":"eng"}`),
			setRoutine("Friday brief", "weekdays 16:00", "Send my status.", `,"skills":["status-update"]`),
			setRoutine("Bad brief", "daily 09:00", "x", `,"skills":["status-update","nope"]`),
			followup(`["nope"]`))
		got := d.results(t)
		if !regexp.MustCompile(`^set f\d+ for `).MatchString(got[0]) {
			t.Errorf("the follow-up was answered %q", got[0])
		}
		equal(t, "the routine card", got[2], _routineHeld)
		equal(t, "an unknown skill on a routine", got[3], "no skill nope; available: standup, status-update")
		equal(t, "an unknown skill on a follow-up", got[4], "no skill nope; available: standup, status-update")
		card := newest(t, snap)
		wantCard(t, card, "Send my status.", api.RoutineChange{Name: "Friday brief", Schedule: "weekdays 16:00",
			Skills: []string{"status-update"}, Next: slot(true, 16, 0)})
		if fs := followups(snap); len(snap.Cards) != 2 || len(fs) != 1 || !slices.Equal(fs[0].Skills, []string{"status-update"}) ||
			len(snap.Timers) != 1 {
			t.Errorf("cards %+v, timers %+v, want the follow-up's and the routine's cards and the one follow-up", snap.Cards, snap.Timers)
		}
		if got := d.set(t, card, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("Set it: %+v", got)
		}
		friday := *routine(d.now(t), "Friday brief")
		if !slices.Equal(friday.Skills, []string{"status-update"}) {
			t.Errorf("the routine is %+v, want it to name status-update", friday)
		}

		req := d.fake.Requests()[0]
		words, schema := toolDef(t, req, "mcp__routines__set_routine")
		if !strings.Contains(words, " Name the skills from <skills> the routine's task uses. ") || !strings.Contains(schema, `"rename_to":{"type":"string","description":"a new name for the routine"},`+_skillsParam+`}`) {
			t.Errorf("set_routine:\n%s\n%s", words, schema)
		}
		words, _ = toolDef(t, req, "mcp__skills__set_skill")
		equal(t, "set_skill description", words, _setSkillWords)
		_, schema = toolDef(t, req, "mcp__skills__set_skill")
		equal(t, "set_skill schema", schema, _setSkillSchema)

		refused(t, d.r.timerCall(t, http.MethodPost, "", `{"name":"Lunch","schedule":"daily 12:00","prompt":"Eat.","skills":["nope"]}`),
			"no skill nope; available: standup, status-update")
		refused(t, d.r.patchTimer(t, friday.ID, `{"skills":["standup","nope"]}`), "no skill nope; available: standup, status-update")
		if res := d.r.patchTimer(t, friday.ID, `{"skills":["standup","status-update"]}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		if got := routine(d.now(t), "Friday brief"); !slices.Equal(got.Skills, []string{"standup", "status-update"}) {
			t.Errorf("the routine is %+v, want both skills", got)
		}
	})

	t.Run("skills.17 a timer run gets each SKILL.md in its first message before the timer's prompt, and not in <skills>", func(t *testing.T) {
		t.Parallel()
		d, friday := fridayDeck(t)
		n := len(d.fake.Requests())
		var ended int
		if err := openDB(t, d.home).QueryRow("SELECT count(*) FROM runs WHERE ended_at IS NOT NULL").Scan(&ended); err != nil {
			t.Fatal(err)
		}
		d.fake.Queue(fakeapi.Reply{Text: "Nothing to tell."})
		d.r.runNow(t, friday.ID)
		runsEnded(t, d.home, ended+1)
		if got := len(d.fake.Requests()); got != n+1 {
			t.Errorf("the run made %d model calls, want 1: it has its skill already", got-n)
		}
		first := firstMessage(t, d.fake, n)
		head := `[Routine "Friday brief".` + " Sam" + _howToReachDaily
		want := head + _skillLead + "\n<skill name=\"status-update\">\n" + skillMD("status-update", _statusDesc, _statusText) +
			"</skill>\n" + _skillReply + "\n" + "Send my status."
		if got := said([]string{first})[0]; got != want {
			t.Errorf("the run was asked:\n%s\nwant:\n%s", got, want)
		}
		if !strings.Contains(first, _skillsHead+"- standup: "+_standupSay+"\n</skills>\n<bookmarks>") ||
			strings.Contains(first, "- status-update:") {
			t.Errorf("the <skills> of a timer run:\n%s", first)
		}
	})

	t.Run("skills.25 a timer run naming skills is told its skill's reply goes to notify_owner, and one without skills is not", func(t *testing.T) {
		t.Parallel()
		d, friday := fridayDeck(t)
		n := len(d.fake.Requests())
		var ended int
		if err := openDB(t, d.home).QueryRow("SELECT count(*) FROM runs WHERE ended_at IS NOT NULL").Scan(&ended); err != nil {
			t.Fatal(err)
		}
		plain := d.r.newRoutine(t, api.NewRoutine{Name: "Plain brief", Schedule: "daily 09:00", Prompt: "Say hi."})
		d.fake.Queue(fakeapi.Reply{Text: "Nothing to tell."}, fakeapi.Reply{Text: "Nothing to tell."})
		d.r.runNow(t, friday.ID)
		runsEnded(t, d.home, ended+1)
		d.r.runNow(t, plain.ID)
		runsEnded(t, d.home, ended+2)
		d.deleteTimer(t, plain.ID)
		with, without := firstMessage(t, d.fake, n), firstMessage(t, d.fake, n+1)
		if !strings.Contains(with, "</skill>\n"+_skillReply+"\nSend my status.") {
			t.Errorf("the run with a skill was asked:\n%s", with)
		}
		if !strings.Contains(without, "Say hi.") || strings.Contains(without, _skillReply) {
			t.Errorf("the run without skills was asked:\n%s", without)
		}
	})

	t.Run("timers.49 a routine whose skill is gone or broken runs without it, starts with a notice, and keeps the name", func(t *testing.T) {
		t.Parallel()
		d, friday := fridayDeck(t)
		n := len(d.fake.Requests())
		var ended int
		if err := openDB(t, d.home).QueryRow("SELECT count(*) FROM runs WHERE ended_at IS NOT NULL").Scan(&ended); err != nil {
			t.Fatal(err)
		}
		head := `[Routine "Friday brief".` + " Sam" + _howToReachDaily
		notice := "Friday brief uses status-update, which is gone or broken"
		noticed := func(n int) {
			t.Helper()
			var got []string
			for _, x := range d.now(t).Notices {
				got = append(got, x.Tool+": "+x.File)
			}
			want := slices.Repeat([]string{"skill_gone: " + notice}, n)
			if !slices.Equal(got, want) {
				t.Errorf("the chat's notices %q, want %q", got, want)
			}
		}

		if err := os.Remove(skillPath(d.home, d.r.bot, "status-update")); err != nil {
			t.Fatal(err)
		}
		d.fake.Queue(fakeapi.Reply{Text: "Nothing to tell."})
		d.r.runNow(t, friday.ID)
		runsEnded(t, d.home, ended+1)
		equal(t, "the run with a broken skill was asked", said([]string{firstMessage(t, d.fake, n)})[0],
			head+notice+"\nSend my status.")
		noticed(1)
		wantBroken := []api.BrokenSkill{{Name: "status-update", Reason: "no SKILL.md in the folder", UsedBy: []string{"Friday brief", "check-ravi"}}}
		if got := d.now(t).BrokenSkills; !reflect.DeepEqual(got, wantBroken) {
			t.Errorf("the snapshot's broken skills %+v, want %+v", got, wantBroken)
		}

		if err := os.RemoveAll(filepath.Dir(skillPath(d.home, d.r.bot, "status-update"))); err != nil {
			t.Fatal(err)
		}
		d.fake.Queue(fakeapi.Reply{Text: "Nothing to tell."})
		d.r.runNow(t, friday.ID)
		runsEnded(t, d.home, ended+2)
		equal(t, "the run with a gone skill was asked", said([]string{firstMessage(t, d.fake, n+1)})[0],
			head+notice+"\nSend my status.")
		noticed(2)
		if got := routine(d.now(t), "Friday brief"); !slices.Equal(got.Skills, []string{"status-update"}) {
			t.Errorf("the routine is %+v, want it to keep naming status-update", got)
		}

		seedSkill(t, d.home, d.r.bot, "status-update", _statusDesc, _statusText)
		d.fake.Queue(fakeapi.Reply{Text: "Nothing to tell."})
		d.r.runNow(t, friday.ID)
		runsEnded(t, d.home, ended+3)
		want := head + _skillLead + "\n<skill name=\"status-update\">\n" + skillMD("status-update", _statusDesc, _statusText) +
			"</skill>\n" + _skillReply + "\n" + "Send my status."
		equal(t, "the run after the folder came back was asked", said([]string{firstMessage(t, d.fake, n+2)})[0], want)
		noticed(2)
	})

	t.Run("skills.30 set_routine without skills keeps the routine's skills, and an empty list clears them", func(t *testing.T) {
		t.Parallel()
		d, _ := fridayDeck(t)
		d.readOutside(t)
		old := api.Routine{Name: "Friday brief", Schedule: "weekdays 16:00", Prompt: "Send my status.", Skills: []string{"status-update"}}
		card := newest(t, d.ask(t, "shorter", _listTimers, setRoutine("Friday brief", "weekdays 16:00", "Send my status, shorter.", "")))
		wantCard(t, card, "Send my status, shorter.", api.RoutineChange{Name: "Friday brief", Schedule: "weekdays 16:00",
			Skills: []string{"status-update"}, Next: slot(true, 16, 0), Old: &old})
		if got := d.set(t, card, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("Set it: %+v", got)
		}
		if got := routine(d.now(t), "Friday brief"); !slices.Equal(got.Skills, []string{"status-update"}) {
			t.Errorf("the routine is %+v, want it to still name status-update", got)
		}

		old.Prompt = "Send my status, shorter."
		card = newest(t, d.ask(t, "no skills", setRoutine("Friday brief", "weekdays 16:00", "Send my status, shorter.", `,"skills":[]`)))
		wantCard(t, card, "Send my status, shorter.", api.RoutineChange{Name: "Friday brief", Schedule: "weekdays 16:00",
			Skills: []string{}, Next: slot(true, 16, 0), Old: &old})
		if got := d.set(t, card, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("Set it: %+v", got)
		}
		if got := routine(d.now(t), "Friday brief"); len(got.Skills) != 0 {
			t.Errorf("the routine is %+v, want it to name none", got)
		}
	})

	t.Run("skills.19 a rename or delete that fails leaves the folder and the timers as they were", func(t *testing.T) {
		t.Parallel()
		d, _ := fridayDeck(t)
		bot := d.r.bot
		folder := filepath.Dir(skillPath(d.home, bot, "status-update"))
		fails := func(when string) {
			t.Helper()
			for _, res := range []*http.Response{
				d.r.skillCall(t, http.MethodPut, "/status-update", skillBody("weekly-status", _statusDesc, _statusText)),
				d.r.skillCall(t, http.MethodDelete, "/status-update", ""),
			} {
				if res.StatusCode != http.StatusInternalServerError {
					t.Errorf("%s: %d, want 500", when, res.StatusCode)
				}
			}
			snap := d.now(t)
			if got := routine(snap, "Friday brief").Skills; !slices.Equal(got, []string{"status-update"}) {
				t.Errorf("%s: the routine names %v, want status-update", when, got)
			}
			if got := followups(snap)[0].Skills; !slices.Equal(got, []string{"status-update"}) {
				t.Errorf("%s: the follow-up names %v, want status-update", when, got)
			}
			equal(t, when+": SKILL.md", readFile(t, skillPath(d.home, bot, "status-update")), skillMD("status-update", _statusDesc, _statusText))
			noFile(t, filepath.Join(filepath.Dir(folder), "weekly-status"))
		}

		db := openDB(t, d.home)
		if _, err := db.Exec(`CREATE TRIGGER no_skills BEFORE UPDATE OF skills ON timers
				BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
			t.Fatal(err)
		}
		fails("the timers can't be written")
		if _, err := db.Exec("DROP TRIGGER no_skills"); err != nil {
			t.Fatal(err)
		}

		if err := os.Chmod(folder, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
		fails("the folder can't be written")
		if err := os.Chmod(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("skills.19 renaming a skill updates the timers naming it, and deleting it removes it from them", func(t *testing.T) {
		t.Parallel()
		d, _ := fridayDeck(t)
		bot := d.r.bot
		if got := skillOf(d.now(t), "status-update"); got == nil || !slices.Equal(got.UsedBy, []string{"Friday brief", "check-ravi"}) {
			t.Fatalf("the skill is %+v, want it used by Friday brief and check-ravi", got)
		}
		refusedWith(t, d.r.skillCall(t, http.MethodPut, "/status-update", skillBody("standup", _statusDesc, _statusText)),
			http.StatusBadRequest, "a skill named standup already exists")
		refusedWith(t, d.r.skillCall(t, http.MethodPut, "/nope", skillBody("nope", _statusDesc, _statusText)),
			http.StatusNotFound, "no such skill")

		res := d.r.skillCall(t, http.MethodPut, "/status-update", skillBody("weekly-status", _statusDesc, _statusText))
		var renamed api.Skill
		decode(t, res, &renamed)
		if res.StatusCode != http.StatusOK || !reflect.DeepEqual(renamed, api.Skill{Name: "weekly-status", Description: _statusDesc,
			Text: _statusText, UsedBy: []string{"Friday brief", "check-ravi"}}) {
			t.Fatalf("rename: %d %+v", res.StatusCode, renamed)
		}
		snap := d.now(t)
		if got := routine(snap, "Friday brief").Skills; !slices.Equal(got, []string{"weekly-status"}) {
			t.Errorf("the routine names %v, want weekly-status", got)
		}
		if got := followups(snap)[0].Skills; !slices.Equal(got, []string{"weekly-status"}) {
			t.Errorf("the follow-up names %v, want weekly-status", got)
		}
		noFile(t, filepath.Dir(skillPath(d.home, bot, "status-update")))
		equal(t, "the renamed SKILL.md", readFile(t, skillPath(d.home, bot, "weekly-status")), skillMD("weekly-status", _statusDesc, _statusText))

		if res := d.r.skillCall(t, http.MethodDelete, "/weekly-status", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		snap = d.now(t)
		if got := routine(snap, "Friday brief").Skills; len(got) != 0 {
			t.Errorf("the routine names %v, want none", got)
		}
		if got := followups(snap)[0].Skills; len(got) != 0 {
			t.Errorf("the follow-up names %v, want none", got)
		}
		noFile(t, filepath.Dir(skillPath(d.home, bot, "weekly-status")))
		if len(snap.Skills) != 1 || snap.Skills[0].Name != "standup" {
			t.Errorf("skills %+v, want only standup", snap.Skills)
		}
		refusedWith(t, d.r.skillCall(t, http.MethodDelete, "/weekly-status", ""), http.StatusNotFound, "no such skill")
	})

	t.Run("skills.34 deleting a bot moves its skills to deleted, and a new bot gets a new id and starts with none", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		id := r.create(t, "Second")
		seedSkill(t, home, id, "status-update", _statusDesc, _statusText)
		if snap := r.as(id).watch(t).until(t, "the first snapshot", first); len(snap.Skills) != 1 {
			t.Fatalf("skills %+v, want the one seeded", snap.Skills)
		}

		res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, id), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		moved, _ := filepath.Glob(filepath.Join(home, "deleted", fmt.Sprintf("%d-*-skills", id)))
		if len(moved) != 1 {
			t.Fatalf("deleted folders %v", moved)
		}
		equal(t, "moved SKILL.md", readFile(t, filepath.Join(moved[0], "status-update", "SKILL.md")), skillMD("status-update", _statusDesc, _statusText))
		noFile(t, filepath.Join(home, "bots", strconv.FormatInt(id, 10)))

		again := r.create(t, "Third")
		if again == id {
			t.Fatalf("the new bot has the deleted bot's id %d", id)
		}
		if snap := r.as(again).watch(t).until(t, "the first snapshot", first); len(snap.Skills) != 0 {
			t.Errorf("the new bot's skills %+v, want none", snap.Skills)
		}
	})

	t.Run("skills.24 a skill created, edited or deleted over HTTP shows on an open stream", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		f := r.watch(t)
		f.until(t, "the first snapshot", first)

		res := r.skillCall(t, http.MethodPost, "", skillBody("status-update", _statusDesc, _statusText))
		var made api.Skill
		if err := json.NewDecoder(res.Body).Decode(&made); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusCreated || !reflect.DeepEqual(made, api.Skill{Name: "status-update",
			Description: _statusDesc, Text: _statusText, UsedBy: []string{}}) {
			t.Fatalf("create: %d %+v", res.StatusCode, made)
		}
		f.until(t, "the new skill", func(s api.Snapshot) bool { return skillOf(s, "status-update") != nil })
		equal(t, "SKILL.md", readFile(t, skillPath(home, r.bot, "status-update")), skillMD("status-update", _statusDesc, _statusText))

		if res := r.skillCall(t, http.MethodPut, "/status-update", skillBody("status-update", "Edited.", "Edited text.")); res.StatusCode != http.StatusOK {
			t.Fatalf("edit: %d", res.StatusCode)
		}
		f.until(t, "the edit", func(s api.Snapshot) bool {
			sk := skillOf(s, "status-update")
			return sk != nil && sk.Description == "Edited." && sk.Text == "Edited text."
		})
		if res := r.skillCall(t, http.MethodDelete, "/status-update", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		f.until(t, "the delete", func(s api.Snapshot) bool { return len(s.Skills) == 0 })
	})

	t.Run("skills.32 creating a skill over HTTP refuses a taken name or one that breaks the rule, with a 400, and writes nothing", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		r := start(t, home, fake)
		seedSkill(t, home, r.bot, "status-update", _statusDesc, _statusText)

		refusedWith(t, r.skillCall(t, http.MethodPost, "", skillBody("status-update", _statusDesc, _statusText)),
			http.StatusBadRequest, "a skill named status-update already exists")
		refusedWith(t, r.skillCall(t, http.MethodPost, "", skillBody("Bad_Name", _statusDesc, _statusText)),
			http.StatusBadRequest, "name must be 1-64 lowercase letters, digits and hyphens, with no hyphen at either end or two in a row, e.g. writing-status-updates")
		noFile(t, filepath.Dir(skillPath(home, r.bot, "Bad_Name")))
		equal(t, "SKILL.md", readFile(t, skillPath(home, r.bot, "status-update")), skillMD("status-update", _statusDesc, _statusText))
	})

	t.Run("skills.33 each skill tool call shows its sentence", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ tool, input, want string }{
			{"mcp__skills__read_skill", `{"name":"status-update"}`, "Opening one of your skills\u2026"},
			{"mcp__skills__set_skill", setSkillCall("status-update", _statusDesc, _statusText).input, "Saving a skill\u2026"},
		} {
			t.Run(c.tool, func(t *testing.T) {
				t.Parallel()
				fake := fakeapi.New(t)
				release := make(chan struct{})
				fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: c.tool, Input: c.input}},
					fakeapi.Reply{Text: "Done.", Pause: release})
				home := t.TempDir()
				r := start(t, home, fake)
				seedSkill(t, home, r.bot, "status-update", _statusDesc, _statusText)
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
}
