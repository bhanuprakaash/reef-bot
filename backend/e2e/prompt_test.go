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
		if strings.Contains(sys, "{") || strings.Count(sys, "Sam") != 23 {
			t.Errorf("{owner} left, or not 23 Sams:\n%s", sys)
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
	setRoutine("Brief", "daily 09:00", "Check the news.", ""),
	{"mcp__setup__set_persona", `{"text":"You help Sam plan their week."}`},
	setSkillCall("weekly-update", "Writes the weekly update.", "Collect the week's notes."),
	readSkillCall("weekly-update", "", ""),
	scheduleCall("check fares", "2099-01-01 09:00", "Check fares."),
	{"mcp__timers__list_timers", `{}`},
	cancelCall("f2"),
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
