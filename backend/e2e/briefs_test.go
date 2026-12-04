package e2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// _notifySchema is notify_owner's input schema as the mock-up's SDK generated it, key order kept.
const _notifySchema = `{"type":"object","properties":{"text":{"type":"string"},"items":{"type":"array",` +
	`"items":{"type":"object","properties":{"id":{"type":"string","pattern":"^(slack|gmail):\\S+$",` +
	`"description":"the item's ` + "`id`" + ` from the tool result or <ledger>, e.g. ` +
	`slack:C_ENG:2026-11-25T11:05 or gmail:t_lena"},"summary":{"type":"string","description":` +
	`"one line: who, what, by when"},"status":{"type":"string","enum":["open","resolved"]}},` +
	`"required":["id","summary","status"]},"description":"each thing the text reports, so later runs ` +
	`know what was told and what is still open: open while it still needs the owner or someone is ` +
	`still waiting, resolved once it's done or answered. Empty if the text reports no such thing."}},` +
	`"required":["text","items"],"$schema":"http://json-schema.org/draft-07/schema#"}`

// _notifyWords is notify_owner's description as the mock-up writes it, with the owner Sam.
const _notifyWords = "Tell Sam something from a routine or follow-up run: the brief itself, or what changed. " +
	"The whole message goes here; nothing else from this run reaches them. Before telling an item in " +
	"<ledger> again, check it's still open: its source since the item (its id says where), and done.md, " +
	"where things that closed elsewhere are archived. One still open is told as still waiting, with how " +
	"long since it was asked; one done or answered since is left out. A source you couldn't read (a " +
	"timeout, an error) is reported for you in a line after it, so leave it out; if that's all there is " +
	"to say, don't call this."

// toolDef is the description and input schema of a tool in a model request.
func toolDef(t *testing.T, req json.RawMessage, name string) (description, schema string) {
	t.Helper()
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
	for _, tl := range body.Tools {
		if tl.Name == name {
			return tl.Description, string(tl.InputSchema)
		}
	}
	t.Fatalf("no tool %s", name)
	return "", ""
}

// notify is a model call that calls notify_owner.
func notify(id, text, items string) fakeapi.ToolUse {
	input, _ := json.Marshal(text)
	return fakeapi.ToolUse{ID: id, Name: "mcp__owner__notify_owner",
		Input: fmt.Sprintf(`{"text":%s,"items":%s}`, input, items)}
}

