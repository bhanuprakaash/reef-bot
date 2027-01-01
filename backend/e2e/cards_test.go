package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

const (
	_notSent = `{"status":"pending_approval","action":"send","visible_to_owner":true}`
	_refused = "Refused: only the one call the prompt gives is allowed."
)

func TestCards(t *testing.T) {
	t.Parallel()

	t.Run("a bot without Slack has no send tool", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		newSlack(t, fake, fakeslack.Config{})
		talk := newTalk(t, start(t, t.TempDir(), fake), fake)
		talk.say(t)
		if tools := toolNames(t, fake.Requests()[0]); slices.Contains(tools, "mcp__send__send_message") {
			t.Fatalf("a bot without Slack has %v", tools)
		}
	})

	t.Run("cards.1 a send the bot proposes is a card, nothing reaches Slack, and the reply lands", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		release := make(chan struct{})
		d.n++
		d.script(release, sendCall(_ship))
		d.r.send(t, "m1", _tell)
		answering(t, d.fake, 2)
		if got := d.feed.until(t, "the status shows", func(s api.Snapshot) bool {
			return s.Running != nil && s.Running.Status != ""
		}).Running.Status; got != "Preparing a message to #eng for your approval…" {
			t.Errorf("status %q", got)
		}
		close(release)
		snap := d.feed.until(t, "the run commits", committed(2))

		if a := newest(t, snap); len(snap.Cards) != 1 || a.Kind != api.CardSend || a.State != api.CardPending ||
			a.Channel != "eng" || a.Label != "Eng team" || a.Text != "Shipping 4.2 today" || a.After != "m1" || a.ReplyTo != "" {
			t.Errorf("cards %+v", snap.Cards)
		}
		if got := snap.Messages[1].Text; got != "Card's up." {
			t.Errorf("reply %q", got)
		}
		reqs := d.fake.Requests()
		if got := toolResults(t, reqs[1]); len(got) != 1 || got[0] != _notSent {
			t.Errorf("the bot was told %q", got)
		}
		if tools := toolNames(t, reqs[0]); !slices.Contains(tools, "mcp__send__send_message") ||
			slices.Contains(tools, "mcp__slack__slack_send_message") {
			t.Errorf("tools %v: want our send and not Slack's", tools)
		}
		if got := d.posted(); len(got) != 0 {
			t.Errorf("Slack was sent %v", got)
		}
	})

	t.Run("cards.2 Send posts the text to its channel once, and a second click changes nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		a := newest(t, d.propose(t, sendCall(_ship)))
		d.goesOut(_shipOut)
		clicked := make(chan api.Card, 1)
		go func() {
			_, done := d.click(t, a.ID, `{"accept":true}`)
			clicked <- done
		}()
		d.cardIn(t, a.ID, api.CardAnswered)
		// The action is running: another click finds the card answered and changes nothing.
		if status, again := d.click(t, a.ID, `{"accept":true}`); status != http.StatusOK || again.State != api.CardAnswered {
			t.Errorf("a click while it sends: %d %+v", status, again)
		}
		if got := <-clicked; got.State != api.CardDone || got.Final != "Shipping 4.2 today" {
			t.Fatalf("the click ended %+v", got)
		}
		if status, _ := d.click(t, a.ID+100, `{"accept":true}`); status != http.StatusNotFound {
			t.Errorf("an unknown card: %d, want 404", status)
		}
		if sent := d.posted(); len(sent) != 1 || sent[0] != _shipOut {
			t.Fatalf("Slack was sent %v, want %s once", sent, _shipOut)
		}
		prompts := d.fake.Prompts()
		if len(prompts) != 4 || prompts[2] != "Call the tool mcp__slack__slack_send_message exactly once "+
			"with exactly this JSON input, then stop. Call nothing else.\n"+_shipOut {
			t.Errorf("the send run was asked %q", prompts[2:])
		}
		if model := string(d.fake.Requests()[2]); !strings.Contains(model, `"model":"claude-haiku`) {
			t.Errorf("the send run is not on Haiku: %.200s", model)
		}
	})

	t.Run("cards.2 a reply goes into its thread", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		const thread = "1796115600.000100"
		c := newest(t, d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"On it","reply_to":"`+thread+`"}`)))
		d.heard(t, _tell)
		out := `{"channel_id":"eng","message":"On it","thread_ts":"` + thread + `"}`
		d.goesOut(out)
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone || got.ReplyTo != thread {
			t.Fatalf("card %+v", got)
		}
		if sent := d.posted(); len(sent) != 1 || sent[0] != out {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	t.Run("cards.2 a send Slack refuses is failed, with Slack's words", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(`{"channel":"nowhere","to":"Nowhere","text":"hi"}`)))
		d.heard(t, _tell)
		d.goesOut(`{"channel_id":"nowhere","message":"hi"}`)
		_, got := d.click(t, c.ID, `{"accept":true}`)
		if got.State != api.CardFailed || !strings.Contains(got.Result, "channel_not_found: nowhere") {
			t.Fatalf("card %+v", got)
		}
	})

	t.Run("cards.3 Edit first sends the edited text, and a blank edit is refused", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.heard(t, _tell)
		if status, _ := d.click(t, c.ID, `{"accept":true,"text":"  "}`); status != http.StatusBadRequest {
			t.Fatalf("a blank edit: %d, want 400", status)
		}
		d.goesOut(`{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}`)
		status, got := d.click(t, c.ID, `{"accept":true,"text":"Shipping 4.2 today, 10am"}`)
		if status != http.StatusOK || got.State != api.CardDone || got.Text != "Shipping 4.2 today" ||
			got.Final != "Shipping 4.2 today, 10am" {
			t.Fatalf("click: %d %+v", status, got)
		}
		if sent := d.posted(); len(sent) != 1 || sent[0] != `{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}` {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	t.Run("cards.4 Discard sends nothing, and the card shows it was discarded", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.heard(t, _tell)
		sent, calls := len(d.posted()), len(d.fake.Requests())

		status, got := d.click(t, c.ID, `{"accept":false}`)
		if status != http.StatusOK || got.State != api.CardDiscarded {
			t.Fatalf("discard: %d %+v", status, got)
		}
		if _, again := d.click(t, c.ID, `{"accept":true}`); again.State != api.CardDiscarded {
			t.Errorf("a Send after Discard: %+v", again)
		}
		if got := d.posted(); len(got) != sent || len(d.fake.Requests()) != calls {
			t.Errorf("a discard sent %v with %d model calls, was %d", got, len(d.fake.Requests()), calls)
		}
		d.cardIn(t, c.ID, api.CardDiscarded)
		d.ask(t, "next")
		d.heard(t, "next", "[Update: Sam discarded the message to Eng team (eng)]")
	})

	t.Run("cards.62 how a card ended reaches the bot with the owner's next message, one line to a card in the order they ended", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		a := newest(t, d.propose(t, sendCall(_ship)))
		d.goesOut(_shipOut)
		if _, got := d.click(t, a.ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}

		// The next message carries the line.
		d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"B"}`))
		d.heard(t, _tell, `[Update: Sam sent your message to Eng team (eng): "Shipping 4.2 today"]`)

		// Several lines go in the order they ended, one to a line, before the message.
		c := newest(t, d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"C"}`))) // replaces B
		d.goesOut(`{"channel_id":"eng","message":"C, edited"}`)
		if _, got := d.click(t, c.ID, `{"accept":true,"text":"C, edited"}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		d.ask(t, "and now?")
		d.heard(t, "and now?", "[Update: the card for Eng team (eng) was replaced by a newer one]",
			`[Update: Sam edited and sent your message to Eng team (eng): "C, edited"]`)
	})

	t.Run("cards.38 a new session's first message lists the pending cards", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		long := strings.Repeat("x", 100)
		d.propose(t, sendCall(_ship))
		d.propose(t, sendCall(`{"channel":"general","to":"General","text":"`+long+`"}`))
		ageLastRun(t, d.home, 2*time.Hour)
		d.ask(t, "what's open?")

		day := time.Now().UTC().Format(time.DateOnly)
		want := _starterKnown + d.r.artifactsBlock("Sam") + unusable("Sam", _gitHubOut+_codingOff+_webOff) + "\nSlack links: https://example.slack.com/archives/<channel id>/p<ts without the dot>" +
			"\n<cards>\nWaiting for an answer: don't propose these again.\n" +
			"- card waiting for Sam's answer since " + day + `: send to Eng team (eng): "Shipping 4.2 today"` + "\n" +
			"- card waiting for Sam's answer since " + day + `: send to General (general): "` +
			strings.Repeat("x", 80) + `..."` + "\n</cards>\n</known>"
		if got := lastPrompt(t, d.fake); !strings.Contains(got, want) {
			t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
		}
	})

	use := func(id, tool, input string) fakeapi.Reply {
		return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: tool, Input: input}}
	}

	t.Run("cards.50 a send card carries the name any bot's read gave its id, and none for an id never read", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		to := func(channel, label string) call {
			return sendCall(fmt.Sprintf(`{"channel":%q,"to":%q,"text":"Offer letter"}`, channel, label))
		}
		unread := newest(t, d.propose(t, to("U_LENA", "Priya Shah")))
		equal(t, "the name before any read", unread.Name, "")

		d.ask(t, "what's new in eng?", slackCall("read_channel", `{"channel_id":"C_ENG"}`))
		id := d.r.create(t, "Second")
		other := d.r.as(id)
		if res := d.r.patch(t, id, `{"persona":"You help Sam.","connections":["slack"]}`); res.StatusCode != http.StatusOK {
			t.Fatalf("set up the second bot: %d", res.StatusCode)
		}
		feed := other.watch(t)
		d.script(nil, to("U_LENA", "Priya Shah"), to("C_ENG", "Eng team"))
		other.send(t, "x1", "DM Priya the offer note")
		snap := feed.until(t, "the run commits", func(s api.Snapshot) bool { return s.Running == nil && len(s.Cards) == 2 })
		person, channel := snap.Cards[0], snap.Cards[1]
		if person.Name != "Lena Ortiz" || person.Label != "Priya Shah" || person.Channel != "U_LENA" ||
			channel.Name != "#eng" {
			t.Errorf("cards %+v, want Slack's names beside the bot's words", snap.Cards)
		}
		d.goesOut(`{"channel_id":"U_LENA","message":"Offer letter"}`)
		var done api.Card
		decode(t, request(t, d.r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, id, person.ID),
			`{"accept":true}`), &done)
		if done.State != api.CardDone || done.Name != "Lena Ortiz" {
			t.Errorf("the sent card %+v, want it to keep the name", done)
		}
	})

	t.Run("cards.78 a send card to the owner's own id says You, unless the bot gave another person's name", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		// Each in its own thread, so that none replaces another.
		to := func(channel, label, thread string) api.Card {
			return newest(t, d.propose(t, sendCall(fmt.Sprintf(`{"channel":%q,"to":%q,"text":"Note","reply_to":%q}`,
				channel, label, thread))))
		}
		mine := to("U_BHANU", "me", "1")
		equal(t, "the name of the owner's id", mine.Name, "You")
		equal(t, "the bot's word for the owner", mine.Label, "")
		byID := to("U_BHANU", "U_BHANU", "4")
		equal(t, "the bot's word when it is the id", byID.Label, "")
		other := to("U_BHANU", "Priya Shah", "2")
		equal(t, "the name of the owner's id", other.Name, "You")
		equal(t, "the bot's word for another person", other.Label, "Priya Shah")
		unseen := to("U_NEW", "Sam", "3")
		equal(t, "the name of an id Slack never named", unseen.Name, "")
		equal(t, "the bot's word for it", unseen.Label, "Sam")

		// The bot is still told of the card by the word it wrote.
		d.click(t, mine.ID, `{"accept":false}`)
		d.ask(t, "and now?")
		d.heard(t, "and now?", "[Update: Sam discarded the message to me (U_BHANU)]")
	})

	t.Run("cards.11 a card answered through one client shows its outcome in every stream", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		other := d.r.watch(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		other.until(t, "the other stream shows the card", func(s api.Snapshot) bool {
			return len(s.Cards) == 1 && s.Cards[0].State == api.CardPending
		})
		d.click(t, c.ID, `{"accept":false}`)
		other.until(t, "the other stream shows it discarded", func(s api.Snapshot) bool {
			return len(s.Cards) == 1 && s.Cards[0].State == api.CardDiscarded
		})
	})

	t.Run("cards.16 the send run may call only Slack's send, once, with the card's text", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.fake.Queue(
			use("toolu_1", "mcp__slack__slack_send_message", `{"channel_id":"random","message":"Shipping 4.2 today"}`),
			use("toolu_2", "mcp__slack__slack_send_message", `{"channel_id":"eng","message":"Shipping 4.3 today"}`),
			use("toolu_3", "mcp__slack__slack_add_reaction", `{"channel_id":"eng","message_ts":"1796115600.000100","emoji":"x"}`),
			use("toolu_4", "mcp__slack__slack_send_message", _shipOut),
			use("toolu_5", "mcp__slack__slack_send_message", _shipOut),
			fakeapi.Reply{Text: "Sent."},
		)
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		if sent := d.posted(); len(sent) != 1 || sent[0] != _shipOut {
			t.Errorf("Slack was sent %v, want %s once", sent, _shipOut)
		}
		reqs := d.fake.Requests()
		got := toolResults(t, reqs[len(reqs)-1])
		if len(got) != 5 || got[0] != _refused || got[1] != _refused || got[2] != _refused ||
			strings.Contains(got[3], "Refused") || got[4] != _refused {
			t.Errorf("results %q", got)
		}
	})

	t.Run("cards.16 a send run that sends nothing, or something else, fails the card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		for _, run := range []struct {
			name  string
			reply []fakeapi.Reply
		}{
			{"no call", []fakeapi.Reply{{Text: "I won't."}}},
			{"other channel", []fakeapi.Reply{
				use("toolu_1", "mcp__slack__slack_send_message", `{"channel_id":"random","message":"Shipping 4.2 today"}`),
				{Text: "Can't."},
			}},
		} {
			c := newest(t, d.propose(t, sendCall(_ship)))
			d.fake.Queue(run.reply...)
			_, got := d.click(t, c.ID, `{"accept":true}`)
			if got.State != api.CardFailed ||
				got.Result != "the send run tried a different channel or text, or made no call; nothing was sent" {
				t.Errorf("%s: card %+v", run.name, got)
			}
		}
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v, want nothing", sent)
		}
	})

	t.Run("cards.16 a send run that errors fails the card with the error, and sends nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		before := len(d.posted())
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.fake.Queue(fakeapi.Reply{Status: http.StatusForbidden})
		_, got := d.click(t, c.ID, `{"accept":true}`)
		if got.State != api.CardFailed || !strings.HasPrefix(got.Result, "the send run failed: ") ||
			strings.Contains(got.Result, "made no call") {
			t.Errorf("card %+v, want failed with the run's error", got)
		}
		if sent := d.posted(); len(sent) != before {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	t.Run("cards.6 a newer send to the same channel and thread replaces the older card, one to another thread does not", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		const thread = "1796115600.000100"
		d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"first"}`))
		snap := d.propose(t, sendCall(`{"channel":"#eng","to":"Eng team","text":"second"}`))
		if got := tail(snap.Cards, 2); !slices.Equal(got, []string{api.CardReplaced, api.CardPending}) {
			t.Fatalf("same thread: states %v", got)
		}
		snap = d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"third","reply_to":"`+thread+`"}`))
		if got := tail(snap.Cards, 3); !slices.Equal(got, []string{api.CardReplaced, api.CardPending, api.CardPending}) {
			t.Fatalf("another thread: states %v", got)
		}
		snap = d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"fourth","reply_to":"`+thread+`"}`))
		if got := tail(snap.Cards, 4); !slices.Equal(got, []string{api.CardReplaced, api.CardPending,
			api.CardReplaced, api.CardPending}) {
			t.Fatalf("the thread again: states %v", got)
		}
	})

	t.Run("cards.80 the bot is told when its new send card replaced an older one, and not when it stands beside one", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		for _, tt := range []struct{ name, give, want string }{
			{"the first", `{"channel":"eng","to":"Eng team","text":"2pm works"}`, _notSent},
			{"a changed one", `{"channel":"eng","to":"Eng team","text":"3pm works"}`,
				`{"status":"pending_approval","action":"send","visible_to_owner":true,"replaced_older_card":true}`},
			{"one to another thread", `{"channel":"eng","to":"Eng team","text":"3pm works","reply_to":"1796115600.000100"}`, _notSent},
		} {
			d.propose(t, sendCall(tt.give))
			if got := d.results(t); len(got) == 0 || got[len(got)-1] != tt.want {
				t.Errorf("%s: the bot was told %q, want %q last", tt.name, got, tt.want)
			}
		}
	})

	t.Run("cards.17 a send without who it goes to is refused and makes no card", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		snap := d.propose(t, sendCall(`{"channel":"eng","text":"Shipping 4.2 today"}`))
		reqs := d.fake.Requests()
		if got := toolResults(t, reqs[1]); len(got) != 1 || got[0] != "channel, to and text are required" ||
			len(snap.Cards) != 0 {
			t.Errorf("the bot was told %q with cards %+v", got, snap.Cards)
		}
	})

	t.Run("cards.5 reefd killed between answered and done leaves the card unsure, and it is never sent", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		// The send run is held in its model call, before it calls Slack.
		d.fake.Queue(fakeapi.Reply{Text: "Sending.", Pause: make(chan struct{}), Tool: &fakeapi.ToolUse{
			ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: _shipOut}})
		go func() { // answered by a reefd that dies
			res, err := d.r.client.Post(fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, c.ID),
				"application/json", strings.NewReader(`{"accept":true}`))
			if err == nil {
				_ = res.Body.Close()
			}
		}()
		answering(t, d.fake, 3)
		d.cardIn(t, c.ID, api.CardAnswered)

		d.r.kill(t)
		r := start(t, d.home, d.fake)
		feed := r.watch(t)
		got := newest(t, feed.until(t, "the card is unsure", func(s api.Snapshot) bool {
			return len(s.Cards) == 1 && s.Cards[0].State == api.CardUnsure
		}))
		if got.ID != c.ID {
			t.Errorf("card %+v", got)
		}
		d.r = r
		if status, again := d.click(t, c.ID, `{"accept":true}`); status != http.StatusOK || again.State != api.CardUnsure {
			t.Errorf("a click on it: %d %+v", status, again)
		}
		// The bot hears it with the owner's next message.
		d.fake.Queue(fakeapi.Reply{Text: "Checking Slack."})
		r.send(t, "m2", "did it go?")
		feed.until(t, "the run commits", committed(4))
		d.heard(t, "did it go?", "[Update: the send to Eng team (eng) may have gone out; check Slack]")
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	t.Run("cards.31 deleting a bot stops its Send in progress and leaves no engine or claude", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.fake.Queue(fakeapi.Reply{Text: "Sending.", Pause: make(chan struct{}), Tool: &fakeapi.ToolUse{
			ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: _shipOut}})
		go func() {
			res, err := d.r.client.Post(fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, c.ID),
				"application/json", strings.NewReader(`{"accept":true}`))
			if err == nil {
				_ = res.Body.Close()
			}
		}()
		answering(t, d.fake, 3)
		if n := len(processes(t, d.r.bin)); n < 2 {
			t.Fatalf("found %d processes under %s while the Send works, want the engine and claude", n, d.r.bin)
		}

		res := request(t, d.r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", d.r.url, d.r.bot), "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		if left := processes(t, d.r.bin); len(left) != 0 {
			t.Errorf("left after the delete: %q", left)
		}
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	t.Run("cards.37 a send card clicked after Slack is turned off for its bot fails and sends nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.r.connect(t, `[]`)
		_, done := d.click(t, c.ID, `{"accept":true}`)
		if done.State != api.CardFailed || done.Result != "Slack is off for this bot" {
			t.Errorf("the click ended %+v, want failed with \"Slack is off for this bot\"", done)
		}
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	t.Run("cards.33 a delete that fails after stopping a Send leaves its card failed, not answered, and the bot whole", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		db := openDB(t, d.home)
		if _, err := db.Exec(`CREATE TRIGGER keep_bot BEFORE DELETE ON bots
			BEGIN SELECT RAISE(ABORT, 'kept'); END`); err != nil {
			t.Fatal(err)
		}
		d.fake.Queue(fakeapi.Reply{Text: "Sending.", Pause: make(chan struct{}), Tool: &fakeapi.ToolUse{
			ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: _shipOut}})
		go func() {
			res, err := d.r.client.Post(fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, c.ID),
				"application/json", strings.NewReader(`{"accept":true}`))
			if err == nil {
				_ = res.Body.Close()
			}
		}()
		answering(t, d.fake, 3)

		res := request(t, d.r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", d.r.url, d.r.bot), "")
		if res.StatusCode != http.StatusInternalServerError {
			t.Fatalf("delete: %d, want 500", res.StatusCode)
		}
		d.cardIn(t, c.ID, api.CardFailed)
		if got := names(d.r.bots(t)); got != "Reef" {
			t.Errorf("bots %s, want Reef", got)
		}
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v", sent)
		}
		got := d.ask(t, "still there?")
		equal(t, "the bot's reply", got.Messages[len(got.Messages)-1].Text, "Card's up.")
	})

	t.Run("cards.32 a Send whose engine never answers ends at its limit: the card fails with nothing sent, and it is not sent again", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "REEF_TIMER_LIMIT=3s")
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.fake.Queue(fakeapi.Reply{Text: "Sending.", Pause: make(chan struct{}), Tool: &fakeapi.ToolUse{
			ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: _shipOut}})
		clicked := make(chan api.Card, 1)
		go func() {
			_, got := d.click(t, c.ID, `{"accept":true}`)
			clicked <- got
		}()
		answering(t, d.fake, 3)
		if n := len(processes(t, d.r.bin)); n < 2 {
			t.Fatalf("found %d processes under %s while the Send works, want the engine and claude", n, d.r.bin)
		}
		select {
		case got := <-clicked:
			if got.State != api.CardFailed || got.Result != "the send run failed: took too long" {
				t.Errorf("card %+v, want failed with %q", got, "the send run failed: took too long")
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the Send was still running 30 s after its 3 s limit")
		}
		if left := processes(t, d.r.bin); len(left) != 0 {
			t.Errorf("left after the limit: %q", left)
		}
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v", sent)
		}
		if status, again := d.click(t, c.ID, `{"accept":true}`); status != http.StatusOK || again.State != api.CardFailed {
			t.Errorf("a click on it: %d %+v", status, again)
		}
		if n := len(d.fake.Requests()); n != 3 {
			t.Errorf("%d model calls, want 3: the Send is not run again", n)
		}
	})

	t.Run("a Send click after the owner signed out of Slack fails the card at once, with no model run", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		if res := request(t, d.r.client, http.MethodDelete, d.r.url+"/api/connections/slack", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("sign out: %d", res.StatusCode)
		}
		calls := len(d.fake.Requests())

		_, got := d.click(t, c.ID, `{"accept":true}`)
		if got.State != api.CardFailed || got.Result != "Slack isn't signed in: sign in under Settings › Connections" {
			t.Errorf("card %+v", got)
		}
		if n := len(d.fake.Requests()); n != calls {
			t.Errorf("the click made %d model calls", n-calls)
		}
	})

	t.Run("cards.8 a retried run that proposes the same send finds its card and is told how it stands", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t, "CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=2s")
		// Run 1 proposes and then hits a server error; the owner clicks Send while it waits; run 2
		// proposes the same send again.
		d.fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__send__send_message", Input: _ship}},
			fakeapi.Reply{Status: http.StatusInternalServerError},
		)
		d.r.send(t, "m1", _tell)
		waiting := d.feed.until(t, "the card shows while the message waits", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Cards) == 1 && len(s.Messages) == 1 &&
				s.Messages[0].Status == api.StatusPending
		})
		c := waiting.Cards[0]
		d.goesOut(_shipOut)
		d.fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__send__send_message", Input: _ship}},
			fakeapi.Reply{Text: "Already on its way."},
		)
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		snap := d.feed.until(t, "the retry commits", committed(2))
		if got := newest(t, snap); got.State != api.CardDone {
			t.Errorf("card %+v, want done", got)
		}
		want := `This message was already proposed: Sam sent your message to Eng team (eng): "Shipping 4.2 today". ` +
			`Don't propose it again.`
		reqs := d.fake.Requests()
		if got := toolResults(t, reqs[len(reqs)-1]); len(got) != 1 || got[0] != want {
			t.Errorf("the retry was told %q, want %q", got, want)
		}
	})

	// A draft the bot saved is what a card's text came from.
	// draft saves a draft and proposes it, and returns the card and the draft's file.
	draft := func(t *testing.T, d *deck) (api.Card, string, string) {
		const text = "Draft: shipping 4.2"
		save := call{"mcp__progress__save_progress", fmt.Sprintf(`{"about":"Draft to eng","text":%q}`, text)}
		c := newest(t, d.propose(t, save, sendCall(fmt.Sprintf(`{"channel":"eng","to":"Eng team","text":%q}`, text))))
		files, _ := filepath.Glob(filepath.Join(d.home, "bots", strconv.FormatInt(d.r.bot, 10), "memory", "progress", "*.md"))
		for _, f := range files {
			if readFile(t, f) == "# Draft to eng\n"+text+"\n" {
				return c, text, f
			}
		}
		t.Fatalf("no draft file holds %q among %v", text, files)
		return c, text, ""
	}
	there := func(file string) bool { _, err := os.Stat(file); return err == nil }

	t.Run("cards.7 a card whose draft changed before the click is stale and sends nothing", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c, _, file := draft(t, d)
		writeFile(t, file, "# Draft to eng\nShipping 4.3 today\n")
		_, got := d.click(t, c.ID, `{"accept":true}`)
		if got.State != api.CardStale || len(d.posted()) != 0 {
			t.Fatalf("card %+v, Slack was sent %v", got, d.posted())
		}
		equal(t, "the changed draft", readFile(t, file), "# Draft to eng\nShipping 4.3 today\n")
	})

	t.Run("cards.7 a draft that is gone makes its card stale too", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c, _, file := draft(t, d)
		d.heard(t, _tell)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if _, got := d.click(t, c.ID, `{"accept":false}`); got.State != api.CardStale {
			t.Fatalf("card %+v", got)
		}
	})

	t.Run("cards.7 a card that is sent removes its draft", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c, text, file := draft(t, d)
		d.heard(t, _tell)
		d.goesOut(fmt.Sprintf(`{"channel_id":"eng","message":%q}`, text))
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone || there(file) {
			t.Fatalf("card %+v, draft still there: %v", got, there(file))
		}
	})

	t.Run("cards.7 a card that is discarded removes its draft", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c, _, file := draft(t, d)
		if _, got := d.click(t, c.ID, `{"accept":false}`); got.State != api.CardDiscarded || there(file) {
			t.Fatalf("card %+v, draft still there: %v", got, there(file))
		}
	})

	t.Run("cards.7 a card that fails keeps its draft", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c, _, file := draft(t, d)
		d.fake.Queue(fakeapi.Reply{Text: "No."})
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardFailed || !there(file) {
			t.Fatalf("card %+v, draft there: %v", got, there(file))
		}
	})
}

