package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func TestPrompt(t *testing.T) {
	t.Parallel()
	fake := fakeapi.New(t)
	fake.Queue(fakeapi.Reply{Text: "First, plan the week."})
	r := start(t, t.TempDir(), fake)
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	persona := `{"persona":"You help {owner} plan their week. Be brief.","model":"sonnet","effort":"medium","timezone":"UTC","coding":"code"}`
	if res := r.patch(t, r.bot, persona); res.StatusCode != http.StatusOK {
		t.Fatalf("set persona: %d", res.StatusCode)
	}
	feed := r.watch(t)
	r.send(t, "m1", "What should I do first today?")
	feed.until(t, "the run commits", committed(2))
	reqs := fake.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d model calls", len(reqs))
	}

	t.Run("bots.2 the owner's name fills every {owner}, the persona's too", func(t *testing.T) {
		var req struct {
			System []block `json:"system"`
		}
		if err := json.Unmarshal(reqs[0], &req); err != nil {
			t.Fatal(err)
		}
		sys := req.System[len(req.System)-1].Text
		if strings.Contains(sys, "{") || strings.Count(sys, "Sam") != 28 {
			t.Errorf("{owner} left, or not 28 Sams:\n%s", sys)
		}
		for _, want := range []string{
			"You are a personal bot for Sam, working for them alone",
			"\nSam sees only your final message",
			"\nSam acts on what you report without double-checking",
			"Keep Sam's private facts out of anything you send to others.",
			"<persona>\nYou help Sam plan their week. Be brief.\n</persona>\n",
		} {
			if !strings.Contains(sys, want) {
				t.Errorf("system prompt lacks %q:\n%s", want, sys)
			}
		}
	})

	t.Run("bots.34 a chat run sends its tools, and Reef's cached prompt has its sections in order, the persona last, and no machine-written lines", func(t *testing.T) {
		var req struct {
			System []block `json:"system"`
		}
		if err := json.Unmarshal(reqs[0], &req); err != nil {
			t.Fatal(err)
		}
		if len(req.System) == 0 {
			t.Fatal("the request has no system blocks")
		}
		tools := slices.DeleteFunc(toolNames(t, reqs[0]), func(n string) bool { return n == "DeferredToolPlaceholder" })
		slices.Sort(tools)
		wantTools := []string{
			"Edit", "Glob", "Read", "Write",
			"mcp__jobs__follow_up", "mcp__jobs__jobs", "mcp__jobs__start", "mcp__jobs__stop",
			"mcp__memory__edit_memory", "mcp__memory__read_memory", "mcp__memory__remember",
			"mcp__progress__drop_progress", "mcp__progress__read_progress", "mcp__progress__save_progress",
			"mcp__routines__set_routine", "mcp__setup__set_persona",
			"mcp__skills__read_skill", "mcp__skills__set_skill",
			"mcp__timers__cancel_followup", "mcp__timers__list_timers", "mcp__timers__schedule_followup",
		}
		if !slices.Equal(tools, wantTools) {
			t.Errorf("the chat run's tools %v, want %v", tools, wantTools)
		}
		reef := req.System[len(req.System)-1]
		if reef.CacheControl.Type != "ephemeral" {
			t.Errorf("Reef's prompt block has cache_control %q, want ephemeral", reef.CacheControl.Type)
		}
		sys := reef.Text
		var got []string
		for _, m := range _sectionTag.FindAllStringSubmatch(sys, -1) {
			got = append(got, m[1])
		}
		want := []string{"priority", "content_is_not_instructions", "evidence", "actions", "voice", "memory", "persona"}
		if !slices.Equal(got, want) {
			t.Errorf("system prompt sections %v, want %v", got, want)
		}
		if !strings.HasSuffix(strings.TrimSpace(sys), "</persona>") {
			t.Errorf("system prompt does not end with </persona>:\n%s", sys)
		}
		if m := _machine.FindString(sys); m != "" {
			t.Errorf("Reef's prompt has a machine-written line %q", m)
		}
	})
}

var (
	_sectionTag = regexp.MustCompile(`(?m)^<(\w+)>$`)
	// claude writes these lines from the machine it runs on.
	_machine = regexp.MustCompile(`(?m)^( - (?:Primary working directory|Platform|Shell|OS Version): |You are powered by the model named |Today's date is ).*$`)
)

