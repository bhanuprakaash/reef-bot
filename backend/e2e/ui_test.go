//go:build ui

package e2e

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"reefbot/claude"
	"reefbot/connections"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
	"reefbot/internal/fakegoogle"
	"reefbot/internal/fakeslack"
)

// TestUI runs each Playwright flow in e2e/ against its own reefd and fake API, scripted here, since
// only Go can script the model (make e2e-ui). Playwright gets the token URL in REEF_URL and runs
// the tests whose title starts with the flow's id. A flow lets a held reply go by fetching
// REEF_RELEASE, once it has seen what it needs, and waits for model call n to begin its reply by
// fetching REEF_ANSWERING?call=n. Every flow but bots.1 and the firstrun ones first sets the
// owner's name, so the app opens on the bots; those leave it unset, to start on the first-run
// steps. A flow in claudeFlows has a fake claude in the state it names, which REEF_HOOK?state=…
// changes: missing, signed-out, old, unchecked or working. A
// flow in withSlack has a fake Slack as Claude Code's connector and the seeded bot's Slack on; its
// check says what must have reached Slack once the flow has passed. A flow in withGitHub has a fake
// GitHub as reefd's GitHub; its check says what the sign-in must have left. A flow in withGmail has
// a fake Google as reefd's Google, with a Google client, and the same kind of check. A flow that
// starts coding jobs is in jobsFlows (ui_jobs_test.go): it gets the jobs' repos and replies, and may set a state with
// REEF_HOOK, which runs its hook.
func TestUI(t *testing.T) {
	// A card flow's model script: the bot proposes a send and says the card is up; more is what the
	// click's send run says.
	proposal := func(more ...fakeapi.Reply) func(chan struct{}) []fakeapi.Reply {
		return func(chan struct{}) []fakeapi.Reply {
			send := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__send__send_message",
				Input: `{"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}`}
			return append([]fakeapi.Reply{{Tool: &send}, {Text: "Card's up."}}, more...)
		}
	}
	// A routine flow's model script: the run tells the owner one thing through notify_owner, then
	// its final text is held until the flow lets it go on.
	brief := func(release chan struct{}) []fakeapi.Reply {
		notify := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__owner__notify_owner",
			Input: `{"text":"Sam is waiting on the on-call swap.","items":[]}`}
		return []fakeapi.Reply{{Tool: &notify}, {Text: "Done.", Pause: release}}
	}
	// A skill flow's model script: the owner's status-update skill exists (the spec makes it); after
	// an outside read the bot saves it with line 3 changed, so the change waits as a card.
	skillCard := func(chan struct{}) []fakeapi.Reply {
		read := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"eng"}`}
		set := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__skills__set_skill",
			Input: `{"name":"status-update","description":"Writes Sam's weekly status update, with PR links.",` +
				`"text":"1. Read loops.md and done.md for this week.\n2. Shipped, Blocked, Next, in that order.\n` +
				`3. One line per item, numbers first, with a link to its PR.\n4. Name who is blocked on whom."}`}
		return []fakeapi.Reply{{Tool: &read}, {Tool: &set}, {Text: "Card's up."}}
	}
	// A setup flow's model script: each question is an ask call and the short reply that ends its turn.
	asks := func(inputs ...string) func(chan struct{}) []fakeapi.Reply {
		return func(chan struct{}) []fakeapi.Reply {
			var out []fakeapi.Reply
			for i, in := range inputs {
				ask := fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i+1), Name: "mcp__setup__ask", Input: in}
				out = append(out, fakeapi.Reply{Tool: &ask}, fakeapi.Reply{Text: "Got it."})
			}
			return out
		}
	}
	const (
		write  = `{"question":"What do you write most?","options":["Emails","Slack replies","Docs"],"n":1,"of":3}`
		voice  = `{"question":"How should you sound?","options":["Short and warm","Formal"],"n":2,"of":3}`
		remind = `{"question":"How often should I remind you?","options":["Each morning","Morning and evening",` +
			`"Only when something is due"],"n":3,"of":3}`
		more = `{"question":"Anything else?","options":["No","Yes"],"n":3,"of":3}`
		done = `{"question":"Is that all?","options":["Yes","No"],"n":3,"of":3}`
	)
	// held is a chat run that reads a note ("Checking your notes…") and holds its reply.
	held := func(release chan struct{}) []fakeapi.Reply {
		look := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
		return []fakeapi.Reply{
			{Text: "Let me look in memory first.", Tool: &look},
			{Text: "Morning. Nothing urgent today.", Pause: release},
		}
	}
	// saved is a reply that saves one line to a memory file; ids must differ within a run.
	saved := func(id int, file, line string) fakeapi.Reply {
		c := remember(file, line)
		return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", id), Name: c.name, Input: c.input}}
	}
	// personaCall is a set_persona that adds a line to "You keep Sam on top of Slack.", which a
	// persona card shows with the line highlighted.
	personaCall := fakeapi.ToolUse{ID: "toolu_9", Name: "mcp__setup__set_persona",
		Input: `{"text":"You keep Sam on top of Slack. You also track #releases."}`}
	// twoCards is a card flow's model script: two messages each make a Slack send card, and the
	// first card's click sends it unedited.
	twoCards := func(chan struct{}) []fakeapi.Reply {
		send := func(id string) fakeapi.ToolUse {
			return fakeapi.ToolUse{ID: id, Name: "mcp__send__send_message",
				Input: `{"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}`}
		}
		first, second := send("toolu_1"), send("toolu_3")
		plain := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__slack__slack_send_message",
			Input: `{"channel_id":"eng","message":"Shipping 4.2 today"}`}
		return []fakeapi.Reply{{Tool: &first}, {Text: "Card's up."}, {Tool: &plain}, {Text: "Sent."},
			{Tool: &second}, {Text: "Card's up."}}
	}
	// A stacked flow's model script: three me.md changes, then the reply; me.md has the line the
	// second one replaces.
	stack := func(chan struct{}) []fakeapi.Reply {
		var out []fakeapi.Reply
		for i, c := range []call{remember("me.md", "Likes oat milk"), editMe("Reviews PRs at 9", "Reviews PRs at 10"),
			remember("me.md", "Prefers tea")} {
			out = append(out, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i+1), Name: c.name, Input: c.input}})
		}
		return append(out, fakeapi.Reply{Text: "Three changes are waiting."})
	}
	stacked := map[string]bool{"cards.21": true, "cards.22": true, "cards.23": true, "cards.24": true}
	edited := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__slack__slack_send_message",
		Input: `{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}`}
	withSlack := map[string]func(t *testing.T, slack *fakeslack.Server){
		"cards.3": func(t *testing.T, slack *fakeslack.Server) {
			var sent []string
			for _, c := range slack.Calls() {
				if c.Tool == "slack_send_message" {
					sent = append(sent, string(c.Input))
				}
			}
			if want := `{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}`; len(sent) != 1 || sent[0] != want {
				t.Errorf("Slack was sent %v, want %s once", sent, want)
			}
		},
		"cards.19": func(t *testing.T, slack *fakeslack.Server) {
			var sent []string
			for _, c := range slack.Calls() {
				if c.Tool == "slack_send_message" {
					sent = append(sent, string(c.Input))
				}
			}
			if want := `{"channel_id":"eng","message":"Shipping 4.2 today"}`; len(sent) != 1 || sent[0] != want {
				t.Errorf("Slack was sent %v, want %s once", sent, want)
			}
		},
		"chat.31":  func(*testing.T, *fakeslack.Server) {},
		"motion.6": func(*testing.T, *fakeslack.Server) {},
		"chat.34":  func(*testing.T, *fakeslack.Server) {},
		"cards.11": func(t *testing.T, slack *fakeslack.Server) {
			for _, c := range slack.Calls() {
				if c.Tool == "slack_send_message" {
					t.Errorf("a discarded card sent %s", c.Input)
				}
			}
		},
		"slack.8":     func(*testing.T, *fakeslack.Server) {},
		"skills.11":   func(*testing.T, *fakeslack.Server) {},
		"skills.12":   func(*testing.T, *fakeslack.Server) {},
		"settings.17": func(*testing.T, *fakeslack.Server) {},
		// Routines read Slack, so a flow that runs one has it connected.
		"timers.28": func(*testing.T, *fakeslack.Server) {},
		"briefs.26": func(*testing.T, *fakeslack.Server) {},
		"briefs.6":  func(*testing.T, *fakeslack.Server) {},
	}
	withGitHub := map[string]func(t *testing.T, home string, gh *fakegithub.Server){
		"github.1":  signedInToGitHub,
		"github.10": func(*testing.T, string, *fakegithub.Server) {},
	}
	withGmail := map[string]func(t *testing.T, home string, g *fakegoogle.Server){
		"gmail.1":  signedInToGmail,
		"gmail.12": func(*testing.T, string, *fakegoogle.Server) {},
	}
	// A flow in seeded finds these files in the seeded bot's memory folder when the app opens.
	seeded := map[string]map[string]string{
		"profile.7": {
			"loops.md": "# Loops: open promises and people waiting\n\n- 2026-12-01 Sam Kumar waits on the on-call swap\n",
			"done.md":  "# Done: closed loops and how they closed\n\n- 2026-12-02 Sent Priya the Q4 numbers\n",
		},
		"memory.26": {
			"loops.md": "# Loops: open promises and people waiting\n\n- 2026-12-01 Sam Kumar waits on the on-call swap\n",
			"done.md":  "# Done: closed loops and how they closed\n\n- 2026-12-02 Sent Priya the Q4 numbers\n",
		},
		"memory.25": {
			"loops.md":           "# Loops: open promises and people waiting\n\n- 2026-12-01 Sam Kumar waits on the on-call swap\n",
			"done.md":            "# Done: closed loops and how they closed\n\n- 2026-12-02 Sent Priya the Q4 numbers\n- 2026-12-03 Replied to Dana\n",
			"progress/dm-sam.md": "# Draft DM to Sam Kumar\n\nHi Sam, the on-call swap is on for Monday.\n",
			"done/2026-10.md":    "# Done in 2026-10\n\n- 2026-10-04 Booked the offsite\n",
		},
	}
	// A flow in ownerUnset starts on the first-run steps.
	ownerUnset := map[string]bool{"bots.1": true, "firstrun.1": true, "firstrun.2": true,
		"firstrun.3": true, "firstrun.4": true, "firstrun.5": true}
	claudeFlows := map[string]string{"firstrun.2": "missing", "firstrun.3": "old", "firstrun.5": "missing", "claude.1": "working",
		"claude.2": "old", "claude.3": "missing", "claude.9": "old", "claude.10": "working"}
	// A flow in costs finds the seeded bot with a run that cost this much today.
	costs := map[string]float64{"usage.1": 0.42, "usage.6": 0.42}
	// A flow in jobCosts also finds a job of the seeded bot today: its session cost 2.00, its verifier 0.50.
	jobCosts := map[string]bool{"usage.6": true}
	flows := []struct {
		id      string
		replies func(release chan struct{}) []fakeapi.Reply
	}{
		{"chat.28", func(release chan struct{}) []fakeapi.Reply {
			look := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
			return []fakeapi.Reply{
				{Text: "Let me look in memory first.", Tool: &look},
				{Text: "Morning. Nothing urgent today.", Pause: release},
			}
		}},
		{"chat.12", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Kept."}} }},
		{"chat.35", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Here is **bold**, *italic* and `inline code`.\n" +
				"See [the docs](https://example.com/docs), [this](javascript:alert(1)) or [that](example.com).\n\n" +
				"Hard  \nbreak\n\n" +
				"- first bullet\n- second bullet\n\n1. step one\n2. step two\n\n> a quoted line\n\n" +
				"```go\nfmt.Println(\"fenced\")\n```\n\n" +
				"# Not a heading\n| a | b |\n|---|---|\n<b>raw</b> <img src=x onerror=alert(1)>"}}
		}},
		{"chat.48", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Draft below\n\n---\n\nHi team\n---\nThanks\n\n***\n\nBye\n\n___\n\nEnd"}}
		}},
		{"chat.26", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Status: http.StatusInternalServerError}, {Text: "Back."}}
		}},
		{"chat.15", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "This goes on and on", Pause: make(chan struct{})}}
		}},
		{"chat.22", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got both lines.", Pause: release}}
		}},
		{"memory.9", func(release chan struct{}) []fakeapi.Reply {
			save := fakeapi.ToolUse{
				ID: "toolu_1", Name: "mcp__memory__remember",
				Input: `{"file":"people.md","line":"Tomas Ruiz leads infra"}`,
			}
			return []fakeapi.Reply{{Tool: &save}, {Text: "Noted.", Pause: release}}
		}},
		{"bots.1", nil},
		{"bots.3", nil},
		{"bots.29", nil},
		{"profile.1", nil},
		{"profile.10", nil},
		{"profile.11", nil},
		{"profile.2", nil},
		{"profile.3", nil},
		{"profile.4", nil},
		{"profile.5", nil},
		{"profile.6", nil},
		{"profile.7", nil},
		{"profile.8", nil},
		{"profile.9", nil},
		{"bots.4", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Scout here."}} }},
		{"bots.6", nil},
		{"bots.9", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Ada here."}, {Text: "Reef here."}}
		}},
		{"bots.10", nil},
		{"bots.11", nil},
		{"bots.13", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Pong from Quill.", Pause: release}}
		}},
		{"bots.19", nil},
		{"bots.23", nil},
		{"bots.24", nil},
		{"bots.25", nil},
		{"bots.26", nil},
		{"bots.27", nil},
		{"bots.28", nil},
		{"bots.30", nil},
		{"chat.31", proposal()},
		{"chat.32", held},
		{"cards.19", func(release chan struct{}) []fakeapi.Reply {
			return append(twoCards(release), fakeapi.Reply{Tool: &personaCall}, fakeapi.Reply{Text: "Card's up."},
				fakeapi.Reply{Text: "Okay, redrafting."})
		}},
		{"cards.20", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Tool: &personaCall}, {Text: "Card's up."}}
		}},
		{"chat.33", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{
				{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__remember",
					Input: `{"file":"people.md","line":"Tomas Ruiz leads infra"}`}},
				{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__progress__save_progress",
					Input: `{"about":"Draft DM to Sam: on-call swap","text":"Happy to swap Thursday."}`}},
				{Tool: &fakeapi.ToolUse{ID: "toolu_3", Name: "mcp__skills__set_skill",
					Input: `{"name":"status-update","description":"Writes Sam's weekly status update.","text":"Three bullets."}`}},
				{Tool: &fakeapi.ToolUse{ID: "toolu_4", Name: "mcp__setup__set_persona",
					Input: `{"text":"You keep Sam on top of Slack."}`}},
				{Text: "Done."},
			}
		}},
		{"chat.44", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{
				saved(1, "loops.md", "Sam waits on the on-call swap"),
				saved(2, "loops.md", "Priya waits on the Q4 numbers"),
				saved(3, "loops.md", "Dana waits on the offsite list"),
				{Text: "Three saved."},
				saved(4, "loops.md", "Ravi waits on the contract"),
				saved(5, "done.md", "Sent Priya the Q4 numbers"),
				saved(6, "loops.md", "Mei waits on the budget"),
				{Text: "Split."},
				saved(7, "loops.md", "Omar waits on the audit"),
				{Text: "One saved."},
			}
		}},
		{"chat.45", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{
				saved(1, "loops.md", "Sam waits on the on-call swap"),
				saved(2, "loops.md", "Priya waits on the Q4 numbers"),
				saved(3, "loops.md", "Dana waits on the offsite list"),
				{Text: "Three saved."},
			}
		}},
		{"chat.34", func(release chan struct{}) []fakeapi.Reply {
			notify := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__owner__notify_owner",
				Input: `{"text":"**Two PRs** wait.","items":[]}`}
			return []fakeapi.Reply{{Tool: &notify}, {Text: "Done."}}
		}},
		{"chat.36", nil},
		{"chat.37", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it.", Pause: release}}
		}},
		{"chat.38", func(release chan struct{}) []fakeapi.Reply {
			held := saved(2, "loops.md", "Priya waits on the budget")
			held.Text, held.Pause = "Checking.", release
			return []fakeapi.Reply{
				saved(1, "loops.md", "Sam waits on the on-call swap"),
				{Text: strings.TrimSpace(strings.Repeat("First reply, long enough to run past the screen. ", 40))},
				held,
				{Text: "Second reply, after the owner has scrolled up."},
			}
		}},
		{"chat.39", nil},
		{"chat.40", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it.", Pause: release}}
		}},
		{"chat.41", nil},
		{"chat.46", nil},
		{"chat.47", nil},
		{"chat.42", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it."}}
		}},
		{"panel.1", held},
		{"panel.2", nil},
		{"panel.3", nil},
		{"panel.4", nil},
		{"panel.5", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__timers__schedule_followup",
				Input: `{"name":"check-ravi","at":"` + time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339) +
					`","prompt":"Did Ravi reply?"}`}
			return []fakeapi.Reply{{Tool: &set}, {Text: "Follow-up's set."}}
		}},
		{"claude.9", nil},
		{"bots.20", nil},
		{"cards.3", proposal(fakeapi.Reply{Tool: &edited}, fakeapi.Reply{Text: "Sent."})},
		{"cards.11", proposal()},
		{"cards.21", stack},
		{"cards.22", stack},
		{"cards.23", stack},
		{"cards.24", stack},
		{"cards.25", nil},
		{"slack.8", nil},
		{"github.1", nil},
		{"github.10", nil},
		{"gmail.1", nil},
		{"gmail.3", nil},
		{"gmail.12", nil},
		{"firstrun.1", nil},
		{"firstrun.2", nil},
		{"firstrun.3", nil},
		{"firstrun.4", nil},
		{"firstrun.5", nil},
		{"settings.14", nil},
		{"settings.15", nil},
		{"settings.16", nil},
		{"settings.19", nil},
		{"settings.20", nil},
		{"settings.21", nil},
		{"settings.22", nil},
		{"settings.23", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Nothing new.", Pause: release}}
		}},
		{"settings.3", nil},
		{"settings.17", nil},
		{"settings.9", nil},
		{"settings.10", nil},
		{"settings.12", nil},
		{"settings.13", nil},
		{"claude.1", nil},
		{"claude.2", nil},
		{"claude.3", nil},
		{"claude.10", nil},
		{"usage.1", nil},
		{"avatar.2", nil},
		{"avatar.3", nil},
		{"usage.6", nil},
		{"motion.1", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "First reply."}, {Text: "Second reply."}}
		}},
		{"motion.2", nil},
		{"look.1", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Hi."}} }},
		{"look.2", nil},
		{"look.3", nil},
		{"dialog.1", nil},
		{"motion.3", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Nothing new.", Pause: release}}
		}},
		{"motion.4", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Still here.", Pause: release}}
		}},
		{"motion.6", func(release chan struct{}) []fakeapi.Reply {
			c := remember("me.md", "Likes oat milk")
			save := fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: c.name, Input: c.input}}
			return proposal(save, fakeapi.Reply{Text: "Noted."})(release)
		}},
		{"timers.19", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__routines__set_routine",
				Input: `{"name":"Morning brief","schedule":"weekdays 08:30","prompt":"Read #eng since the last brief."}`}
			return []fakeapi.Reply{{Tool: &set}, {Text: "Card's up."}}
		}},
		{"timers.26", nil},
		{"timers.27", nil},
		{"timers.28", brief},
		{"timers.29", nil},
		{"timers.38", nil},
		{"timers.39", nil},
		{"timers.40", nil},
		{"briefs.26", brief},
		{"briefs.6", brief},
		{"skills.11", skillCard},
		{"skills.12", skillCard},
		{"skills.18", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__routines__set_routine",
				Input: `{"name":"Weekly status","schedule":"weekdays 16:00","prompt":"Write my weekly status update.","skills":["status-update"]}`}
			drop := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__routines__set_routine",
				Input: `{"name":"Weekly status","schedule":"weekdays 16:00","prompt":"Write my weekly status update.","skills":[]}`}
			swap := fakeapi.ToolUse{ID: "toolu_3", Name: "mcp__routines__set_routine",
				Input: `{"name":"Weekly status","schedule":"weekdays 16:00","prompt":"Write my weekly status update.","skills":["weekly-notes"]}`}
			return []fakeapi.Reply{{Tool: &set}, {Text: "Card's up."}, {Tool: &drop}, {Text: "Card's up."}, {Tool: &swap}, {Text: "Card's up."}}
		}},
		{"skills.21", nil},
		{"skills.22", nil},
		{"skills.24", nil},
		{"skills.26", nil},
		{"skills.27", nil},
		{"memory.25", nil},
		{"memory.26", nil},
		{"setup.1", nil},
		{"setup.2", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "What do you write most?"}}
		}},
		{"setup.17", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it."}, {Text: "Got it."}}
		}},
		{"setup.11", asks(write)},
		{"setup.12", asks(write, voice, remind)},
		{"setup.13", asks(write, voice, remind, more)},
		{"setup.14", asks(write, voice, remind, more, done)},
		{"jobs.57", nil},
		{"jobs.58", nil},
		{"settings.18", nil},
		{"jobs.45", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Hi."}, {Text: "Hi again."}}
		}},
	}
	// chatPairs is how many owner messages, each with a bot reply, a flow's bot has when it starts:
	// a chat taller than the screen; chat.39 to chat.42 need more than the 40 messages a snapshot holds.
	chatPairs := map[string]int{"chat.36": 30, "chat.37": 30, "chat.38": 30, "chat.39": 50, "chat.40": 50,
		"chat.41": 50, "chat.42": 50, "chat.46": 50, "chat.47": 50, "cards.25": 50}
	for _, f := range flows {
		t.Run(f.id, func(t *testing.T) {
			release := make(chan struct{})
			var once sync.Once
			rel := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				once.Do(func() { close(release) })
			}))
			t.Cleanup(rel.Close)
			fake := fakeapi.New(t)
			check, slackOn := withSlack[f.id]
			var slack *fakeslack.Server
			if slackOn {
				slack = fakeslack.New(t, fake, fakeslack.Config{NeedsAuth: f.id == "settings.17" || f.id == "chat.34"})
			}
			ans := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				n, err := strconv.Atoi(req.URL.Query().Get("call"))
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				select {
				case <-fake.Answering(n):
				case <-req.Context().Done():
				}
			}))
			t.Cleanup(ans.Close)
			// chat.26 needs a wait long enough to see.
			env := map[string][]string{"chat.26": {"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=5s"}}
			var fc *fakeClaude
			if state, ok := claudeFlows[f.id]; ok {
				fc = newFakeClaude(t, "2.1.340", _signedIn)
				fc.to(t, state)
				env[f.id] = append(env[f.id], fc.path, "HOME="+t.TempDir())
			}
			home := t.TempDir()
			checkGitHub, githubOn := withGitHub[f.id]
			var gh *fakegithub.Server
			if githubOn {
				var ghEnv []string
				gh, ghEnv = startGitHub(t, home, fakegithub.Config{})
				env[f.id] = append(env[f.id], ghEnv...)
			}
			checkGmail, gmailOn := withGmail[f.id]
			var google *fakegoogle.Server
			if gmailOn {
				var googleEnv []string
				google, googleEnv = startGoogle(t, fakegoogle.Config{})
				env[f.id] = append(env[f.id], googleEnv...)
				t.Cleanup(func() { _ = connections.DeleteGoogle(home) })
			}
			r := start(t, home, fake, env[f.id]...)
			if usd, ok := costs[f.id]; ok {
				now := time.Now().UnixMilli()
				_, err := openDB(t, home).Exec(`INSERT INTO runs (bot_id, started_at, ended_at, kind, usd)
					VALUES (?, ?, ?, 'chat', ?)`, r.bot, now, now, usd)
				if err != nil {
					t.Fatal(err)
				}
			}
			if pairs, ok := chatPairs[f.id]; ok {
				seedChat(t, home, r.bot, pairs)
			}
			if f.id == "chat.41" {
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
					if _, err := openDB(t, home).Exec(q); err != nil {
						t.Fatal(err)
					}
				}
			}
			if f.id == "cards.25" {
				// Two me.md changes waiting after m15 and two after m16, past the snapshot's window.
				for _, after := range []string{"m15", "m16"} {
					for _, line := range []string{"Likes oat milk", "Prefers tea"} {
						_, err := openDB(t, home).Exec(`INSERT INTO cards (bot_id, run_id, after_event, kind, key, text,
							state, created_at, updated_at) SELECT bot_id, run_id, id, 'memory', ?, ?, 'pending',
							created_at + 500, created_at + 500 FROM events WHERE source_id = ?`, after+line, line, after)
						if err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if f.id == "avatar.3" {
				_, err := openDB(t, home).Exec(`UPDATE settings SET value = 'kraken' WHERE key = 'owner_avatar'`)
				if err != nil {
					t.Fatal(err)
				}
			}
			if f.id == "chat.34" {
				// A routine 10 minutes past its slot, a third of its interval: it fires at once, late.
				now := time.Now().UnixMilli()
				_, err := openDB(t, home).Exec(`INSERT INTO timers (bot_id, kind, name, prompt, schedule, next_run_at,
					created_at, updated_at) VALUES (?, 'routine', 'Every thirty', 'Poll Slack.', 'every 30m', ?, ?, ?)`,
					r.bot, now-10*60*1000, now, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			if f.id == "motion.3" || f.id == "settings.23" {
				now := time.Now().UnixMilli()
				_, err := openDB(t, home).Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch,
					base, created_at, updated_at, last_event_at) VALUES ('jabc124', ?, 'k1', 'explore',
					'{"goal":"How late runs are skipped"}', '/tmp/x', 'running', '', '', ?, ?, ?)`, r.bot, now, now, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			if jobCosts[f.id] {
				now := time.Now().UnixMilli()
				_, err := openDB(t, home).Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch,
					base, usd, verifier_usd, created_at, updated_at, last_event_at, ended_at)
					VALUES ('jabc123', ?, 'k1', 'code', '{}', '/tmp/x', 'done', 'reef/jabc123', 'main', 2.00, 0.50, ?, ?, ?, ?)`,
					r.bot, now, now, now, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			for name, body := range seeded[f.id] {
				writeFile(t, filepath.Join(home, "bots", strconv.FormatInt(r.bot, 10), "memory", filepath.FromSlash(name)), body)
			}
			if stacked[f.id] {
				writeFile(t, filepath.Join(home, "memory", "me.md"), _meHead+"- Reviews PRs at 9\n")
			}
			if slackOn {
				r.connect(t, `["slack"]`)
			}
			if f.replies != nil {
				fake.Queue(f.replies(release)...)
			}
			jf := jobsFlows()[f.id]
			if jf.jobs != nil {
				queueJobs(t, fake, jf.jobs(release))
			}
			hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
				if jf.hook != nil {
					jf.hook(t, r, req.URL.Query().Get("state"))
				}
				if fc != nil {
					fc.to(t, req.URL.Query().Get("state"))
				}
				if f.id == "settings.17" {
					// The connector starts signed out; state=signed-in signs it in again, and any other
					// fetch takes it down, so Check again finds it gone.
					if req.URL.Query().Get("state") == "signed-in" {
						slack.SignIn(t)
					} else {
						slack.Stop()
					}
				}
				if f.id == "setup.17" {
					// Scout asks its first question with no owner message before it: a reply that
					// asked, stored like any other.
					db := openDB(t, home)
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
				}
				if f.id == "settings.13" {
					writeFile(t, filepath.Join(home, "memory", "me.md"), _meHead+"- A bot wrote this\n")
				}
				if f.id == "cards.23" {
					writeFile(t, filepath.Join(home, "memory", "me.md"), _meHead+"- Reviews PRs at noon\n")
				}
			}))
			t.Cleanup(hook.Close)
			if !ownerUnset[f.id] {
				if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
					t.Fatalf("PUT /api/owner: %d", res.StatusCode)
				}
			}

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bun", "x", "playwright", "test", "--grep", " "+regexp.QuoteMeta(f.id)+" ")
			// A hung run is killed; its browsers exit when it does.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			cmd.Dir = "../../e2e"
			cmd.Env = append(os.Environ(), "REEF_URL="+r.url+"/?token="+r.token, "REEF_RELEASE="+rel.URL, "REEF_ANSWERING="+ans.URL,
				"REEF_HOOK="+hook.URL)
			cmd.Stdout, cmd.Stderr = testWriter{t}, testWriter{t}
			if err := cmd.Run(); err != nil {
				t.Fatalf("playwright: %v", err)
			}
			if slackOn {
				check(t, slack)
			}
			if githubOn {
				checkGitHub(t, home, gh)
			}
			if gmailOn {
				checkGmail(t, home, google)
			}
			if jf.after != nil {
				jf.after(t, r, fake)
			}
		})
	}
}