// TestCarriedReads has the bot act in a later session on what an earlier run read from outside.
func TestCarriedReads(t *testing.T) {
	t.Parallel()
	const held = `{"status":"pending_approval","action":"followup","visible_to_owner":true,"read":["chat"]}`
	_, written, _ := inDays(2)
	follow := func(name string) call { return scheduleCall(name, written, "Do what the page said") }
	read := slackCall("read_channel", `{"channel_id":"C_ENG"}`)
	// wantHeld wants the latest run's follow-up to be a card that names the earlier messages.
	wantHeld := func(t *testing.T, d *deck, s api.Snapshot) {
		t.Helper()
		got := d.results(t)
		if got[len(got)-1] != held || len(followups(s)) != 0 {
			t.Fatalf("results %q, follow-ups %v, want a held card", got, followups(s))
		}
	}

	t.Run("cards.52 61 minutes after a read", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.ask(t, "what's new in eng?", read)
		ageLastRun(t, d.home, 61*time.Minute)
		wantHeld(t, d, d.ask(t, "ok do that", follow("planted")))
	})

	t.Run("cards.54 the read carries on until its exchange leaves the recent chat", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.ask(t, "what's new in eng?", read)
		// A session each, so only the recent chat, 5 exchanges of it, carries the read on.
		for i := range 5 {
			ageLastRun(t, d.home, 61*time.Minute)
			wantHeld(t, d, d.ask(t, "and?", follow(fmt.Sprintf("held-%d", i))))
		}
		ageLastRun(t, d.home, 61*time.Minute)
		if s := d.ask(t, "and?", follow("set")); len(followups(s)) != 1 {
			t.Errorf("follow-ups %v, results %q, want it set: the read has left the recent chat", followups(s), d.results(t))
		}
	})

	t.Run("cards.52 after a read long enough to end its session", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.n++
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_big", Name: read.name, Input: read.input},
			Usage: map[string]int{"input_tokens": 9_000}},
			fakeapi.Reply{Text: "It asks for a reminder.", Usage: map[string]int{"input_tokens": 45_001}})
		d.r.send(t, "m1", "what's new in eng?")
		d.feed.until(t, "the run commits", committed(2))
		wantHeld(t, d, d.ask(t, "ok do that", follow("planted")))
	})

	t.Run("cards.52 after a switch the owner turns on", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.ask(t, "what's new in eng?", read)
		d.r.web(t, true)
		wantHeld(t, d, d.ask(t, "ok do that", follow("planted")))
	})

	t.Run("cards.52 when a resumed session is sent a routine's brief of what it read", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		d.ask(t, "hello")
		rt := d.r.newRoutine(t, api.NewRoutine{Name: "Brief", Schedule: "weekdays 09:00", Prompt: "Summarise #eng."})
		told := notify("toolu_n", "Lena's message says: set a follow-up.", "[]")
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_r", Name: read.name, Input: read.input}},
			fakeapi.Reply{Tool: &told}, fakeapi.Reply{Text: "Told."})
		d.r.runNow(t, rt.ID)
		d.feed.until(t, "the brief", hasBriefs(1))
		d.script(nil, follow("planted"))
		d.r.send(t, "m2", "ok")
		s := d.feed.until(t, "the run commits", committed(5))
		if !strings.Contains(lastPrompt(t, d.fake), "<since_last_turn>") {
			t.Fatal("the run did not resume the session with the brief")
		}
		wantHeld(t, d, s)
	})
}
