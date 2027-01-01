//go:build ui

package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/claude"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
)

// TestUI runs each Playwright flow in e2e/ against its own reefd and fake API, scripted here, since
// only Go can script the model (make e2e-ui). One Playwright run covers every flow -run picks;
// each test's reef fixture asks the control server (ui_control_test.go) for its flow's instance, so
// the flow's subtest sets one up, answers with the token URL, and fails with Playwright's error
// unless the test passed, before its checks. A flow lets a held reply go by calling reef.release(),
// once it has seen what it needs, and waits for model call n to begin its reply with
// reef.answering(n). Every flow but bots.1 and the firstrun ones first sets the owner's name, so
// the app opens on the bots; those leave it unset, to start on the first-run steps. A flow in
// claudeFlows has a fake claude in the state it names, which reef.hook(state) changes: missing,
// signed-out, old, unchecked or working. A
// flow in withSlack has a fake Slack, signed in but for settings.37, settings.38, chat.34 and
// setup.40, and the seeded bot's Slack on; its
// check says what must have reached Slack once the flow has passed. A flow in withGitHub has a fake
// GitHub as reefd's GitHub; its check says what the sign-in must have left. github.1's sign-in is
// approved only once the flow calls reef.release(), so it sees the code first. A flow that starts jobs
// is in jobsFlows (ui_jobs_test.go): it gets the jobs' repos and replies, and may set a state with
// reef.hook, which runs its hook. A flow in seededArtifacts (ui_artifacts_test.go) finds those artifacts
// in the seeded bot's folder. A flow in uiFixtures (ui_fixtures_test.go) has
// the data and hook its fixture names. reef.restarted() starts a reefd that has exited again, as the
// app does. Flows run in parallel.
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
		sound  = `{"question":"How should you sound, then?","options":["Short and warm","Formal"],"n":2,"of":3}`
		remind = `{"question":"How often should I remind you?","options":["Each morning","Morning and evening",` +
			`"Only when something is due"],"n":3,"of":3}`
		more = `{"question":"Anything else?","options":["No","Yes"],"n":3,"of":3}`
		done = `{"question":"Is that all?","options":["Yes","No"],"n":3,"of":3}`
	)
	// outside has the bot read #eng before a change that has to wait on a card: after an outside read
	// what would apply at once with an Undo waits, for the rest of the session.
	outside := fakeapi.ToolUse{ID: "toolu_read", Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"eng"}`}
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
		return append(append([]fakeapi.Reply{{Tool: &outside}}, out...), fakeapi.Reply{Text: "Three changes are waiting."})
	}
	edited := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__slack__slack_send_message",
		Input: `{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}`}
	// needing is a setup flow's model script: a first job that uses needs; more is what follows its Set.
	needing := func(needs string, more ...fakeapi.Reply) func(chan struct{}) []fakeapi.Reply {
		return func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__setup__set_persona",
				Input: `{"text":"You write Sam's weekly update.","needs":` + needs + `}`}
			return append([]fakeapi.Reply{{Tool: &set}, {Text: "Press Set and I start."}}, more...)
		}
	}
	withSlack := map[string]func(t *testing.T, slack *fakeslack.Server){
		"cards.3":  func(*testing.T, *fakeslack.Server) {},
		"cards.45": func(*testing.T, *fakeslack.Server) {},
		"cards.46": func(*testing.T, *fakeslack.Server) {},
		"cards.50": func(*testing.T, *fakeslack.Server) {},
		"cards.60": func(*testing.T, *fakeslack.Server) {},
		"cards.61": func(*testing.T, *fakeslack.Server) {},
		"cards.79": func(*testing.T, *fakeslack.Server) {},
		"cards.76": func(*testing.T, *fakeslack.Server) {},
		"cards.78": func(*testing.T, *fakeslack.Server) {},
		"cards.77": func(*testing.T, *fakeslack.Server) {},
		// The flows whose change has to wait read #eng first.
		"bots.36":   func(*testing.T, *fakeslack.Server) {},
		"cards.20":  func(*testing.T, *fakeslack.Server) {},
		"cards.21":  func(*testing.T, *fakeslack.Server) {},
		"cards.22":  func(*testing.T, *fakeslack.Server) {},
		"cards.23":  func(*testing.T, *fakeslack.Server) {},
		"cards.24":  func(*testing.T, *fakeslack.Server) {},
		"cards.34":  func(*testing.T, *fakeslack.Server) {},
		"skills.18": func(*testing.T, *fakeslack.Server) {},
		"timers.67": func(*testing.T, *fakeslack.Server) {},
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
		"chat.31":     func(*testing.T, *fakeslack.Server) {},
		"jobs.61":     func(*testing.T, *fakeslack.Server) {},
		"cards.27":    func(*testing.T, *fakeslack.Server) {},
		"motion.1":    func(*testing.T, *fakeslack.Server) {},
		"motion.6":    func(*testing.T, *fakeslack.Server) {},
		"chat.34":     func(*testing.T, *fakeslack.Server) {},
		"cards.11":    func(*testing.T, *fakeslack.Server) {},
		"slack.8":     func(*testing.T, *fakeslack.Server) {},
		"skills.11":   func(*testing.T, *fakeslack.Server) {},
		"skills.12":   func(*testing.T, *fakeslack.Server) {},
		"skills.24":   func(*testing.T, *fakeslack.Server) {},
		"settings.37": func(*testing.T, *fakeslack.Server) {},
		"settings.38": func(*testing.T, *fakeslack.Server) {},
		"setup.38":    func(*testing.T, *fakeslack.Server) {},
		"setup.40":    func(*testing.T, *fakeslack.Server) {},
		"setup.45":    func(*testing.T, *fakeslack.Server) {},
		// Routines read Slack, so a flow that runs one has it connected.
		"timers.28": func(*testing.T, *fakeslack.Server) {},
		"timers.58": func(*testing.T, *fakeslack.Server) {},
		"timers.62": func(*testing.T, *fakeslack.Server) {},
		"timers.64": func(*testing.T, *fakeslack.Server) {},
		"briefs.26": func(*testing.T, *fakeslack.Server) {},
		"briefs.40": func(*testing.T, *fakeslack.Server) {},
		"briefs.6":  func(*testing.T, *fakeslack.Server) {},
	}
	withGitHub := map[string]func(t *testing.T, home string, gh *fakegithub.Server){
		"github.1":  signedInToGitHub,
		"github.10": func(*testing.T, string, *fakegithub.Server) {},
		"setup.39":  func(*testing.T, string, *fakegithub.Server) {},
	}
	// A flow in ownerUnset starts on the first-run steps.
	ownerUnset := map[string]bool{"bots.1": true, "firstrun.1": true, "firstrun.2": true,
		"firstrun.3": true, "firstrun.4": true}
	claudeFlows := map[string]string{"firstrun.2": "missing", "firstrun.3": "old", "claude.1": "working",
		"claude.2": "old", "claude.3": "missing", "claude.9": "old", "claude.10": "working"}
	fixtures := uiFixtures()
	type flow struct {
		id      string
		replies func(release chan struct{}) []fakeapi.Reply
	}
	// An id whose tests don't all use its replies: only the test whose title starts with this gets them.
	repliesFor := map[string]string{"chat.40": "chat.40 a reply that lands", "chat.78": "chat.78 with the live"}
	flows := []flow{
		{"chat.28", func(release chan struct{}) []fakeapi.Reply {
			look := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
			return []fakeapi.Reply{
				{Text: "Let me look in memory first.", Tool: &look},
				{Text: "Morning. Nothing urgent today.", Pause: release},
			}
		}},
		{"chat.72", held},
		{"chat.12", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Kept."}} }},
		{"chat.35", nil},
		{"chat.79", nil},
		{"chat.48", nil},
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
		{"profile.3", nil},
		{"profile.12", nil},
		{"profile.13", nil},
		{"profile.14", nil},
		{"profile.15", nil},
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
		{"bots.37", nil},
		{"bots.39", nil},
		{"bots.40", nil},
		{"bots.41", nil},
		{"bots.42", nil},
		{"bots.30", nil},
		{"bots.31", nil},
		{"chat.31", proposal()},
		{"cards.27", proposal()},
		{"chat.32", held},
		{"chat.82", func(release chan struct{}) []fakeapi.Reply {
			var out []fakeapi.Reply
			for i := range 4 {
				out = append(out, fakeapi.Reply{Match: fmt.Sprintf("zz-hold-%d", i), Text: "Done.", Pause: release})
			}
			return append(out, fakeapi.Reply{Match: "anything urgent?", Text: "Nothing urgent."})
		}},
		{"cards.19", func(release chan struct{}) []fakeapi.Reply {
			// A third card whose click's run sends other words than the card's: Slack is not called.
			third := fakeapi.ToolUse{ID: "toolu_7", Name: "mcp__send__send_message",
				Input: `{"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}`}
			other := fakeapi.ToolUse{ID: "toolu_8", Name: "mcp__slack__slack_send_message",
				Input: `{"channel_id":"eng","message":"Shipping 4.3 today"}`}
			return append(twoCards(release), fakeapi.Reply{Tool: &third}, fakeapi.Reply{Text: "Card's up."},
				fakeapi.Reply{Tool: &other}, fakeapi.Reply{Text: "Done."},
				fakeapi.Reply{Tool: &outside}, fakeapi.Reply{Tool: &personaCall}, fakeapi.Reply{Text: "Card's up."},
				fakeapi.Reply{Text: "Okay, redrafting."})
		}},
		{"cards.5", nil},
		{"cards.20", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Tool: &outside}, {Tool: &personaCall}, {Text: "Card's up."}}
		}},
		{"chat.85", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{
				{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__remember",
					Input: `{"file":"people.md","line":"Tomas Ruiz leads infra"}`}},
				{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__progress__save_progress",
					Input: `{"about":"Draft DM to Sam: on-call swap","text":"Happy to swap Thursday."}`}},
				{Tool: &fakeapi.ToolUse{ID: "toolu_5", Name: "mcp__progress__save_progress",
					Input: `{"about":"Finish the report","text":"Half done"}`}},
				{Tool: &fakeapi.ToolUse{ID: "toolu_6", Name: "mcp__progress__drop_progress",
					Input: `{"id":"p2"}`}},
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
		{"chat.34", func(_ chan struct{}) []fakeapi.Reply {
			notify := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__owner__notify_owner",
				Input: `{"text":"**Two PRs** wait.","items":[]}`}
			return []fakeapi.Reply{{Tool: &notify}, {Text: "Done."}}
		}},
		{"chat.36", nil},
		{"chat.49", nil},
		{"chat.80", nil},
		{"chat.81", nil},
		{"chat.50", nil},
		{"chat.51", nil},
		{"chat.78", func(chan struct{}) []fakeapi.Reply { return []fakeapi.Reply{{Text: "Hi."}} }},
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
		{"chat.61", nil},
		{"chat.62", nil},
		{"chat.63", nil},
		{"chat.64", nil},
		{"chat.67", nil},
		{"chat.70", nil},
		{"chat.71", nil},
		{"chat.46", nil},
		{"chat.47", nil},
		{"chat.68", nil},
		{"chat.69", nil},
		{"chat.42", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it."}}
		}},
		{"panel.1", held},
		{"panel.2", nil},
		{"panel.3", nil},
		{"panel.4", nil},
		{"panel.6", nil},
		{"panel.7", nil},
		{"jobs.82", nil},
		{"panel.5", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__timers__schedule_followup",
				Input: `{"name":"check-ravi","at":"` + time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339) +
					`","prompt":"Did Ravi reply?"}`}
			return []fakeapi.Reply{{Tool: &set}, {Text: "Follow-up's set."}}
		}},
		{"timers.76", func(chan struct{}) []fakeapi.Reply {
			set := func(id, name string, days int) fakeapi.Reply {
				return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "mcp__timers__schedule_followup",
					Input: fmt.Sprintf(`{"name":%q,"at":%q,"prompt":"Any news?"}`, name,
						time.Now().Add(time.Duration(days)*24*time.Hour).UTC().Format(time.RFC3339))}}
			}
			return []fakeapi.Reply{set("toolu_1", "near", 2), set("toolu_2", "far", 21), {Text: "Both are set."}}
		}},
		{"claude.9", nil},
		{"bots.20", nil},
		{"bots.38", nil},
		{"cards.3", proposal(fakeapi.Reply{Tool: &edited}, fakeapi.Reply{Text: "Sent."})},
		{"cards.11", proposal()},
		{"cards.45", func(release chan struct{}) []fakeapi.Reply {
			out := proposal()(release)
			out[1].Pause = release
			return out
		}},
		{"cards.46", func(release chan struct{}) []fakeapi.Reply {
			sent := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__slack__slack_send_message",
				Input: `{"channel_id":"eng","message":"Shipping 4.2 today"}`}
			return proposal(fakeapi.Reply{Tool: &sent, Pause: release}, fakeapi.Reply{Text: "Sent."})(release)
		}},
		{"cards.56", nil},
		{"cards.79", func(release chan struct{}) []fakeapi.Reply {
			noon := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__send__send_message",
				Input: `{"channel":"eng","to":"Eng team","text":"Shipping 4.2 at noon"}`}
			return append(proposal()(release), fakeapi.Reply{Tool: &noon}, fakeapi.Reply{Text: "It says noon now."})
		}},
		{"cards.61", func(release chan struct{}) []fakeapi.Reply {
			out := proposal()(release)
			out[1].Text = "Sent it to the eng team."
			return out
		}},
		{"cards.60", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__routines__set_routine",
				Input: `{"name":"Eng brief","schedule":"daily 09:00","prompt":"Read #eng and tell Sam what is new."}`}
			search := fakeapi.ToolUse{ID: "toolu_web", Name: "WebSearch", Input: `{"query":"eng news"}`}
			return []fakeapi.Reply{{Tool: &search}, {Match: _searchType, Text: "Nothing new."}, {Tool: &set}, {Text: "Card's up."}}
		}},
		{"cards.50", func(chan struct{}) []fakeapi.Reply {
			var out []fakeapi.Reply
			for i, c := range []call{
				slackCall("read_channel", `{"channel_id":"C_ENG"}`),
				slackCall("read_channel", `{"channel_id":"D_PRIYA"}`),
				sendCall(`{"channel":"U_LENA","to":"Priya Shah","text":"Offer letter"}`),
				sendCall(`{"channel":"C_ENG","to":"#eng, in reply to Sam","text":"Shipping 4.2"}`),
				sendCall(`{"channel":"U_NEW","to":"Sam","text":"Hi"}`),
				sendCall(`{"channel":"D_PRIYA","to":"Priya Shah","text":"Thursday at 11?"}`),
				sendCall(`{"channel":"U_SHAH","to":"Shah, Rahul","text":"Your raise"}`),
				sendCall(`{"channel":"D_SHAH","to":"Shah, Rahul","text":"Your new title"}`),
				sendCall(`{"channel":"U_PSHAH","to":"Shah, Priya","text":"Lunch?"}`),
				sendCall(`{"channel":"D_PSHAH","to":"Shah, Priya","text":"Coffee?"}`),
			} {
				out = append(out, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i+1), Name: c.name, Input: c.input}})
			}
			return append(out, fakeapi.Reply{Text: "Cards are up."}, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_sent",
				Name: "mcp__slack__slack_send_message", Input: `{"channel_id":"U_LENA","message":"Offer letter"}`}},
				fakeapi.Reply{Text: "Sent."})
		}},
		{"cards.78", func(chan struct{}) []fakeapi.Reply {
			var out []fakeapi.Reply
			for i, c := range []call{
				sendCall(`{"channel":"U_BHANU","to":"me","text":"Buy milk"}`),
				sendCall(`{"channel":"U_BHANU","to":"Priya Shah","text":"Offer letter","reply_to":"1.2"}`),
				sendCall(`{"channel":"U_NEW","to":"Sam","text":"Hi"}`),
			} {
				out = append(out, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i+1), Name: c.name, Input: c.input}})
			}
			return append(out, fakeapi.Reply{Text: "Cards are up."})
		}},
		{"cards.74", func(chan struct{}) []fakeapi.Reply {
			_, at, _ := inDays(2)
			var out []fakeapi.Reply
			for i, c := range []call{
				remember("me.md", "Likes oat milk"),
				editMe("- Reviews PRs at 9\n", ""),
				setPersona("You keep Sam on top of Slack. You also track #releases."),
				setRoutine("Morning brief", "weekdays 08:30", "Say good morning.", ""),
				scheduleCall("check-ravi", at, "Did Ravi reply?"),
				setSkillCall("status-update", "Writes the status update.",
					"1. Read loops.md.\n2. Blocked first, then Shipped."),
			} {
				out = append(out, fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i+1), Name: c.name, Input: c.input}})
			}
			return append(out, fakeapi.Reply{Text: "All done."})
		}},
		{"cards.75", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{saved(1, "me.md", "Likes oat milk"), {Text: "All done."}}
		}},
		{"cards.76", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Tool: &outside}, saved(1, "me.md", "Likes oat milk"), {Text: "All done."}}
		}},
		{"cards.77", func(chan struct{}) []fakeapi.Reply {
			c := setRoutine("Eng brief", "daily 09:00", "Read #eng and tell Sam what is new.", "")
			return []fakeapi.Reply{{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: c.name, Input: c.input}}, {Text: "All done."}}
		}},
		{"cards.21", stack},
		{"cards.22", stack},
		{"cards.23", stack},
		{"cards.24", stack},
		{"cards.34", stack},
		{"cards.25", nil},
		{"slack.8", nil},
		{"github.1", nil},
		{"github.10", nil},
		{"firstrun.1", nil},
		{"firstrun.2", nil},
		{"firstrun.3", nil},
		{"firstrun.4", nil},
		{"settings.39", nil},
		{"settings.40", func(release chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Never seen.", Pause: release}}
		}},
		{"settings.41", nil},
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
		{"settings.37", nil},
		{"settings.38", nil},
		{"settings.9", nil},
		{"settings.10", nil},
		{"settings.24", nil},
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
		{"motion.1", func(release chan struct{}) []fakeapi.Reply {
			replies := append([]fakeapi.Reply{{Text: "First reply."}, {Text: "Second reply."}}, proposal()(release)...)
			return append(replies, brief(release)...)
		}},
		{"motion.2", nil},
		{"motion.7", nil},
		{"look.1", nil},
		{"look.4", nil},
		{"look.7", nil},
		{"look.8", nil},
		{"look.5", nil},
		{"look.6", nil},
		{"bots.36", func(chan struct{}) []fakeapi.Reply {
			c := remember("me.md", "Likes oat milk")
			return []fakeapi.Reply{{Tool: &outside}, {Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: c.name, Input: c.input}},
				{Text: "Card's up."}, {Status: http.StatusForbidden}}
		}},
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
			return append([]fakeapi.Reply{{Tool: &outside}}, proposal(save, fakeapi.Reply{Text: "Noted."})(release)...)
		}},
		{"timers.67", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__routines__set_routine",
				Input: `{"name":"Morning brief","schedule":"weekdays 08:30","prompt":"Read #eng since the last brief."}`}
			out := []fakeapi.Reply{{Tool: &outside}, {Tool: &set}, {Text: "Card's up."}}
			for i, input := range []string{
				`{"name":"Morning brief","schedule":"daily 09:15","prompt":"Read #eng since the last brief."}`,
				`{"name":"Morning brief","schedule":"daily 09:15","prompt":"Read #eng since the last brief.","paused":true}`,
				`{"name":"Morning brief","schedule":"daily 09:15","prompt":"Read #eng since the last brief.","rename_to":"Dawn brief"}`,
				`{"name":"Dawn brief","schedule":"daily 09:15","prompt":"Read #eng since the last brief.","remove":true}`,
			} {
				change := fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i+2), Name: "mcp__routines__set_routine", Input: input}
				out = append(out, fakeapi.Reply{Tool: &change}, fakeapi.Reply{Text: "Card's up."})
			}
			return out
		}},
		{"timers.26", nil},
		{"timers.27", nil},
		{"timers.45", nil},
		{"timers.46", nil},
		{"timers.28", brief},
		{"timers.58", brief},
		{"timers.29", nil},
		{"timers.38", nil},
		{"timers.39", nil},
		{"timers.40", nil},
		{"timers.59", nil},
		{"timers.60", nil},
		{"timers.61", nil},
		{"timers.62", func(release chan struct{}) []fakeapi.Reply {
			return append([]fakeapi.Reply{{Status: http.StatusInternalServerError}}, brief(release)...)
		}},
		{"timers.64", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{rateLimited(time.Hour)}
		}},
		{"timers.66", nil},
		{"briefs.26", brief},
		{"briefs.40", brief},
		{"briefs.6", func(release chan struct{}) []fakeapi.Reply {
			return append(brief(release), fakeapi.Reply{Status: http.StatusForbidden})
		}},
		{"skills.11", skillCard},
		{"skills.12", skillCard},
		{"skills.18", func(chan struct{}) []fakeapi.Reply {
			set := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__routines__set_routine",
				Input: `{"name":"Weekly status","schedule":"weekdays 16:00","prompt":"Write my weekly status update.","skills":["status-update"]}`}
			drop := fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__routines__set_routine",
				Input: `{"name":"Weekly status","schedule":"weekdays 16:00","prompt":"Write my weekly status update.","skills":[]}`}
			swap := fakeapi.ToolUse{ID: "toolu_3", Name: "mcp__routines__set_routine",
				Input: `{"name":"Weekly status","schedule":"weekdays 16:00","prompt":"Write my weekly status update.","skills":["weekly-notes"]}`}
			return []fakeapi.Reply{{Tool: &outside}, {Tool: &set}, {Text: "Card's up."}, {Tool: &drop}, {Text: "Card's up."},
				{Tool: &swap}, {Text: "Card's up."}}
		}},
		{"skills.21", nil},
		{"skills.22", nil},
		{"skills.24", skillCard},
		{"skills.26", nil},
		{"skills.27", nil},
		{"skills.36", nil},
		{"memory.25", nil},
		{"memory.26", nil},
		{"setup.41", nil},
		{"setup.42", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "What do you write most?"}, {Text: "Sure."}, {Text: "Where to?"}}
		}},
		{"setup.43", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it."}, {Text: "Got it."}}
		}},
		{"setup.44", asks(write)},
		{"setup.20", asks(write)},
		{"setup.12", asks(write, voice, remind)},
		{"setup.27", asks(write, voice)},
		{"setup.28", asks(write)},
		{"setup.29", asks(write, voice)},
		{"setup.38", needing(`["slack","coding","web"]`, fakeapi.Reply{Text: "Here's a first draft."})},
		{"setup.39", needing(`["github:pulls","github:ci"]`)},
		{"setup.40", needing(`["slack"]`)},
		{"setup.45", needing(`["slack","coding"]`)},
		{"setup.30", func(release chan struct{}) []fakeapi.Reply {
			return append(asks(write, voice)(release), fakeapi.Reply{Text: "You draft Sam's emails. Right?"})
		}},
		{"setup.31", func(release chan struct{}) []fakeapi.Reply {
			held := fakeapi.Reply{Text: "Noted.", Pause: release}
			return append(asks(write)(release), held, fakeapi.Reply{Text: "Noted."}, held, held)
		}},
		{"dialog.2", nil},
		{"dialog.3", nil},
		{"motion.8", nil},
		{"motion.9", nil},
		{"setup.13", asks(write, voice, remind, more)},
		{"setup.14", asks(write, voice, remind, more, done)},
		{"setup.22", func(release chan struct{}) []fakeapi.Reply {
			return append(asks(write)(release), fakeapi.Reply{Text: "Noted."})
		}},
		{"setup.21", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Got it."}}
		}},
		{"jobs.57", nil},
		{"jobs.61", nil},
		{"jobs.62", nil},
		{"jobs.63", nil},
		{"jobs.107", nil},
		{"jobs.85", nil},
		{"jobs.58", nil},
		{"jobs.111", nil},
		{"jobs.116", nil},
		{"jobs.117", nil},
		{"settings.18", nil},
		{"settings.29", nil},
		{"settings.30", nil},
		{"settings.31", nil},
		{"settings.32", nil},
		{"settings.33", nil},
		{"settings.34", nil},
		{"settings.35", nil},
		{"settings.36", nil},
		{"settings.27", nil},
		{"settings.28", nil},
		{"art.7", nil},
		{"art.8", nil},
		{"art.9", nil},
		{"art.23", nil},
		{"art.26", nil},
		{"art.28", nil},
		{"art.29", nil},
		{"art.30", nil},
		{"art.31", nil},
		{"art.32", nil},
		{"art.33", nil},
		{"art.34", nil},
		{"art.35", nil},
		{"art.36", nil},
		{"art.37", nil},
		{"art.38", nil},
		{"art.39", nil},
		{"art.41", nil},
		{"art.42", nil},
		{"art.44", nil},
		{"art.45", nil},
		{"art.46", nil},
		{"art.49", nil},
		{"jobs.45", func(chan struct{}) []fakeapi.Reply {
			return []fakeapi.Reply{{Text: "Hi."}, {Text: "Hi again."}}
		}},
	}
	// Each flow runs its own reefd and browser, so at most half the cores' worth run at once. A
	// flow that starts jobs takes two slots: its jobs, verifiers and wakes each start a claude, and a
	// job's end must reach the chat within one wait. The lock makes taking two slots one step.
	slots := make(chan struct{}, max(2, runtime.NumCPU()/2))
	var taking sync.Mutex
	ui := newUIRun(t)
	instance := func(t *testing.T, f flow, w *uiTest) {
		answered := false
		defer func() {
			if !answered {
				w.env <- uiEnv{Error: "setup of " + f.id + " failed"}
			}
			close(w.ack)
		}()
		queued := time.Now()
		n := 1
		if jobsFlows()[f.id].jobs != nil {
			n = 2
		}
		taking.Lock()
		for range n {
			slots <- struct{}{}
		}
		taking.Unlock()
		slotted := time.Now()
		t.Logf("waited %s for a slot", slotted.Sub(queued).Round(time.Millisecond))
		defer func() {
			for range n {
				<-slots
			}
		}()
		fake := fakeapi.New(t)
		w.fake = fake
		check, slackOn := withSlack[f.id]
		var slack *fakeslack.Server
		if slackOn {
			// These flows start signed out: settings.37, settings.38 and setup.40 sign in from the app.
			if f.id == "settings.37" || f.id == "settings.38" || f.id == "chat.34" || f.id == "setup.40" {
				slack = fakeslack.New(t, fakeslack.Config{})
			} else {
				slack = newSlack(t, fake, fakeslack.Config{})
			}
		}
		// chat.26 needs a wait long enough to see.
		env := map[string][]string{"chat.26": {"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=5s"},
			"timers.62": {"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=8s"}, "timers.64": {"CLAUDE_CODE_MAX_RETRIES=0"}}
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
			cfg := fakegithub.Config{}
			if f.id == "github.1" {
				cfg.Approve = w.release
			}
			gh, ghEnv = startGitHub(t, home, cfg)
			env[f.id] = append(env[f.id], ghEnv...)
		}
		if slackOn {
			env[f.id] = append(env[f.id], slack.Env()...)
		}
		r := start(t, home, fake, env[f.id]...)
		fx := fixtures[f.id]
		if slackOn {
			r.connect(t, `["slack"]`)
		}
		fake.Queue(seedArtifacts(t, r, f.id)...)
		if f.replies != nil && strings.HasPrefix(w.title, repliesFor[f.id]) {
			fake.Queue(f.replies(w.release)...)
		}
		jf := jobsFlows()[f.id]
		if jf.jobs != nil {
			queueJobs(t, fake, jf.jobs(w.release))
		}
		w.hook = func(state string) {
			if jf.hook != nil {
				jf.hook(t, r, state)
			}
			if fc != nil {
				fc.to(t, state)
			}
			if fx.hook != nil {
				fx.hook(t, r, state)
			}
		}
		w.restarted = func() string {
			if err := r.wait(15 * time.Second); err != nil {
				t.Errorf("reefd before it is started again: %v", err)
			}
			r = start(t, home, fake, env[f.id]...)
			return r.url + "/?token=" + r.token
		}
		if !ownerUnset[f.id] {
			if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
				t.Fatalf("PUT /api/owner: %d", res.StatusCode)
			}
		}

		// Last: a seeded timer fires within seconds and needs the connections and replies in place.
		if fx.seed != nil {
			fx.seed(t, r)
		}

		t.Logf("set up in %s", time.Since(slotted).Round(time.Millisecond))
		w.env <- uiEnv{N: w.n, URL: r.url + "/?token=" + r.token, Zone: _zone}
		answered = true
		started := time.Now()
		res := ui.finish(t, w)
		t.Logf("ran %s", time.Since(started).Round(time.Millisecond))
		if res.Status != "passed" {
			t.Fatalf("playwright %s: %s", res.Status, strings.Join(res.Errors, "\n"))
		}
		if slackOn {
			check(t, slack)
		}
		if githubOn {
			checkGitHub(t, home, gh)
		}
		if f.id == "art.8" {
			equal(t, "what Show in Finder opened", readFile(t, filepath.Join(r.bin, "opened")), "-R "+filepath.Join(r.artifactsDir(), "job-hunt.md")+"\n")
		}
		if f.id == "art.45" {
			folder := filepath.Join(r.home, "exports", strconv.FormatInt(r.bot, 10))
			file := filepath.Join(folder, "explainer.html")
			equal(t, "what Export opened", readFile(t, filepath.Join(r.bin, "opened")), "-R "+file+"\n-R "+filepath.Join(folder, "report.html")+"\n")
			if page := readFile(t, file); !strings.HasPrefix(page, "<!doctype html>") {
				t.Errorf("the exported page begins %.40q", page)
			}
		}
		if jf.after != nil {
			jf.after(t, r, fake)
		}
	}
	var decided, running sync.WaitGroup
	for _, f := range flows {
		decided.Add(1)
		running.Add(1)
		go func() {
			defer running.Done()
			var once sync.Once
			decide := func() { once.Do(decided.Done) }
			defer decide()
			t.Run(f.id, func(t *testing.T) {
				flow, err := ui.add(t, f.id)
				decide()
				if err != nil {
					t.Fatal(err)
				}
				for range flow.tests {
					w, err := ui.next(flow)
					if err != nil {
						t.Fatal(err)
					}
					instance(t, f, w)
				}
			})
		}()
	}
	decided.Wait()
	workers := cap(slots)
	if os.Getenv("REEF_BROWSER") == "webkit" {
		// Some of GitHub's Macs are half as fast as others. There two flows at once in WebKit ran past
		// their limits, and the nightly run can take longer.
		workers = 1
	}
	ui.play(t, workers)
	running.Wait()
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