// to puts claude in a state: missing, signed-out, old, unchecked or working.
func (f *fakeClaude) to(t *testing.T, state string) {
	t.Helper()
	script := filepath.Join(f.dir, "claude")
	switch state {
	case "missing":
		if err := os.Rename(script, script+".gone"); err != nil {
			t.Fatal(err)
		}
		return
	case "unchecked":
		f.broke(t)
	case "signed-out":
		f.set(t, claude.Minimum, _signedOut)
	case "old":
		f.set(t, _tooOld, _signedIn)
	case "working":
		f.set(t, "2.1.340", _signedIn)
	default:
		t.Fatalf("no claude state %q", state)
	}
	if _, err := os.Stat(script + ".gone"); err == nil {
		if err := os.Rename(script+".gone", script); err != nil {
			t.Fatal(err)
		}
	}
}

// signedInToGitHub checks what a finished sign-in left for home: the first token the fake issued,
// for its owner, asked for with Reef's scope.
func signedInToGitHub(t *testing.T, home string, gh *fakegithub.Server) {
	t.Helper()
	rec, err := connections.ReadGitHub(home)
	if err != nil {
		t.Fatal(err)
	}
	if rec.AccessToken != "gho_1" || rec.RefreshToken != "ghr_1" || rec.Login != fakegithub.Login {
		t.Errorf("the record for %s is %+v, want gho_1, ghr_1 and %s", home, rec, fakegithub.Login)
	}
	if rec.ExpiresAt.IsZero() {
		t.Errorf("the record %+v has no expiry", rec)
	}
	if runtime.GOOS == "darwin" { // ReadGitHub read the keychain; this asks it as the owner's shell would
		out, err := exec.Command("security", "find-generic-password", "-s", "Reef", "-a", "github:"+home, "-w").Output()
		if err != nil {
			t.Fatalf("no keychain entry Reef, github:%s: %v", home, err)
		}
		held, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(strings.TrimSpace(string(out)), "go-keyring-base64:"))
		if err != nil || !strings.Contains(string(held), `"access_token":"gho_1"`) {
			t.Errorf("the keychain entry does not hold the token gho_1 (%v)", err)
		}
	}
	i := slices.IndexFunc(gh.Requests(), func(r fakegithub.Request) bool { return r.Path == "/login/device/code" })
	if i < 0 {
		t.Fatal("GitHub was never asked for a device code")
	}
	if got := gh.Requests()[i].Form; got.Get("scope") != "repo read:org" || got.Get("client_id") != "Ov23li5N8B8tlXHi1Rza" {
		t.Errorf("the device code was asked for with %v", got)
	}
}