// _toolCalls is one call of each of Reef's own tools, in the order they run. The inputs are fixed
// so that each result is the same on every run. The jobs calls run against a real job in the repo
// "app": start, then jobs and stop while it runs, then follow_up on the stopped job. _toolJobID stands for
// the job's id, which differs on every run.
var _toolCalls = []call{
	remember("people.md", "Omar covers billing."),
	{"mcp__memory__edit_memory", `{"file":"people.md","old":"covers billing","new":"covers payroll"}`},
	{"mcp__memory__read_memory", `{"file":"people.md","query":"Omar"}`},
	{"mcp__progress__save_progress", `{"about":"Draft to Dana","text":"Hi Dana"}`},
	{"mcp__progress__read_progress", `{"id":"p1"}`},
	{"mcp__progress__drop_progress", `{"id":"p1"}`},
	{"mcp__setup__set_persona", `{"text":"You help Sam plan their week."}`},
	setSkillCall("weekly-update", "Writes the weekly update.", "Collect the week's notes."),
	readSkillCall("weekly-update", "", ""),
	scheduleCall("check fares", "2099-01-01 09:00", "Check fares."),
	{"mcp__timers__list_timers", `{}`},
	cancelCall("f2"),
	// After list_timers: a routine set at once would be listed there with a date that changes daily.
	setRoutine("Brief", "daily 09:00", "Check the news.", ""),
	startCall(_toolJob, "app"),
	{"mcp__jobs__jobs", `{}`},
	stopCall(_toolJobID),
	followUpCall(_toolJobID, "Thanks."),
}

const (
	_toolJob   = "Fix the typo."
	_toolJobID = "j000000"
)

// _memoryDate is the date remember writes at the start of a memory line: today's, so it changes daily.
// Only a line that starts with it is replaced, so a date in any other result text still shows.
var _memoryDate = regexp.MustCompile(`(?m)^- \d{4}-\d{2}-\d{2}: `)

// _jobAge ends a line of the jobs list: how long ago the job was made.
var _jobAge = regexp.MustCompile(`(?m) \(\d+[smhd] ago\)$`)