func TestBriefs(t *testing.T) {
	t.Parallel()
	s := newShelf(t, fakeslack.Config{})
	standup := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
	feed := s.r.watch(t)
	feed.until(t, "the first snapshot", first)
	const told = "First part.\n\nSecond part."
	const couldnt = "Couldn't run: Slack is off for this bot. Turn it on in Profile."

	t.Run("briefs.1 only notify_owner's text reaches the owner, word for word; the run's own reply never shows", func(t *testing.T) {
		hold := make(chan struct{})
		one, two := notify("toolu_n1", "  First part.\n", "[]"), notify("toolu_n2", "Second part.",
			`[{"id":"slack:C_ENG:2026-11-25T11:05","summary":"review the retry-loop PR","status":"open"}]`)
		s.fake.Queue(
			fakeapi.Reply{Tool: &one},
			fakeapi.Reply{Text: "One more.", Tool: &two, Pause: hold},
			fakeapi.Reply{Text: "THIS REPLY MUST NOT SHOW"})
		from := time.Now()
		s.r.runNow(t, standup.ID)

		got := feed.until(t, "the status shows while the second call is held", func(snap api.Snapshot) bool {
			return snap.Running != nil && snap.Running.Status == "Writing to you…"
		})
		if len(briefs(got)) != 0 {
			t.Errorf("a brief showed while the run works: %+v", got.Messages)
		}
		close(hold)
		got = feed.until(t, "the brief shows", hasBriefs(1))
		wantBrief(t, briefs(got)[0], from, told,
			api.Brief{Timer: standup.ID, Kind: api.TimerRoutine, Name: "Standup", Lines: []string{}})
		if len(got.Messages) != 1 {
			t.Errorf("messages %+v, want only the brief", got.Messages)
		}
		reqs := s.fake.Requests()
		if got := toolResults(t, reqs[2]); !slices.Equal(got, []string{_queued, _queued}) {
			t.Errorf("notify_owner answered %q, want %q twice", got, _queued)
		}
	})

	t.Run("notify_owner has the mock-up's description and input schema, word for word", func(t *testing.T) {
		words, schema := toolDef(t, s.fake.Requests()[0], "mcp__owner__notify_owner")
		if words != _notifyWords {
			t.Errorf("description %q, want %q", words, _notifyWords)
		}
		if schema != _notifySchema {
			t.Errorf("schema %s, want %s", schema, _notifySchema)
		}
	})

	t.Run("briefs.3 a quiet day leaves no message and no outbox row, moves the bookmark of what it read, and the fire is done", func(t *testing.T) {
		read := fakeapi.ToolUse{ID: "toolu_q1", Name: "mcp__slack__slack_read_channel", Input: `{"channel_id":"eng"}`}
		s.fake.Queue(fakeapi.Reply{Tool: &read})
		s.quiet()
		s.r.runNow(t, standup.ID)
		runsEnded(t, s.home, 2)
		if got, want := markOf(t, s.home, standup.ID), lastStart(t, s.home); got != want {
			t.Errorf("Standup's bookmark %d after the quiet day, want the run's start %d", got, want)
		}

		got := s.r.watch(t).until(t, "the first snapshot", first)
		if len(got.Messages) != 1 {
			t.Errorf("messages %+v, want only the first brief", got.Messages)
		}
		if rows := column(t, s.home, "SELECT count(*) FROM outbox WHERE label != ''"); !slices.Equal(rows, []string{"1"}) {
			t.Errorf("briefs in the outbox %v, want 1", rows)
		}
		if errs := column(t, s.home, "SELECT COALESCE(error, 'none') FROM runs ORDER BY id"); !slices.Equal(errs, []string{"none", "none"}) {
			t.Errorf("run errors %v, want none", errs)
		}
		if open := column(t, s.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); !slices.Equal(open, []string{"0"}) {
			t.Errorf("timer events waiting to run %v, want 0", open)
		}
		// The routine's run saw what the last brief told: briefs.7, for a timer run.
		want := "(Routine \"Standup\")\nYou: " + told
		if texts := userTexts(t, s.fake.Requests()[3]); !strings.Contains(texts[0], want) {
			t.Errorf("the quiet run's first message %q lacks %q", texts[0], want)
		}
	})

	t.Run("briefs.5 a routine whose bot has Slack off doesn't run: the badge over Couldn't run, no model call, the fire done", func(t *testing.T) {
		s.r.connect(t, `[]`)
		calls := len(s.fake.Requests())
		from := time.Now()
		s.r.runNow(t, standup.ID)

		got := feed.until(t, "the error shows", hasBriefs(2))
		wantBrief(t, briefs(got)[1], from, "", api.Brief{Timer: standup.ID, Kind: api.TimerRoutine,
			Name: "Standup", Lines: []string{}, Error: couldnt})
		if n := len(s.fake.Requests()); n != calls {
			t.Errorf("%d model calls, want %d: nothing runs", n, calls)
		}
		runs := column(t, s.home, "SELECT COALESCE(error, 'none') FROM runs ORDER BY id")
		if runs[2] != "Slack is off for this bot. Turn it on in Profile." {
			t.Errorf("run errors %v, want the third to say why", runs)
		}
		bot := s.r.bots(t)[0]
		if bot.LastBrief < from.UnixMilli() || bot.Preview != couldnt {
			t.Errorf("the bot shows last brief %d and preview %q, want %d on and %q", bot.LastBrief, bot.Preview, from.UnixMilli(), couldnt)
		}

		s.restart(t) // done until the next slot: a start doesn't try it again
		s.r.watch(t).until(t, "the first snapshot", first)
		if n := len(s.fake.Requests()); n != calls {
			t.Errorf("%d model calls after a start, want %d", n, calls)
		}
		if open := column(t, s.home, "SELECT count(*) FROM events WHERE source = 'timer' AND run_id IS NULL"); !slices.Equal(open, []string{"0"}) {
			t.Errorf("timer events waiting to run %v, want 0", open)
		}
	})

	t.Run("briefs.7 the recent chat includes briefs, and leaves out a routine that couldn't run", func(t *testing.T) {
		s.r.connect(t, `["slack"]`)
		c := newChat(t, s.r, s.fake)
		texts := c.ask(t, "What's new?", fakeapi.Reply{Text: "Not much."})
		want := "<recent_chat>\nThe last messages of this chat:\n\n(Routine \"Standup\")\nYou: " + told +
			"\n</recent_chat>\n\n"
		if !strings.Contains(texts[0], want) {
			t.Errorf("the first message %q lacks %q", texts[0], want)
		}
	})
}

func TestCantRun(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		slack *fakeslack.Config
		want  string
	}{
		{"signed out", &fakeslack.Config{NeedsAuth: true}, "Couldn't run: Slack is signed out. Sign in again in Claude Code (/mcp)."},
		{"not set up in Claude Code", nil, "Couldn't run: Slack isn't set up in Claude Code."},
	} {
		t.Run("briefs.5 a routine whose Slack is "+c.name+" doesn't run, with no model call", func(t *testing.T) {
			t.Parallel()
			fake := fakeapi.New(t)
			if c.slack != nil {
				fakeslack.New(t, fake, *c.slack)
			}
			s := newShelfOn(t, fake)
			routine := s.r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
			from := time.Now()
			s.r.runNow(t, routine.ID)

			got := s.r.watch(t).until(t, "the error shows", hasBriefs(1))
			wantBrief(t, briefs(got)[0], from, "", api.Brief{Timer: routine.ID, Kind: api.TimerRoutine,
				Name: "Standup", Lines: []string{}, Error: c.want})
			if n := len(fake.Requests()); n != 0 {
				t.Errorf("%d model calls, want none", n)
			}
		})
	}
}
