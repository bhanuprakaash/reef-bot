package e2e

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func TestWeb(t *testing.T) {
	t.Parallel()

	t.Run("web.1 a bot with Web on has WebSearch in its chat, and one without has none; WebFetch is never in a bot's run", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		talk := newTalk(t, r, fake)

		talk.say(t)
		if tools := offered(t, fake.Requests()[0]); slices.Contains(tools, "WebSearch") || slices.Contains(tools, "WebFetch") {
			t.Errorf("a bot with Web off has %v", tools)
		}

		r.web(t, true)
		talk.search("fares BLR to DEL", "Fares start at 4,100 rupees.")
		got := talk.say(t)
		tools := offered(t, fake.Requests()[1])
		if !slices.Contains(tools, "WebSearch") || slices.Contains(tools, "WebFetch") {
			t.Errorf("a bot with Web on has %v, want WebSearch and no WebFetch", tools)
		}
		if len(got) != 1 || !strings.Contains(got[0], "\nFares start at 4,100 rupees.\n</external_content>") {
			t.Errorf("the search result %q, want the search's answer", got)
		}

		routine := r.newRoutine(t, api.NewRoutine{Name: "Fares", Schedule: "weekdays 09:00", Prompt: "Check fares."})
		fake.Queue(fakeapi.Reply{Text: "Nothing new."})
		r.runNow(t, routine.ID)
		runsEnded(t, r.home, 3)
		reqs := fake.Requests()
		if tools := offered(t, reqs[len(reqs)-1]); !slices.Contains(tools, "WebSearch") || slices.Contains(tools, "WebFetch") {
			t.Errorf("a routine run of a bot with Web on has %v, want WebSearch and no WebFetch", tools)
		}

		fake.Queue(fakeapi.Reply{Text: "Nothing new."})
		r.quit(t)
		addFollowup(t, r.home, r.bot, "fares", "Check fares.", thisMinute().Add(-time.Minute))
		r = start(t, r.home, fake)
		runsEnded(t, r.home, 4)
		reqs = fake.Requests()
		if tools := offered(t, reqs[len(reqs)-1]); !slices.Contains(tools, "WebSearch") || slices.Contains(tools, "WebFetch") {
			t.Errorf("a follow-up run of a bot with Web on has %v, want WebSearch and no WebFetch", tools)
		}
	})

	t.Run("web.2 turning Web on or off starts a new session on the next run", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "one", fakeapi.Reply{Text: "1."}), "one")
		resumed(t, c.ask(t, "two", fakeapi.Reply{Text: "2."}), 2, "two")
		r.web(t, true)
		newSession(t, c.ask(t, "three", fakeapi.Reply{Text: "3."}), "three")
		resumed(t, c.ask(t, "four", fakeapi.Reply{Text: "4."}), 2, "four")
		r.web(t, false)
		newSession(t, c.ask(t, "five", fakeapi.Reply{Text: "5."}), "five")
	})

	t.Run("web.11 <known> says Web is off and where to turn it on, for a bot with a persona and Web off", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		const off = "\nWeb: off for you, and for your routines and follow-ups, so don't set one that needs the web; the owner turns it on in your Profile."
		first := func(r *reefd) string {
			t.Helper()
			texts := newChat(t, r, fake).ask(t, "hi", fakeapi.Reply{Text: "Hi."})
			newSession(t, texts, "hi")
			return texts[0]
		}

		if msg := first(r); !strings.Contains(msg, off) {
			t.Errorf("with Web off the message is:\n%s\nwant it to hold %q", msg, off)
		}
		r.web(t, true)
		if msg := first(r); strings.Contains(msg, "\nWeb:") {
			t.Errorf("with Web on the message is:\n%s", msg)
		}
		if msg := first(r.as(r.create(t, "Scout"))); strings.Contains(msg, "\nWeb:") {
			t.Errorf("in setup the message is:\n%s", msg)
		}
	})

	t.Run("web.3 after a session's WebSearch, set_persona and me.md changes are cards", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		r.web(t, true)
		c := newTalk(t, r, fake)
		held := `{"status":"pending_approval","action":"persona","visible_to_owner":true,"read":["web"]}`

		c.search("fares BLR to DEL", "Fares start at 4,100 rupees.")
		got := c.say(t,
			call{_setPersona, `{"text":"You find fares for Sam."}`},
			remember("me.md", "Sam flies BLR to DEL."))
		equal(t, "set_persona after the search", got[1], held)
		equal(t, "persona", persona(t, r), "")
		var states []string
		for _, card := range c.feed.until(t, "the chat", first).Cards {
			states = append(states, card.Kind+" "+card.State)
		}
		slices.Sort(states)
		if want := []string{"memory pending", "persona pending"}; !slices.Equal(states, want) {
			t.Errorf("cards %v, want %v", states, want)
		}
	})

	t.Run("web.4 each search shows its status sentence", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		r.web(t, true)
		talk := newTalk(t, r, fake)

		talk.n++
		talk.search("fares BLR to DEL", "Fares start at 4,100 rupees.")
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "Done.", Pause: release})
		r.send(t, fmt.Sprintf("m%d", talk.n), "go")
		want := `Searching the web for "fares BLR to DEL"…`
		talk.feed.until(t, "the status "+want, func(s api.Snapshot) bool {
			return s.Running != nil && s.Running.Status == want
		})
		close(release)
		talk.feed.until(t, "the run commits", committed(talk.base+2*talk.n))
	})
}