// signedInToGmail checks what a finished sign-in left for home: the first token the fake issued,
// for its owner, good for about an hour and refreshable for 7 days, asked for with Reef's scope and
// PKCE, and exchanged with the client's secret.
func signedInToGmail(t *testing.T, home string, g *fakegoogle.Server) {
	t.Helper()
	rec, err := connections.ReadGoogle(home)
	if err != nil {
		t.Fatal(err)
	}
	if rec.AccessToken != "ya29.1" || rec.RefreshToken != "1//refresh" || rec.Email != fakegoogle.Email {
		t.Errorf("the record for %s is %+v, want ya29.1, 1//refresh and %s", home, rec, fakegoogle.Email)
	}
	if d := time.Until(rec.ExpiresAt); d < 50*time.Minute || d > time.Hour {
		t.Errorf("the token expires in %v, want about an hour", d)
	}
	if d := time.Until(rec.RefreshExpiresAt); d < 6*24*time.Hour || d > 7*24*time.Hour {
		t.Errorf("the sign-in expires in %v, want about 7 days", d)
	}
	var asked, exchanged *fakegoogle.Request
	for _, r := range g.Requests() {
		switch r.Path {
		case "/o/oauth2/v2/auth":
			asked = &r
		case "/token":
			exchanged = &r
		}
	}
	if asked == nil || exchanged == nil {
		t.Fatalf("Google was asked for %+v and %+v", asked, exchanged)
	}
	q := asked.Query
	for k, want := range map[string]string{"client_id": "reef-test-client", "response_type": "code",
		"scope": "https://www.googleapis.com/auth/gmail.readonly openid email", "access_type": "offline",
		"prompt": "consent", "code_challenge_method": "S256"} {
		if q.Get(k) != want {
			t.Errorf("the sign-in page was asked with %s=%q, want %q", k, q.Get(k), want)
		}
	}
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") || !strings.HasSuffix(q.Get("redirect_uri"), "/oauth/google") ||
		q.Get("state") == "" || q.Get("code_challenge") == "" {
		t.Errorf("the sign-in page was asked with %v", q)
	}
	f := exchanged.Form
	if f.Get("grant_type") != "authorization_code" || f.Get("client_id") != "reef-test-client" ||
		f.Get("client_secret") != "reef-test-secret" || f.Get("code_verifier") == "" ||
		f.Get("redirect_uri") != q.Get("redirect_uri") {
		t.Errorf("the code was exchanged with %v", f)
	}
}