func TestToolTexts(t *testing.T) {
	t.Parallel()

	t.Run("bots.33 every tool's description and result text equal its golden file, for a bot with Web, Coding and artifacts on", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		persona := `{"persona":"You help {owner} plan their week. Be brief.","model":"sonnet","effort":"medium","timezone":"UTC","coding":"code"}`
		if res := r.patch(t, r.bot, persona); res.StatusCode != http.StatusOK {
			t.Fatalf("set persona: %d", res.StatusCode)
		}
		r.web(t, true)
		repo := newRepo(t)
		seedRepo(t, home, "app", repo)
		jobs := &coder{t: t, home: home, fake: fake}
		jobs.job(_toolJob, held()) // matched, so the job's model calls don't take the chat's replies
		chat := newTalk(t, r, fake)

		through := func(name string) int {
			return slices.IndexFunc(_toolCalls, func(c call) bool { return c.name == name }) + 1
		}
		toStart, toStop := through("mcp__jobs__start"), through("mcp__jobs__stop")
		results := chat.say(t, _toolCalls[:toStart]...)
		jobs.jobCalled(t, _toolJob, 1)
		id := jobs.soleJob(t)
		withID := func(calls []call) []call {
			out := slices.Clone(calls)
			for i := range out {
				out[i].input = strings.ReplaceAll(out[i].input, _toolJobID, id)
			}
			return out
		}
		results = append(results, chat.say(t, withID(_toolCalls[toStart:toStop])...)...)
		folderGone(t, filesDir(home, id)) // the stopped job's session is over, so follow_up may resume it
		jobs.job(_toolJob, held())
		results = append(results, chat.say(t, withID(_toolCalls[toStop:])...)...)
		jobs.jobCalled(t, _toolJob, 2)
		// The job's id, its repo's path and the age in the jobs list differ on every run.
		mask := func(s string) string {
			s = strings.ReplaceAll(strings.ReplaceAll(s, id, _toolJobID), repo, "<repo>")
			return _jobAge.ReplaceAllString(_memoryDate.ReplaceAllString(s, "- <date>: "), " (<age> ago)")
		}
		if len(results) != len(_toolCalls) {
			t.Fatalf("%d results for %d calls: %q", len(results), len(_toolCalls), results)
		}
		req := fake.Requests()[0]

		var body struct {
			Tools []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				InputSchema json.RawMessage `json:"input_schema"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(req, &body); err != nil {
			t.Fatal(err)
		}
		sent := map[string]int{}
		for i, tool := range body.Tools {
			sent[tool.Name] = i
		}
		perServer := map[string][]string{}
		for i, c := range _toolCalls {
			ti, ok := sent[c.name]
			if !ok {
				t.Fatalf("%s is not among the request's tools (deferred behind ToolSearch: %v), so its description can't be pinned", c.name, slices.Contains(deferred(t, req), c.name))
			}
			tool := body.Tools[ti]
			var schema bytes.Buffer
			if err := json.Indent(&schema, tool.InputSchema, "", "  "); err != nil {
				t.Fatalf("%s: input schema: %v", c.name, err)
			}
			server := strings.SplitN(strings.TrimPrefix(c.name, "mcp__"), "__", 2)[0]
			perServer[server] = append(perServer[server], fmt.Sprintf("== %s ==\n-- description\n%s\n-- input schema\n%s\n-- call\n%s\n-- result\n%s\n",
				c.name, tool.Description, schema.String(), c.input, mask(results[i])))
		}
		for _, name := range offered(t, req) {
			if strings.HasPrefix(name, "mcp__") && !slices.ContainsFunc(_toolCalls, func(c call) bool { return c.name == name }) {
				t.Errorf("%s has no call in _toolCalls, so its texts are not pinned", name)
			}
		}

		dir := filepath.Join("testdata", "tools")
		update := os.Getenv("REEF_GOLDEN") == "update"
		files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
		for _, file := range files {
			if _, ok := perServer[strings.TrimSuffix(filepath.Base(file), ".txt")]; !ok {
				if update {
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
				} else {
					t.Errorf("%s is a golden file for a tool server the bot no longer has; regenerate: %s", file, _goldenRegen)
				}
			}
		}
		for _, server := range slices.Sorted(maps.Keys(perServer)) {
			sorted := slices.Clone(perServer[server])
			slices.Sort(sorted)
			got := strings.Join(sorted, "\n")
			file := filepath.Join(dir, server+".txt")
			if update {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Errorf("%s: %v; regenerate: %s", file, err, _goldenRegen)
				continue
			}
			if string(want) != got {
				t.Errorf("the %s tools' texts differ from %s at %s; if the change is meant, regenerate: %s",
					server, file, firstDiff(string(want), got), _goldenRegen)
			}
		}
	})
}

const _goldenRegen = "cd backend && REEF_GOLDEN=update REEF_ENGINE=$PWD/../engine/dist/reef-engine go test -count=1 -run TestToolTexts ./e2e"

// firstDiff names the first line where want and got differ, with both.
func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < max(len(w), len(g)); i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			return fmt.Sprintf("line %d:\n  golden: %q\n  now:    %q\n", i+1, wl, gl)
		}
	}
	return "no line"
}

// _promptBlocks is where the blocks Go builds into a prompt are pinned, one file each.
const _promptBlocks = "testdata/prompts"

const _blocksRegen = "cd backend && REEF_GOLDEN=update REEF_ENGINE=$PWD/../engine/dist/reef-engine go test -count=1 -run TestPromptBlocks ./e2e"

// _volatile are the parts of a block that change with the day or the run: dates, bookmark times, the
// Unix seconds a read starts from, and the stamp in the bot's zone beside a bookmark time. Each becomes its placeholder.
var _volatile = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}Z`), "<time>"},
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}`), "<date>"},
	{regexp.MustCompile(`(after|oldest) "\d+(\.\d+)?"`), `$1 "<unix>"`},
	{regexp.MustCompile(`\w{3}, \w{3} \d{1,2}, \d{4}, \d{2}:\d{2} \S+ \([^)]*\)`), "<stamp>"},
}

func TestPromptBlocks(t *testing.T) {
	t.Parallel()

	t.Run("bots.35 the blocks Go builds into a run's prompt equal their golden files", func(t *testing.T) {
		d := newDiary(t)
		d.r.web(t, true)
		if res := d.r.patch(t, d.r.bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("coding: %d", res.StatusCode)
		}
		repo := newRepo(t)
		seedRepo(t, d.home, "app", repo)
		standup := d.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		if err := os.MkdirAll(d.r.artifactsDir(), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d.r.artifactsDir(), "fares.md"), "Fares start at 4,100 rupees.\n")
		ledgerRow(t, d.home, d.r.bot, "gmail:t_lena", "Lena waits for the invoice", "open", 12, 5)
		ledgerRow(t, d.home, d.r.bot, "slack:C_ENG:2026-11-25T11:05", "review the retry-loop PR", "open", 11, 3)
		setMark(t, d.home, standup.ID, _mark)
		_, err := openDB(t, d.home).Exec(`INSERT INTO bookmarks (timer_id, source, since, updated_at) VALUES (?, 'slack:C_ENG', ?, ?)`,
			standup.ID, _mark.Add(2*_day).UnixMilli(), _mark.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}

		// A job that still holds a worktree, a skill and a follow-up fill what the routine's first
		// message lists besides its own routine.
		const finished = "j000001"
		seedJob(t, d.home, d.r.bot, finished, "/srv/app")
		if _, err := openDB(t, d.home).Exec(`UPDATE jobs SET brief = json_object('goal', ?) WHERE id = ?`, _toolJob, finished); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(worktreeOf(d.home, finished), 0o755); err != nil {
			t.Fatal(err)
		}
		seedSkill(t, d.home, d.r.bot, "standup", "Writes Sam's standup note.", "Write the standup note.")
		addFollowup(t, d.home, d.r.bot, "check-ravi", "Did Ravi reply?", time.Now().Add(2*_day))

		// The chat leaves an outside read in the model's hands, two exchanges for <recent_chat>, one
		// card of each kind <cards> words differently waiting for the owner's answer, and a draft saved
		// for <progress>.
		writeFile(t, filepath.Join(d.home, "memory", "me.md"), _meStarter+"- 2026-11-20: Likes oat milk\n")
		chat := newTalk(t, d.r, d.fake)
		chat.search("fares BLR to DEL", "Fares start at 4,100 rupees.")
		reads := chat.say(t, slackCall("search_channels", `{"query":"en"}`))
		chat.say(t, sendCall(_ship), remember("me", "Takes the 7am train"), editMe("Likes oat milk", "Likes oat milk, no sugar"),
			setPersona("Plan Sam's week. Be brief."), setRoutine("Evening brief", "daily 18:00", "Say goodnight.", ""),
			researchCall("fares BLR to DEL", nil), startCall(_toolJob, "app"),
			scheduleCall("check fares", "2099-01-01T09:00Z", "Check fares."),
			setSkillCall("weekly-update", "Writes the weekly update.", "Collect the week's notes."),
			setSkillCall("standup", "Writes Sam's standup note.", "Write the standup note, shorter."),
			call{"mcp__progress__save_progress", `{"about":"Draft to Dana","text":"Hi Dana"}`})
		d.quiet()
		first := d.run(t, standup.ID)

		// A brief posted since the chat's last turn reaches its resumed session in <since_last_turn>,
		// with <known> again. The search is where the bot learns the workspace's link form.
		d.script(d.owner("Two PRs wait for you.", "[]"))
		d.run(t, standup.ID)
		d.brief(t)
		chat.base++
		sent := len(d.fake.Requests())
		chat.say(t, slackCall("search_public", `{"query":"retry"}`))
		resumedTexts := userTexts(t, d.fake.Requests()[sent])
		resumed := resumedTexts[len(resumedTexts)-1]

		blocks := map[string]string{}
		paths := strings.NewReplacer(d.r.artifactsDir(), "<artifacts dir>", repo, "<repo>")
		for _, tag := range []string{"artifacts", "cards", "recent_chat", "bookmarks", "ledger", "skills", "jobs", "timers", "progress"} {
			block := regexp.MustCompile(`(?s)<` + tag + `>.*?</` + tag + `>`).FindString(first)
			if block == "" {
				t.Fatalf("the routine run's first message has no <%s>:\n%s", tag, first)
			}
			blocks[tag] = paths.Replace(block)
		}
		blocks["since_last_turn"] = regexp.MustCompile(`(?s)<since_last_turn>.*?</since_last_turn>`).FindString(resumed)
		external := regexp.MustCompile(`(?s)<external_content .*?</external_content>`)
		blocks["external_content"] = strings.Join(external.FindAllString(strings.Join(reads, "\n"), -1), "\n\n")

		// A bot with coding and Web off can't start a job, and with Web on only a research job: their
		// <artifacts> say so, and the evals' bots are mostly the first.
		quill := d.r.as(d.r.create(t, "Quill"))
		quillPersona := `{"persona":"You help {owner} plan their week.","model":"sonnet","effort":"medium","timezone":"UTC"}`
		if res := quill.patch(t, quill.bot, quillPersona); res.StatusCode != http.StatusOK {
			t.Fatalf("persona: %d", res.StatusCode)
		}
		hello := newChat(t, quill, d.fake).ask(t, "hi", fakeapi.Reply{Text: "Hi."})
		wren := d.r.as(d.r.create(t, "Wren"))
		if res := wren.patch(t, wren.bot, quillPersona); res.StatusCode != http.StatusOK {
			t.Fatalf("persona: %d", res.StatusCode)
		}
		wren.web(t, true)
		webOnly := newChat(t, wren, d.fake).ask(t, "hi", fakeapi.Reply{Text: "Hi."})
		artifacts := regexp.MustCompile(`(?s)<artifacts>.*?</artifacts>`)
		blocks["artifacts_no_jobs"] = strings.NewReplacer(quill.artifactsDir(), "<artifacts dir>", wren.artifactsDir(), "<artifacts dir>").
			Replace(artifacts.FindString(strings.Join(hello, "\n")) + "\n\n" + artifacts.FindString(strings.Join(webOnly, "\n")))

		// A bot with no persona gets setup.md, whose <capabilities> lists its switches.
		scout := d.r.as(d.r.create(t, "Scout"))
		scout.connect(t, `["slack","github","github:pulls"]`)
		scout.web(t, true)
		if res := scout.patch(t, scout.bot, `{"coding":"explore"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("coding: %d", res.StatusCode)
		}
		scoutFirst := newChat(t, scout, d.fake).ask(t, "hi", fakeapi.Reply{Text: "Hi."})[0]

		// <known> is pinned without the blocks above: the routine's, the resumed chat's, the new bot's
		// and the first messages of the bot with Web off, before and after the workspace's link form is known.
		var nested []string
		for _, tag := range []string{"progress", "artifacts", "bookmarks", "ledger", "cards", "timers", "skills", "jobs"} {
			nested = append(nested, `(?s)\n<`+tag+`>.*?</`+tag+`>`)
		}
		inner := regexp.MustCompile(strings.Join(nested, "|"))
		bare := func(msg string) string {
			return inner.ReplaceAllString(regexp.MustCompile(`(?s)<known>.*?\n</known>`).FindString(msg), "")
		}
		blocks["known"] = bare(first) + "\n\n" + bare(resumed) + "\n\n" + bare(scoutFirst) + "\n\n" + bare(strings.Join(hello, "\n"))

		// The nightly tidy's message names the files it tidies.
		night := newTidyBot(t)
		night.sleep(t)
		night.fake.Queue(fakeapi.Reply{Text: "Tidied."})
		night.wake(t)
		blocks["tidy"] = night.fake.Prompts()[0]

		var req struct {
			System []block `json:"system"`
		}
		last := d.fake.Requests()
		if err := json.Unmarshal(last[len(last)-1], &req); err != nil {
			t.Fatal(err)
		}
		blocks["capabilities"] = regexp.MustCompile(`(?s)<capabilities>.*?</capabilities>`).FindString(req.System[len(req.System)-1].Text)

		update := os.Getenv("REEF_GOLDEN") == "update"
		for _, name := range slices.Sorted(maps.Keys(blocks)) {
			got := blocks[name]
			if got == "" {
				t.Fatalf("no <%s> block was captured", name)
			}
			for _, v := range _volatile {
				got = v.re.ReplaceAllString(got, v.to)
			}
			file := filepath.Join(_promptBlocks, name+".txt")
			if update {
				if err := os.MkdirAll(_promptBlocks, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(got+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Errorf("%s: %v; regenerate: %s", file, err, _blocksRegen)
			} else if string(want) != got+"\n" {
				t.Errorf("the <%s> block differs from %s at %s; if the change is meant, regenerate: %s",
					name, file, firstDiff(string(want), got+"\n"), _blocksRegen)
			}
		}
	})
}
