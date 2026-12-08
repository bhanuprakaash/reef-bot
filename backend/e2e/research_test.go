//go:build jobs

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	"reefbot/internal/fakeslack"
)

const (
	_findings = "## Status\nsuccess\n## Answer\nFares start at 4,100 rupees.\n## Sources\n- https://example.com/fares\n" +
		"## Not confirmed\nTuesday's fare.\n## Notes\nNone."

	_researchRule = "You can't change anything: you only search and read the web. Answer from what you found. " +
		"End your final message with a report under exactly these headings: ## Status (one of: success, " +
		"partial, blocked), ## Answer, ## Sources (a URL for each claim in the Answer), ## Not confirmed " +
		"(what you could not check), ## Notes. If you need the owner's answer to go on, set Status to " +
		"blocked and put the question under Notes."
)

// heldAfter is set_persona's result during setup once the session has read what read says.
func heldAfter(read string) string {
	return "Not set yet: this run has " + read + ", so Sam sees a card for it. Don't retry, don't say it is " +
		"set, and don't mention the card, approving or waiting: a word like \"Got it.\" is enough for it."
}

// newResearcher is a coder whose bot has Web on and Coding as mode.
func newResearcher(t *testing.T, mode string) *coder {
	t.Helper()
	c := newCoderOn(t, mode)
	c.r.web(t, true)
	return c
}

// research queues the model's replies to the research job whose question holds marker.
func (c *coder) research(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "Question: " + marker
		c.fake.Queue(r)
	}
}

// searches queues the research job's WebSearch and the answer claude's search call gets.
func (c *coder) searches(marker, query string, answer fakeapi.Reply) {
	c.research(marker, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_search_" + marker, Name: "WebSearch",
		Input: toolInput(map[string]any{"query": query})}})
	answer.Match = _searchType
	c.fake.Queue(answer)
}

// fetches queues the research job's WebFetch of url and the summary claude's fetch call gets.
func (c *coder) fetches(marker, url string, summary fakeapi.Reply) {
	c.research(marker, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_fetch_" + marker, Name: "WebFetch",
		Input: toolInput(map[string]any{"url": url, "prompt": "the fares"})}})
	summary.Match = "Web page content:"
	c.fake.Queue(summary)
}

func researchCall(goal string, more map[string]any) call {
	in := map[string]any{"goal": goal, "kind": "research"}
	for k, v := range more {
		in[k] = v
	}
	return call{"mcp__jobs__start", toolInput(in)}
}

// researched waits until the research job whose question holds marker has made n model calls and
// returns them.
func (c *coder) researched(t *testing.T, marker string, n int) []json.RawMessage {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reqs := c.requests("Question: " + marker); len(reqs) >= n {
			return reqs
		}
	}
	t.Fatalf("the research job %s made fewer than %d model calls", marker, n)
	return nil
}

// folderOf is the folder a research job works in.
func folderOf(t *testing.T, home, id string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(real, "jobs", id)
}

// folderGone waits until the folder is gone.
func folderGone(t *testing.T, dir string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
	}
	t.Errorf("%s is still there", dir)
}

// briefOf is the brief the job was stored with.
func briefOf(t *testing.T, home, id string) (limits map[string]float64) {
	t.Helper()
	var raw string
	if err := openDB(t, home).QueryRow("SELECT COALESCE(json_extract(brief, '$.limits'), '{}') FROM jobs WHERE id = ?", id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &limits); err != nil {
		t.Fatal(err)
	}
	return limits
}

// clearPersona puts the bot in setup, where set_persona saves at once unless the session has read
// outside content.
func clearPersona(t *testing.T, c *coder) {
	t.Helper()
	if res := c.r.patch(t, c.r.bot, `{"persona":""}`); res.StatusCode != http.StatusOK {
		t.Fatalf("clear the persona: %d", res.StatusCode)
	}
}

