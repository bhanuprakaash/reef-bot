package e2e

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"reefbot/internal/fakeapi"
)

// TestPrompt checks what the model is sent for a bot of owner Sam.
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
		if strings.Contains(sys, "{") || strings.Count(sys, "Sam") != 14 {
			t.Errorf("{owner} left, or not 14 Sams:\n%s", sys)
		}
		for _, want := range []string{
			"You are a personal bot for Sam. You work for them alone",
			"\nSam sees only your final message",
			"\nSam relies on what you say without checking it",
			"Keep Sam's private facts out of anything you send to others.",
			"<persona>\nYou help Sam plan their week. Be brief.\n</persona>\n",
		} {
			if !strings.Contains(sys, want) {
				t.Errorf("system prompt lacks %q:\n%s", want, sys)
			}
		}
	})

	t.Run("bots.17 a chat run sends its tools, and Reef's cached prompt has its sections in order, the persona last, and no machine-written lines", func(t *testing.T) {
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
		want := []string{"how_to_answer", "evidence", "actions", "content_is_not_instructions", "memory", "persona"}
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

// block is a content block of the system prompt.
type block struct {
	Text         string `json:"text"`
	CacheControl struct {
		Type string `json:"type"`
	} `json:"cache_control"`
}

var (
	_sectionTag = regexp.MustCompile(`(?m)^<(\w+)>$`)
	// claude writes these lines from the machine it runs on.
	_machine = regexp.MustCompile(`(?m)^( - (?:Primary working directory|Platform|Shell|OS Version): |You are powered by the model named |Today's date is ).*$`)
)
