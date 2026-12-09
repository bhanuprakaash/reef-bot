package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

const (
	_notSent = "Not sent yet: Sam sees a card for it. Don't retry, don't say it was sent, and don't " +
		"mention the card, approving or waiting: a word like \"Got it.\" is enough for it."
	_refused = "Refused: only the one call the prompt gives is allowed."
	_ship    = `{"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}`
	_shipOut = `{"channel_id":"eng","message":"Shipping 4.2 today"}`
	_tell    = "Tell eng we ship 4.2"
)

// deck is a bot with Slack on, owner Sam, whose chat a test watches. A deck is one reefd, so the
// behaviours that share one run in turn, and each card ends before the next to its channel and
// thread is proposed, or the newer would replace it.
type deck struct {
	r     *reefd
	home  string
	fake  *fakeapi.Server
	slack *fakeslack.Server
	feed  *feed
	n     int // messages the owner has sent
}

func newDeck(t *testing.T, env ...string) *deck {
	t.Helper()
	fake := fakeapi.New(t)
	slack := fakeslack.New(t, fake, fakeslack.Config{})
	home := t.TempDir()
	r := start(t, home, fake, env...)
	r.connect(t, `["slack"]`)
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	d := &deck{r: r, home: home, fake: fake, slack: slack, feed: r.watch(t)}
	d.feed.until(t, "the first snapshot", first)
	return d
}

func sendCall(input string) call { return call{"mcp__send__send_message", input} }

// script queues the model's replies to the next message: each call, then "Card's up.", held until
// release is closed when it is not nil.
func (d *deck) script(release chan struct{}, calls ...call) {
	for i, c := range calls {
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: fmt.Sprintf("toolu_%d_%d", d.n, i), Name: c.name, Input: c.input}})
	}
	d.fake.Queue(fakeapi.Reply{Text: "Card's up.", Pause: release})
}

// ask sends the owner's message, has the model make each call and then say "Card's up.", and waits
// for the run to commit. It returns the chat then.
func (d *deck) ask(t *testing.T, text string, calls ...call) api.Snapshot {
	t.Helper()
	d.n++
	d.script(nil, calls...)
	d.r.send(t, fmt.Sprintf("m%d", d.n), text)
	return d.feed.until(t, "the run commits", committed(2*d.n))
}

// propose is ask for a send.
func (d *deck) propose(t *testing.T, calls ...call) api.Snapshot {
	t.Helper()
	return d.ask(t, _tell, calls...)
}

// heard wants the latest message to have reached the model as the owner's text with exactly these
// updates before it.
func (d *deck) heard(t *testing.T, text string, updates ...string) {
	t.Helper()
	want := text
	if len(updates) > 0 {
		want = strings.Join(updates, "\n") + "\n\n" + text
	}
	if got := lastPrompt(t, d.fake); !strings.HasSuffix(got, want) || strings.Count(got, "[Update") != len(updates) {
		t.Errorf("the message was %q, want it to end %q", got, want)
	}
}

// click answers the card and returns the response's status and the card.
func (d *deck) click(t *testing.T, id int64, body string) (int, api.Card) {
	t.Helper()
	res := request(t, d.r.client, http.MethodPost,
		fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, id), body)
	var c api.Card
	if res.StatusCode == http.StatusOK {
		decode(t, res, &c)
	}
	return res.StatusCode, c
}

// goesOut scripts the send run of a click: Slack's send with this input, then a closing text.
func (d *deck) goesOut(input string) {
	d.fake.Queue(
		fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: input}},
		fakeapi.Reply{Text: "Sent."},
	)
}

// posted is the inputs of the sends fake Slack received.
func (d *deck) posted() []string {
	var out []string
	for _, c := range d.slack.Calls() {
		if c.Tool == "slack_send_message" {
			out = append(out, string(c.Input))
		}
	}
	return out
}