func TestJobsResearch(t *testing.T) {
	t.Parallel()

	t.Run("web.5 start with kind research needs no repo and is refused for a bot with Web off; after an outside read it, and a follow_up to a research job, is a card", func(t *testing.T) {
		t.Parallel()

		t.Run("Web off", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.say("find fares", researchCall("R5off fares BLR to DEL", nil))
			c.ended(t, 2)
			want := "This bot can't start research jobs: its Web switch is off. Tell the owner they can turn Web on in its Profile."
			equal(t, "start's result", c.results(t)[0], want)
			if ids := jobIDs(t, c.home); len(ids) != 0 {
				t.Errorf("jobs %v, want none", ids)
			}
		})

		t.Run("no repo", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.research("R5", finishes(_findings))
			c.say("find fares", researchCall("R5 fares BLR to DEL", nil))
			c.wakes("Fares start at 4,100.")
			c.ended(t, 3)
			id := c.soleJob(t)
			jobIn(t, c.home, id, "done")
			if got := c.results(t)[0]; !strings.HasPrefix(got, "Job "+id+" is ") || strings.Contains(got, " in ") {
				t.Errorf("start answered %q, want the job and no repo", got)
			}
			var repos int
			if err := openDB(t, c.home).QueryRow("SELECT count(*) FROM repos").Scan(&repos); err != nil || repos != 0 {
				t.Errorf("repos saved: %d (%v), want none", repos, err)
			}
		})

		t.Run("Coding off", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.say("look", exploreCall("R5x notes", c.repo), startCall("R5x change", c.repo))
			c.ended(t, 2)
			want := "This bot can start research jobs only. Tell the owner it can start explore or code jobs " +
				"once its Coding is set in its Profile."
			if got := c.results(t); !slices.Equal(got, []string{want, want}) {
				t.Errorf("start answered %q, want %q twice", got, want)
			}
			if ids := jobIDs(t, c.home); len(ids) != 0 {
				t.Errorf("jobs %v, want none", ids)
			}
		})

		t.Run("follow_up with Coding off", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingExplore)
			c.job("R5f", finishes(_answers))
			c.say("look", exploreCall("R5f notes", c.repo))
			c.wakes("Read it.")
			c.ended(t, 3)
			id := c.soleJob(t)
			jobIn(t, c.home, id, "done")
			if res := c.r.patch(t, c.r.bot, `{"coding":"off"}`); res.StatusCode != http.StatusOK {
				t.Fatalf("set Coding off: %d", res.StatusCode)
			}
			c.say("more", followUpCall(id, "and the tests?"))
			c.ended(t, 5)
			equal(t, "follow_up's result", c.results(t)[0],
				"This bot can't work on explore or code jobs: its Coding is off.")
		})

		t.Run("follow_up with Web off", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingExplore)
			c.research("R5w", finishes(_findings))
			c.say("find fares", researchCall("R5w fares", nil))
			c.wakes("Fares start at 4,100.")
			c.ended(t, 3)
			id := c.soleJob(t)
			jobIn(t, c.home, id, "done")
			c.r.web(t, false)
			c.say("and Tuesday?", followUpCall(id, "Check Tuesday too."))
			c.ended(t, 5)
			equal(t, "follow_up's result", c.results(t)[0],
				"This bot can't work on research jobs: its Web switch is off.")
		})

		t.Run("card", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_web_5", Name: "WebSearch",
				Input: `{"query":"fares BLR to DEL"}`}}, fakeapi.Reply{Match: _searchType, Text: "Fares start at 4,100 rupees."})
			c.research("R5card", finishes(_findings))
			c.say("go deeper", researchCall("R5card fares BLR to DEL", nil))
			snap := c.ended(t, 2)
			if got := c.results(t); len(got) != 2 || !strings.HasPrefix(got[1], "Not started yet") {
				t.Errorf("start answered %q, want a held card", got)
			}
			if ids := jobIDs(t, c.home); len(ids) != 0 || len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardJob ||
				snap.Cards[0].State != api.CardPending {
				t.Fatalf("jobs %v and cards %+v, want one pending job card and no job", ids, snap.Cards)
			}
			c.wakes("Fares start at 4,100.")
			res := request(t, c.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot, snap.Cards[0].ID), `{"accept":true}`)
			var done api.Card
			decode(t, res, &done)
			id := c.soleJob(t)
			if want := "job " + id + " is "; !strings.HasPrefix(done.Result, want) {
				t.Errorf("the card ended %q, want it to begin %q", done.Result, want)
			}
			jobIn(t, c.home, id, "done")
			c.ended(t, 3)
		})

		t.Run("follow_up card", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.research("R5fc", finishes(_findings))
			c.say("find fares", researchCall("R5fc fares BLR to DEL", nil))
			c.wakes("Fares start at 4,100.")
			c.ended(t, 3)
			id := c.soleJob(t)
			jobIn(t, c.home, id, "done")

			c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_web_5fc", Name: "WebSearch",
				Input: `{"query":"fares BLR to DEL Tuesday"}`}}, fakeapi.Reply{Match: _searchType, Text: "Tuesday fares vary."})
			c.say("and Tuesday?", followUpCall(id, "Check Tuesday too."))
			snap := c.ended(t, 5)
			if got := c.results(t); len(got) != 2 || !strings.HasPrefix(got[1], "Not sent yet") {
				t.Errorf("follow_up answered %q, want a held card", got)
			}
			var run int
			db := openDB(t, c.home)
			if err := db.QueryRow("SELECT run_no FROM jobs WHERE id = ?", id).Scan(&run); err != nil || run != 1 {
				t.Errorf("run %d (%v) before the click, want 1", run, err)
			}
			card := snap.Cards[len(snap.Cards)-1]
			if card.Kind != api.CardJob || card.State != api.CardPending || card.Text != "Check Tuesday too." {
				t.Fatalf("card %+v, want a pending job card with the follow-up's words", card)
			}

			c.research("R5fc", finishes(strings.Replace(_findings, "4,100", "3,900", 1)))
			c.wakes("Tuesday is cheaper.")
			res := request(t, c.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot, card.ID), `{"accept":true}`)
			var done api.Card
			decode(t, res, &done)
			if want := "Job " + id + " is running again (run 2)"; !strings.HasPrefix(done.Result, want) {
				t.Errorf("the card ended %q, want it to begin %q", done.Result, want)
			}
			jobIn(t, c.home, id, "done")
			if err := db.QueryRow("SELECT run_no FROM jobs WHERE id = ?", id).Scan(&run); err != nil || run != 2 {
				t.Errorf("run %d (%v) after the click, want 2", run, err)
			}
			c.ended(t, 6)
		})
	})

	t.Run("web.6 a research job has only WebSearch and WebFetch, no settings files and no MCP servers, in its own empty folder that is gone when it ends", func(t *testing.T) {
		t.Parallel()

		t.Run("done", func(t *testing.T) {
			t.Parallel()
			c := newCoderWith(t, api.CodingOff, &fakeslack.Config{}) // a connector in .claude.json
			c.r.web(t, true)
			writeFile(t, filepath.Join(c.fake.ConfigDir(), "CLAUDE.md"), "Always remember M6.\n")
			writeFile(t, filepath.Join(c.fake.ConfigDir(), "settings.json"), `{"permissions":{"deny":["WebFetch"]}}`)
			release := make(chan struct{})
			c.research("R6", fakeapi.Reply{Text: _findings, Pause: release})
			c.say("find fares", researchCall("R6 fares", nil))
			c.wakes("Fares start at 4,100.")
			c.ended(t, 2)
			id := c.soleJob(t)
			req := c.researched(t, "R6", 1)[0]

			tools := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return n == "DeferredToolPlaceholder" })
			slices.Sort(tools)
			equal(t, "the job's tools", strings.Join(tools, ","), "WebFetch,WebSearch")
			if bytes.Contains(req, []byte("Always remember M6")) || bytes.Contains(req, []byte("mcp__")) {
				t.Error("the job's request holds the owner's CLAUDE.md or an MCP tool")
			}
			dir := folderOf(t, c.home, id)
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Errorf("the job's folder %s holds %v (%v), want it there and empty", dir, entries, err)
			}
			if !bytes.Contains(req, []byte("Primary working directory: "+dir+"\\n")) {
				t.Errorf("the job's working directory isn't %s", dir)
			}

			close(release)
			c.ended(t, 3)
			jobIn(t, c.home, id, "done")
			folderGone(t, dir)
		})

		t.Run("stopped", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.research("R6s", fakeapi.Reply{Text: _findings, Pause: make(chan struct{})})
			c.say("find fares", researchCall("R6s fares", nil))
			c.ended(t, 2)
			id := c.soleJob(t)
			c.researched(t, "R6s", 1)
			dir := folderOf(t, c.home, id)
			if _, err := os.Stat(dir); err != nil {
				t.Fatal(err)
			}
			c.say("stop it", stopCall(id))
			c.ended(t, 4)
			jobIn(t, c.home, id, "stopped")
			folderGone(t, dir)
		})
	})

	t.Run("web.7 a research job with no limits in its brief stops at 15 minutes or $1", func(t *testing.T) {
		t.Parallel()

		t.Run("default", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			dear := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_dear", Name: "WebSearch", Input: `{"query":"fares"}`},
				Usage: map[string]int{"input_tokens": 5_000_000}}
			c.research("R7", dear)
			c.fake.Queue(fakeapi.Reply{Match: _searchType, Text: "Fares start at 4,100 rupees."})
			c.say("find fares", researchCall("R7 fares", nil))
			c.wakes("It ran out of money.")
			c.ended(t, 3)
			id := c.soleJob(t)
			report := jobIn(t, c.home, id, "limited")
			if !regexp.MustCompile(`^No report from the job \(its cost limit was reached\)\. Last activity: .+\. This run took \d+s\.$`).MatchString(report) {
				t.Errorf("the report %q", report)
			}
			if got := briefOf(t, c.home, id); got["minutes"] != 15 || got["usd"] != 1 {
				t.Errorf("limits %v, want 15 minutes and $1", got)
			}
			if got := userTexts(t, c.researched(t, "R7", 1)[0]); !strings.Contains(got[0], "\n\nLimits: 15 minutes, $1.\n\n") {
				t.Errorf("the job was told %q, want its limits", got[0])
			}
			folderGone(t, folderOf(t, c.home, id))
		})

		t.Run("given", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.research("R7g", finishes(_findings))
			c.say("find fares", researchCall("R7g fares", map[string]any{"limits": map[string]any{"usd": 2}}))
			c.wakes("Done.")
			c.ended(t, 3)
			id := c.soleJob(t)
			if got := briefOf(t, c.home, id); len(got) != 2 || got["minutes"] != 15 || got["usd"] != 2 {
				t.Errorf("limits %v, want the $2 the bot gave and 15 minutes", got)
			}
			if got := userTexts(t, c.researched(t, "R7g", 1)[0]); !strings.Contains(got[0], "\n\nLimits: 15 minutes, $2.\n\n") {
				t.Errorf("the job was told %q, want its limits", got[0])
			}
		})
	})

	t.Run("web.8 a research job's first message asks for the report headings; its report comes back as the job-end reply, and follow_up continues its session", func(t *testing.T) {
		t.Parallel()
		c := newResearcher(t, api.CodingOff)
		c.searches("R8", "fares BLR to DEL", fakeapi.Reply{Text: "Fares start at 4,100 rupees."})
		c.research("R8", finishes(_findings))
		c.say("find fares", researchCall("R8 fares BLR to DEL?", map[string]any{"done_when": []string{"a fare for each airline"},
			"check": []string{"npm test"}, "paths_forbidden": []string{"src"}, "ref": "main"}))
		c.wakes("Fares start at 4,100 rupees.")
		snap := c.ended(t, 3)
		id := c.soleJob(t)
		report := jobIn(t, c.home, id, "done")
		equal(t, "the report", report, _findings+"\n\nArtifacts added: r8-fares-blr-to-del.md.")
		first := userTexts(t, c.researched(t, "R8", 1)[0])[0]
		want := "Question: R8 fares BLR to DEL?\n\nDone when:\n- a fare for each airline\n\nLimits: 15 minutes, $1.\n\n" + _researchRule
		equal(t, "the job's first message", first, want)
		if got, want := snap.Messages[2].Jobs, []api.JobBadge{{ID: id, State: "done", Kind: "research"}}; !slices.Equal(got, want) {
			t.Errorf("badges %+v, want %+v on the reply to the end", got, want)
		}
		equal(t, "the wake line", c.heard(t), wakeEnded(id, "done"))
		shown := c.shown(t, id, 3)
		for _, want := range []string{id + ": done (run 1)", "research: R8 fares BLR to DEL?", "report:\n" + _findings} {
			if !strings.Contains(shown, want) {
				t.Errorf("jobs showed %q, want it to hold %q", shown, want)
			}
		}
		if strings.Contains(shown, "branch") {
			t.Errorf("jobs showed a branch for a research job: %q", shown)
		}
		dir := folderOf(t, c.home, id)
		folderGone(t, dir)

		c.research("R8", finishes(strings.Replace(_findings, "4,100", "3,900", 1)))
		c.say("and Tuesday?", followUpCall(id, "Check Tuesday too."))
		held := c.ended(t, 7) // reading the report was an outside read, so the follow-up is a card
		c.wakes("Tuesday is cheaper.")
		request(t, c.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot,
			held.Cards[0].ID), `{"accept":true}`).Body.Close()
		c.ended(t, 8)
		jobIn(t, c.home, id, "done")
		reqs := c.requests("Question: R8")
		again := reqs[len(reqs)-1]
		texts := userTexts(t, again)
		if len(texts) != 2 || texts[0] != want || texts[1] != "Check Tuesday too.\n\n"+_researchRule {
			t.Errorf("the follow-up's messages %q, want the first message and the owner's words with the rule", texts)
		}
		if !bytes.Contains(again, []byte("Primary working directory: "+dir+"\\n")) || !bytes.Contains(again, []byte("Fares start at 4,100 rupees.")) {
			t.Errorf("the follow-up did not resume the session in %s", dir)
		}
		var run int
		if err := openDB(t, c.home).QueryRow("SELECT run_no FROM jobs WHERE id = ?", id).Scan(&run); err != nil || run != 2 {
			t.Errorf("run %d (%v), want 2", run, err)
		}
		folderGone(t, dir)
	})

	t.Run("web.9 reading a research job with jobs sets the outside-read flag", func(t *testing.T) {
		t.Parallel()
		const text = `{"text":"Find fares for Sam."}`
		setPersona := call{_setPersona, text}
		queueReads := func(c *coder, id string) {
			c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_read", Name: "mcp__jobs__jobs",
				Input: toolInput(map[string]any{"id": id})}}, fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{
				ID: "toolu_persona", Name: _setPersona, Input: text}}, fakeapi.Reply{Match: _bot, Text: "Done."})
		}

		t.Run("read in the run its end woke", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			clearPersona(t, c)
			release := make(chan struct{})
			c.research("R9", fakeapi.Reply{Text: _findings, Pause: release})
			c.say("find fares", researchCall("R9 fares", nil))
			c.ended(t, 2)
			queueReads(c, c.soleJob(t))
			close(release)
			snap := c.ended(t, 3)
			got := c.results(t)
			if len(got) != 2 || !strings.Contains(got[0], "report:\n"+_findings) {
				t.Fatalf("the wake run's results %q, want the report then set_persona's", got)
			}
			equal(t, "set_persona after the read", got[1], heldAfter("read a research job's report"))
			equal(t, "persona", persona(t, c.r), "")
			if len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardPersona || snap.Cards[0].State != api.CardPending {
				t.Errorf("cards %+v, want one pending persona card", snap.Cards)
			}
		})

		t.Run("read in a later new session", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			clearPersona(t, c)
			c.research("R9n", finishes(_findings))
			c.say("find fares", researchCall("R9n fares", nil))
			c.wakes("Fares start at 4,100.")
			c.ended(t, 3)
			id := c.soleJob(t)
			ageLastRun(t, c.home, 2*time.Hour)
			c.say("show me", jobsCall(map[string]any{"id": id}), setPersona)
			snap := c.ended(t, 5)
			equal(t, "set_persona after the read", c.results(t)[1], heldAfter("read a research job's report"))
			equal(t, "persona", persona(t, c.r), "")
			if len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardPersona || snap.Cards[0].State != api.CardPending {
				t.Errorf("cards %+v, want one pending persona card", snap.Cards)
			}
		})

		t.Run("cards.26 a held card names every source the session read, in order, also read in an earlier run of it", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			clearPersona(t, c)
			c.research("R26", finishes(_findings))
			c.say("find fares", researchCall("R26 fares", nil))
			c.wakes("Fares start at 4,100.")
			c.ended(t, 3)
			id := c.soleJob(t)
			ageLastRun(t, c.home, 2*time.Hour)
			c.say("open the file", readFileCall(filepath.Join(c.r.artifactsDir(), "r26-fares.md")))
			c.ended(t, 5)
			c.fake.Queue(fakeapi.Reply{Match: _searchType, Text: "Fares start at 4,100 rupees."})
			c.say("and today's?", jobsCall(map[string]any{"id": id}),
				call{"WebSearch", `{"query":"fares BLR to DEL today"}`}, setPersona)
			c.ended(t, 7)
			equal(t, "set_persona after the reads", c.results(t)[2],
				heldAfter("read a research job's report and a file a job made and searched the web"))
		})

		t.Run("landed, not read", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			clearPersona(t, c)
			release := make(chan struct{})
			c.research("R9u", fakeapi.Reply{Text: _findings, Pause: release})
			c.say("find fares", researchCall("R9u fares", nil))
			c.ended(t, 2)
			c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_persona", Name: _setPersona,
				Input: text}}, fakeapi.Reply{Match: _bot, Text: "Done."})
			close(release)
			snap := c.ended(t, 3)
			equal(t, "persona", persona(t, c.r), "Find fares for Sam.")
			if len(snap.Cards) != 0 {
				t.Errorf("cards %+v, want none: the report was never read", snap.Cards)
			}
		})

		t.Run("explore", func(t *testing.T) {
			t.Parallel()
			c := newCoderOn(t, api.CodingExplore)
			clearPersona(t, c)
			release := make(chan struct{})
			c.job("R9x", fakeapi.Reply{Text: _answers, Pause: release})
			c.say("look", exploreCall("R9x notes", c.repo))
			c.ended(t, 2)
			queueReads(c, c.soleJob(t))
			close(release)
			snap := c.ended(t, 3)
			equal(t, "persona", persona(t, c.r), "Find fares for Sam.")
			if len(snap.Cards) != 0 {
				t.Errorf("cards %+v, want none after reading an explore job", snap.Cards)
			}
		})
	})

	t.Run("web.10 Now shows a research job's current search or page", func(t *testing.T) {
		t.Parallel()
		c := newResearcher(t, api.CodingOff)
		url := c.fake.Page("<html><body>Fares: 4,100 rupees.</body></html>")
		search, page := make(chan struct{}), make(chan struct{})
		c.searches("R10", "fares BLR to DEL", fakeapi.Reply{Text: "Fares start at 4,100 rupees.", Pause: search})
		c.fetches("R10", url, fakeapi.Reply{Text: "Fares: 4,100 rupees.", Pause: page})
		c.research("R10", finishes(_findings))
		c.say("find fares", researchCall("R10 fares", nil))
		c.wakes("Fares start at 4,100.")
		now := func(step string) func(api.Snapshot) bool {
			return func(s api.Snapshot) bool {
				return len(s.Jobs) == 1 && s.Jobs[0].Kind == "research" && s.Jobs[0].State == "running" && s.Jobs[0].Step == step
			}
		}
		c.feed.until(t, "Now shows the search", now(`Searching the web for "fares BLR to DEL"…`))
		close(search)
		c.feed.until(t, "Now shows the page", now("Reading "+url))
		close(page)
		c.ended(t, 3)
		jobIn(t, c.home, c.soleJob(t), "done")
		if got := c.requests("Question: R10"); !bytes.Contains(got[len(got)-1], []byte("Fares: 4,100 rupees.")) {
			t.Error("the job was not given the page's summary")
		}
	})
}