// cardIn waits until the chat shows the card in state.
func (d *deck) cardIn(t *testing.T, id int64, state string) {
	t.Helper()
	d.feed.until(t, fmt.Sprintf("card %d is %s", id, state), func(s api.Snapshot) bool {
		return slices.ContainsFunc(s.Cards, func(c api.Card) bool { return c.ID == id && c.State == state })
	})
}

// newest is the last card of the chat.
func newest(t *testing.T, s api.Snapshot) api.Card {
	t.Helper()
	if len(s.Cards) == 0 {
		t.Fatal("the chat has no card")
	}
	return s.Cards[len(s.Cards)-1]
}

// tail is the states of the n newest cards.
func tail(cards []api.Card, n int) []string {
	var out []string
	for _, c := range cards[max(0, len(cards)-n):] {
		out = append(out, c.State)
	}
	return out
}

// lastPrompt is the owner's message of the latest model call, as the model got it.
func lastPrompt(t *testing.T, fake *fakeapi.Server) string {
	t.Helper()
	texts := userTexts(t, fake.Requests()[len(fake.Requests())-1])
	return texts[len(texts)-1]
}

func TestCards(t *testing.T) {
	t.Parallel()

	t.Run("a bot without Slack has no send tool", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fakeslack.New(t, fake, fakeslack.Config{})
		talk := newTalk(t, start(t, t.TempDir(), fake), fake)
		talk.say(t)
		if tools := toolNames(t, fake.Requests()[0]); slices.Contains(tools, "mcp__send__send_message") {
			t.Fatalf("a bot without Slack has %v", tools)
		}
	})

	t.Run("send, edit and discard", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		var a api.Card
		var failure string

		t.Run("cards.1 a send the bot proposes is a card, nothing reaches Slack, and the reply lands", func(t *testing.T) {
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

			if a = newest(t, snap); len(snap.Cards) != 1 || a.Kind != api.CardSend || a.State != api.CardPending ||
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
			if status, again := d.click(t, a.ID, `{"accept":true}`); status != http.StatusOK || again.State != api.CardDone {
				t.Errorf("a click after it sent: %d %+v", status, again)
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
			const thread = "1796115600.000100"
			c := newest(t, d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"On it","reply_to":"`+thread+`"}`)))
			d.heard(t, _tell, `[Update: Sam sent your message to Eng team (eng): "Shipping 4.2 today"]`)
			out := `{"channel_id":"eng","message":"On it","thread_ts":"` + thread + `"}`
			d.goesOut(out)
			if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone || got.ReplyTo != thread {
				t.Fatalf("card %+v", got)
			}
			if sent := d.posted(); len(sent) != 2 || sent[1] != out {
				t.Errorf("Slack was sent %v", sent)
			}
		})

		t.Run("cards.2 a send Slack refuses is failed, with Slack's words", func(t *testing.T) {
			c := newest(t, d.propose(t, sendCall(`{"channel":"nowhere","to":"Nowhere","text":"hi"}`)))
			d.heard(t, _tell, `[Update: Sam sent your message to Eng team (eng): "On it"]`)
			d.goesOut(`{"channel_id":"nowhere","message":"hi"}`)
			_, got := d.click(t, c.ID, `{"accept":true}`)
			if got.State != api.CardFailed || !strings.Contains(got.Result, "channel_not_found: nowhere") {
				t.Fatalf("card %+v", got)
			}
			failure = got.Result
		})

		t.Run("cards.3 Edit first sends the edited text, and a blank edit is refused", func(t *testing.T) {
			c := newest(t, d.propose(t, sendCall(_ship)))
			d.heard(t, _tell, "[Update: the send to Nowhere (nowhere) didn't go: "+failure+"]")
			if status, _ := d.click(t, c.ID, `{"accept":true,"text":"  "}`); status != http.StatusBadRequest {
				t.Fatalf("a blank edit: %d, want 400", status)
			}
			d.goesOut(`{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}`)
			status, got := d.click(t, c.ID, `{"accept":true,"text":"Shipping 4.2 today, 10am"}`)
			if status != http.StatusOK || got.State != api.CardDone || got.Text != "Shipping 4.2 today" ||
				got.Final != "Shipping 4.2 today, 10am" {
				t.Fatalf("click: %d %+v", status, got)
			}
			if sent := d.posted(); len(sent) != 4 || sent[3] != `{"channel_id":"eng","message":"Shipping 4.2 today, 10am"}` {
				t.Errorf("Slack was sent %v", sent)
			}
		})

		t.Run("cards.4 Discard sends nothing, and the card shows it was discarded", func(t *testing.T) {
			c := newest(t, d.propose(t, sendCall(_ship)))
			d.heard(t, _tell, `[Update: Sam edited and sent your message to Eng team (eng): "Shipping 4.2 today, 10am"]`)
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
	})

	t.Run("updates and the list of cards", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)

		t.Run("cards.9 how a card ended reaches the bot with the owner's next message, and starts no run", func(t *testing.T) {
			a := newest(t, d.propose(t, sendCall(_ship)))
			d.goesOut(_shipOut)
			if _, got := d.click(t, a.ID, `{"accept":true}`); got.State != api.CardDone {
				t.Fatalf("click: %+v", got)
			}
			calls := len(d.fake.Requests())
			time.Sleep(500 * time.Millisecond)
			if got := d.r.watch(t).until(t, "the latest chat", first); got.Running != nil || len(d.fake.Requests()) != calls {
				t.Fatalf("a card's end started a run: %d model calls, was %d", len(d.fake.Requests()), calls)
			}

			// The next message carries the line; nothing of it shows in the chat or the sidebar.
			snap := d.propose(t, sendCall(`{"channel":"eng","to":"Eng team","text":"B"}`))
			d.heard(t, _tell, `[Update: Sam sent your message to Eng team (eng): "Shipping 4.2 today"]`)
			for _, m := range snap.Messages {
				if strings.Contains(m.Text, "[Update") {
					t.Errorf("the chat shows %q", m.Text)
				}
			}
			if bots := d.r.bots(t); bots[0].Preview != "Card's up." {
				t.Errorf("preview %q", bots[0].Preview)
			}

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

		t.Run("cards.10 a new session's first message lists the pending cards", func(t *testing.T) {
			long := strings.Repeat("x", 100)
			d.propose(t, sendCall(_ship))
			d.propose(t, sendCall(`{"channel":"general","to":"General","text":"`+long+`"}`))
			ageLastRun(t, d.home, 2*time.Hour)
			d.ask(t, "what's open?")

			day := time.Now().UTC().Format(time.DateOnly)
			want := _starterKnown + d.r.artifactsBlock("Sam") + "\nSlack links: https://example.slack.com/archives/<channel id>/p<ts without the dot>" +
				"\n<cards>\nWaiting for an answer: don't propose these again.\n" +
				"- card waiting for Sam's answer since " + day + `: send to Eng team (eng): "Shipping 4.2 today"` + "\n" +
				"- card waiting for Sam's answer since " + day + `: send to General (general): "` +
				strings.Repeat("x", 80) + `..."` + "\n</cards>\n</known>"
			if got := lastPrompt(t, d.fake); !strings.Contains(got, want) {
				t.Errorf("first message:\n%s\nwant it to hold:\n%s", got, want)
			}
		})
	})

	t.Run("replaced, guarded and watched", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		other := d.r.watch(t)
		use := func(id, tool, input string) fakeapi.Reply {
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: tool, Input: input}}
		}

		t.Run("cards.11 a card answered through one client shows its outcome in every stream", func(t *testing.T) {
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
			if sent := d.posted(); len(sent) != 1 {
				t.Errorf("Slack was sent %v, want only the one that was allowed", sent)
			}
		})

		t.Run("cards.16 a send run that errors fails the card with the error, and sends nothing", func(t *testing.T) {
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

	t.Run("a Send click after Slack left Claude Code fails the card at once, with no model run", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		if err := os.WriteFile(filepath.Join(d.fake.ConfigDir(), ".claude.json"), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		d.r.connections(t, http.MethodPost)
		calls := len(d.fake.Requests())

		_, got := d.click(t, c.ID, `{"accept":true}`)
		if got.State != api.CardFailed || got.Result != "Slack is not set up in Claude Code" {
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
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("click: %+v", got)
		}
		d.fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_2", Name: "mcp__send__send_message", Input: _ship}},
			fakeapi.Reply{Text: "Already on its way."},
		)
		snap := d.feed.until(t, "the retry commits", committed(2))
		if got := newest(t, snap); len(snap.Cards) != 1 || got.ID != c.ID || got.State != api.CardDone {
			t.Errorf("cards %+v, want only the first, done", snap.Cards)
		}
		want := `This message was already proposed: Sam sent your message to Eng team (eng): "Shipping 4.2 today". ` +
			`Don't propose it again.`
		reqs := d.fake.Requests()
		if got := toolResults(t, reqs[len(reqs)-1]); len(got) != 1 || got[0] != want {
			t.Errorf("the retry was told %q, want %q", got, want)
		}
		if sent := d.posted(); len(sent) != 1 {
			t.Errorf("Slack was sent %v", sent)
		}
	})

	// A draft the bot saved is what a card's text came from.
	t.Run("drafts", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		n := 0
		// draft saves a draft and proposes it, and returns the card and the draft's file.
		draft := func(t *testing.T) (api.Card, string, string) {
			n++
			text := fmt.Sprintf("Draft %d: shipping 4.2", n)
			save := call{"mcp__progress__save_progress", fmt.Sprintf(`{"about":"Draft to eng","text":%q}`, text)}
			c := newest(t, d.propose(t, save, sendCall(fmt.Sprintf(`{"channel":"eng","to":"Eng team","text":%q}`, text))))
			files, _ := filepath.Glob(filepath.Join(d.home, "bots", fmt.Sprint(d.r.bot), "memory", "progress", "*.md"))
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
			c, _, file := draft(t)
			writeFile(t, file, "# Draft to eng\nShipping 4.3 today\n")
			_, got := d.click(t, c.ID, `{"accept":true}`)
			if got.State != api.CardStale || len(d.posted()) != 0 {
				t.Fatalf("card %+v, Slack was sent %v", got, d.posted())
			}
			equal(t, "the changed draft", readFile(t, file), "# Draft to eng\nShipping 4.3 today\n")
		})

		t.Run("cards.7 a draft that is gone makes its card stale too", func(t *testing.T) {
			c, _, file := draft(t)
			d.heard(t, _tell, "[Update: the card for Eng team (eng) was stale (its draft changed), nothing sent]")
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if _, got := d.click(t, c.ID, `{"accept":false}`); got.State != api.CardStale {
				t.Fatalf("card %+v", got)
			}
		})

		t.Run("cards.7 a card that is sent removes its draft", func(t *testing.T) {
			c, text, file := draft(t)
			d.heard(t, _tell, "[Update: the card for Eng team (eng) was stale (its draft changed), nothing sent]")
			d.goesOut(fmt.Sprintf(`{"channel_id":"eng","message":%q}`, text))
			if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone || there(file) {
				t.Fatalf("card %+v, draft still there: %v", got, there(file))
			}
		})

		t.Run("cards.7 a card that is discarded removes its draft", func(t *testing.T) {
			c, _, file := draft(t)
			if _, got := d.click(t, c.ID, `{"accept":false}`); got.State != api.CardDiscarded || there(file) {
				t.Fatalf("card %+v, draft still there: %v", got, there(file))
			}
		})

		t.Run("cards.7 a card that fails keeps its draft", func(t *testing.T) {
			c, _, file := draft(t)
			d.fake.Queue(fakeapi.Reply{Text: "No."})
			if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardFailed || !there(file) {
				t.Fatalf("card %+v, draft there: %v", got, there(file))
			}
		})
	})
}
