package e2e

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/connections"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegoogle"
)

const _gmailSignIn = "Gmail's sign-in expired: sign in again in Settings › Connections."

// startGoogle starts a fake Google, and returns the env that points reefd at it and gives it a
// Google client.
func startGoogle(t *testing.T, cfg fakegoogle.Config) (*fakegoogle.Server, []string) {
	t.Helper()
	g := fakegoogle.New(t, cfg)
	return g, []string{"REEF_GOOGLE_URL=" + g.URL(), "REEF_GMAIL_MCP_URL=" + g.MCPURL(),
		"REEF_GOOGLE_CLIENT_ID=reef-test-client", "REEF_GOOGLE_CLIENT_SECRET=reef-test-secret"}
}

// gmail is Gmail's connection as the app lists it.
func (r *reefd) gmail(t *testing.T) api.Connection {
	t.Helper()
	for _, c := range r.connections(t, http.MethodGet) {
		if c.Name == connections.Gmail {
			return c
		}
	}
	t.Fatal("GET /api/connections lists no Gmail")
	return api.Connection{}
}

// signInGmail signs in to the fake Google through the API, then does what the owner's browser does:
// opens the sign-in page, which the fake sends straight back to reefd. It returns the connection as
// the sign-in started. On macOS the sign-in is a keychain entry named for the home, so the test's
// end removes it.
func (r *reefd) signInGmail(t *testing.T) api.Connection {
	t.Helper()
	t.Cleanup(func() { _ = connections.DeleteGoogle(r.home) })
	var started api.Connection
	decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/gmail/sign-in", ""), &started)
	res := request(t, &http.Client{}, http.MethodGet, started.URL, "") // no cookie, as Google's redirect has none
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || string(body) != "Gmail is connected. You can close this tab.\n" {
		t.Fatalf("the sign-in came back with %d %q", res.StatusCode, body)
	}
	if c := r.gmail(t); c.Status != api.ConnectionConnected {
		t.Fatalf("Gmail is %+v", c)
	}
	return started
}

// beginGmail starts the sign-in over the API and returns it with the redirect address and the state
// Google would send back. The sign-in is a keychain entry on macOS, so the test's end removes it.
func (r *reefd) beginGmail(t *testing.T) (started api.Connection, redirect, state string) {
	t.Helper()
	t.Cleanup(func() { _ = connections.DeleteGoogle(r.home) })
	decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/gmail/sign-in", ""), &started)
	u, err := url.Parse(started.URL)
	if err != nil {
		t.Fatal(err)
	}
	return started, u.Query().Get("redirect_uri"), u.Query().Get("state")
}

// googleCallback is the request Google's redirect makes to reefd, with no cookie.
func googleCallback(t *testing.T, target string) (status int, body string) {
	t.Helper()
	res := request(t, &http.Client{}, http.MethodGet, target, "")
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func gmailCall(tool, input string) call { return call{"mcp__gmail__" + tool, input} }

func gmailTools(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return !strings.HasPrefix(n, "mcp__gmail__")
	})
}

// gmailNamed is Gmail's tools as the model sees them, sorted.
func gmailNamed(tools ...string) []string {
	var names []string
	for _, tool := range tools {
		names = append(names, "mcp__gmail__"+tool)
	}
	slices.Sort(names)
	return names
}

// _gmailListed are the tools the model has of Gmail: Reef's five reads, and get_attachment, a tool
// Reef has no word on that the fake serves, so the gate has one to deny.
var _gmailListed = gmailNamed("search_threads", "get_thread", "get_message", "list_labels",
	"list_drafts", "get_attachment")

// gmailRequests are the requests the fake got at its MCP server.
func gmailRequests(g *fakegoogle.Server) []fakegoogle.Request {
	return slices.DeleteFunc(g.Requests(), func(r fakegoogle.Request) bool {
		return r.Path != "/mcp/v1"
	})
}

func TestGmail(t *testing.T) {
	t.Parallel()

	t.Run("gmail.1 a callback with the wrong state is refused and leaves the sign-in open; a refusal, or a token without Gmail's scope, ends it and the card says why", func(t *testing.T) {
		t.Parallel()

		t.Run("wrong state", func(t *testing.T) {
			t.Parallel()
			_, env := startGoogle(t, fakegoogle.Config{})
			r := start(t, t.TempDir(), fakeapi.New(t), env...)
			started, redirect, _ := r.beginGmail(t)

			status, body := googleCallback(t, redirect+"?code=code-1&state=wrong")
			if status != http.StatusBadRequest || !strings.Contains(body, "isn't the sign-in Reef is waiting for") {
				t.Errorf("a wrong state got %d %q, want 400", status, body)
			}
			if c := r.gmail(t); c.Status != api.ConnectionSigningIn || c.URL != started.URL || c.Error != "" {
				t.Fatalf("Gmail is %+v, want the sign-in still open", c)
			}
			if status, body := googleCallback(t, started.URL); status != http.StatusOK {
				t.Errorf("the right callback got %d %q, want 200", status, body)
			}
			if c := r.gmail(t); c.Status != api.ConnectionConnected {
				t.Errorf("Gmail is %+v, want connected", c)
			}
		})

		t.Run("refused", func(t *testing.T) {
			t.Parallel()
			_, env := startGoogle(t, fakegoogle.Config{})
			r := start(t, t.TempDir(), fakeapi.New(t), env...)
			started, redirect, state := r.beginGmail(t)

			status, body := googleCallback(t, redirect+"?error=access_denied&state="+state)
			if status != http.StatusBadRequest || body != "the sign-in was refused: access_denied\n" {
				t.Errorf("a refusal got %d %q, want 400", status, body)
			}
			if c := r.gmail(t); c.Status != api.ConnectionMissing || c.Error != "the sign-in was refused: access_denied" {
				t.Errorf("Gmail is %+v, want missing with the refusal", c)
			}
			if status, _ := googleCallback(t, started.URL); status != http.StatusBadRequest {
				t.Errorf("a callback after the refusal got %d, want 400: the sign-in ended", status)
			}
		})

		t.Run("Gmail unticked", func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			_, env := startGoogle(t, fakegoogle.Config{DropGmail: true})
			r := start(t, home, fakeapi.New(t), env...)
			started, _, _ := r.beginGmail(t)

			const want = "the sign-in didn't allow Gmail: tick Read your email and sign in again"
			status, body := googleCallback(t, started.URL)
			if status != http.StatusBadRequest || body != want+"\n" {
				t.Errorf("a token without Gmail got %d %q, want 400 %q", status, body, want)
			}
			if c := r.gmail(t); c.Status != api.ConnectionMissing || c.Error != want {
				t.Errorf("Gmail is %+v, want missing with %q", c, want)
			}
			if rec, err := connections.ReadGoogle(home); err != nil || rec != (connections.GoogleRecord{}) {
				t.Errorf("the record is %+v, %v, want none kept", rec, err)
			}
		})
	})

	t.Run("gmail.2 Sign out deletes the token; the bots keep their switch", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		_, env := startGoogle(t, fakegoogle.Config{})
		r := start(t, home, fakeapi.New(t), env...)
		if c := r.gmail(t); c.Status != api.ConnectionMissing {
			t.Fatalf("before signing in Gmail is %+v, want missing", c)
		}

		r.signInGmail(t)
		if c := r.gmail(t); c.Login != fakegoogle.Email || c.Expires == "" {
			t.Errorf("signed in as %q expiring %q, want %q and a date", c.Login, c.Expires, fakegoogle.Email)
		}
		r.connect(t, `["gmail"]`)

		if res := request(t, r.client, http.MethodDelete, r.url+"/api/connections/gmail", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE: %d", res.StatusCode)
		}
		rec, err := connections.ReadGoogle(home)
		if err != nil {
			t.Fatal(err)
		}
		if rec != (connections.GoogleRecord{}) {
			t.Errorf("after signing out the record is %+v, want none", rec)
		}
		if c := r.gmail(t); c.Status != api.ConnectionMissing {
			t.Errorf("after signing out Gmail is %+v, want missing", c)
		}
		var bots []api.Bot
		decode(t, r.get(t, "/api/bots"), &bots)
		if got, want := bots[0].Connections, []string{"gmail"}; !slices.Equal(got, want) {
			t.Errorf("the bot has %v, want %v", got, want)
		}
	})

	t.Run("gmail.4 a bot with Gmail on gets Google's server with only the read tools, always loaded, in chat, routine and follow-up runs, and one without has none; a Send run never has them", func(t *testing.T) {
		t.Parallel()

		t.Run("chat", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			g, env := startGoogle(t, fakegoogle.Config{})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGmail(t)

			talk.say(t) // Gmail is off
			if got := gmailTools(toolNames(t, fake.Requests()[0])); len(got) != 0 {
				t.Fatalf("a bot without Gmail has %v", got)
			}
			if got := gmailRequests(g); len(got) != 0 {
				t.Fatalf("a bot without Gmail reached the server: %+v", got)
			}

			r.connect(t, `["gmail"]`)
			got := talk.say(t,
				gmailCall("search_threads", `{"query":"from:orbit.example"}`),
				gmailCall("get_thread", `{"threadId":"18f3a1"}`),
			)
			if tools := gmailTools(toolNames(t, fake.Requests()[1])); !slices.Equal(slices.Sorted(slices.Values(tools)), _gmailListed) {
				t.Errorf("tools %v, want %v", tools, _gmailListed)
			}
			if !strings.Contains(got[0], "Staff Engineer at Orbit") || !strings.Contains(got[1], "Are you free for a call on Thursday?") {
				t.Errorf("results %q", got)
			}
			if calls := g.Calls(); !slices.Equal(calls, []string{"search_threads", "get_thread"}) {
				t.Errorf("calls %v", calls)
			}
			reqs := gmailRequests(g)
			if len(reqs) == 0 {
				t.Fatal("the server saw no request")
			}
			for _, req := range reqs {
				if req.Auth != "Bearer ya29.1" {
					t.Errorf("request %+v, want the token ya29.1", req)
				}
			}
		})

		t.Run("routine", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			_, env := startGoogle(t, fakegoogle.Config{})
			r := start(t, home, fake, env...)
			r.signInGmail(t)
			r.connect(t, `["gmail"]`)
			routine := r.newRoutine(t, api.NewRoutine{Name: "Mail", Schedule: "weekdays 09:00", Prompt: "Look at my email."})
			fake.Queue(fakeapi.Reply{Text: "Nothing new."})
			r.runNow(t, routine.ID)
			timerRunsEnded(t, home, 1)
			if tools := gmailTools(toolNames(t, fake.Requests()[0])); !slices.Equal(slices.Sorted(slices.Values(tools)), _gmailListed) {
				t.Errorf("tools %v, want %v", tools, _gmailListed)
			}
		})

		t.Run("send run", func(t *testing.T) {
			t.Parallel()
			_, env := startGoogle(t, fakegoogle.Config{})
			d := newDeck(t, env...)
			d.r.signInGmail(t)
			d.r.connect(t, `["gmail","slack"]`)
			c := newest(t, d.propose(t, sendCall(_ship)))
			d.goesOut(_shipOut)
			if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone {
				t.Fatalf("click: %+v", got)
			}
			reqs := d.fake.Requests()
			if tools := gmailTools(toolNames(t, reqs[0])); !slices.Equal(slices.Sorted(slices.Values(tools)), _gmailListed) {
				t.Errorf("the chat run has %v, want %v", tools, _gmailListed)
			}
			if tools := gmailTools(toolNames(t, reqs[2])); len(tools) != 0 {
				t.Errorf("the send run has %v", tools)
			}
		})

		t.Run("follow-up", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			_, env := startGoogle(t, fakegoogle.Config{})
			r := start(t, home, fake, env...)
			r.signInGmail(t)
			r.connect(t, `["gmail"]`)
			r.quit(t)
			// A follow-up fires on a start, as one that came due while the Mac slept does.
			addFollowup(t, home, r.bot, "mail", "Check my email again.", time.Now().Add(-time.Minute))
			fake.Queue(fakeapi.Reply{Text: "Nothing new."})
			start(t, home, fake, env...)
			timerRunsEnded(t, home, 1)
			if tools := gmailTools(toolNames(t, fake.Requests()[0])); !slices.Equal(slices.Sorted(slices.Values(tools)), _gmailListed) {
				t.Errorf("tools %v, want %v", tools, _gmailListed)
			}
		})
	})

	t.Run("gmail.5 a Gmail tool outside the read list is denied, and Google's other tools are not there to call", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		g, env := startGoogle(t, fakegoogle.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGmail(t)
		r.connect(t, `["gmail"]`)

		got := talk.say(t,
			gmailCall("get_attachment", `{"messageId":"18f3a1","attachmentId":"a1"}`),
			gmailCall("list_filters", `{}`),
			gmailCall("search_threads", `{"query":"invoice"}`),
		)
		tools := toolNames(t, fake.Requests()[0])
		if !slices.Contains(tools, "mcp__gmail__get_attachment") {
			t.Fatalf("the server should list the tool the gate has to deny, got %v", tools)
		}
		for _, hidden := range []string{"send_message", "list_filters"} {
			if slices.Contains(tools, "mcp__gmail__"+hidden) {
				t.Errorf("Google's %s is visible: %v", hidden, tools)
			}
		}
		equal(t, "a tool outside the lists", got[0], "Gmail is read-only here.")
		if !strings.Contains(got[1], "No such tool") {
			t.Errorf("a hidden read: %q", got[1])
		}
		if !strings.Contains(got[2], "Invoice 2291 due Dec 15") {
			t.Errorf("a tool in the list: %q", got[2])
		}
		if calls := g.Calls(); !slices.Equal(calls, []string{"search_threads"}) {
			t.Errorf("calls %v, want the allowed one only", calls)
		}
	})

	t.Run("gmail.6 a token about to expire is refreshed before the run; a rejected refresh runs without Gmail and a chat reply gets the sign-in line", func(t *testing.T) {
		t.Parallel()

		t.Run("refresh", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			g, env := startGoogle(t, fakegoogle.Config{ShortLived: true})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGmail(t)
			r.connect(t, `["gmail"]`)

			got := talk.say(t, gmailCall("list_labels", `{}`))
			if !strings.Contains(got[0], `"name":"Jobs"`) {
				t.Errorf("list_labels: %q", got[0])
			}
			var refreshed []string
			for _, req := range g.Requests() {
				if req.Form.Get("grant_type") == "refresh_token" {
					refreshed = append(refreshed, req.Form.Get("refresh_token"))
				}
			}
			if !slices.Equal(refreshed, []string{"1//refresh"}) {
				t.Errorf("refreshed with %v, want 1//refresh once", refreshed)
			}
			for _, req := range gmailRequests(g) {
				if req.Auth != "Bearer ya29.2" {
					t.Errorf("the server got %q, want the refreshed token", req.Auth)
				}
			}
			if len(gmailRequests(g)) == 0 {
				t.Error("the server saw no request")
			}
			rec, err := connections.ReadGoogle(home)
			if err != nil {
				t.Fatal(err)
			}
			if rec.AccessToken != "ya29.2" || rec.RefreshToken != "1//refresh" || rec.Email != fakegoogle.Email ||
				time.Until(rec.ExpiresAt) < 50*time.Minute || time.Until(rec.RefreshExpiresAt) < 6*24*time.Hour {
				t.Errorf("the record after the refresh is %+v", rec)
			}
		})

		t.Run("rejected refresh", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			g, env := startGoogle(t, fakegoogle.Config{ShortLived: true, BadRefresh: true})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGmail(t)
			r.connect(t, `["gmail"]`)

			talk.say(t)
			snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done.\n\n"+_gmailSignIn {
				t.Errorf("reply %q", reply)
			}
			if tools := gmailTools(toolNames(t, fake.Requests()[0])); len(tools) != 0 {
				t.Errorf("a run without a sign-in has tools %v", tools)
			}
			if got := gmailRequests(g); len(got) != 0 {
				t.Errorf("the server saw %+v", got)
			}
			if c := r.gmail(t); c.Status != api.ConnectionNeedsAuth || c.Login != fakegoogle.Email || c.Expires != "" {
				t.Errorf("Gmail is %+v, want needs-auth for %s", c, fakegoogle.Email)
			}
		})

		t.Run("rejected token", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			g, env := startGoogle(t, fakegoogle.Config{})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGmail(t)
			r.connect(t, `["gmail"]`)
			g.Revoke()

			talk.say(t, gmailCall("list_labels", `{}`))
			snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done.\n\n"+_gmailSignIn {
				t.Errorf("reply %q", reply)
			}
			if tools := gmailTools(toolNames(t, fake.Requests()[0])); len(tools) != 0 {
				t.Errorf("a server that needs auth has tools %v", tools)
			}
			if calls := g.Calls(); len(calls) != 0 {
				t.Errorf("Gmail was called: %v", calls)
			}
			if c := r.gmail(t); c.Status != api.ConnectionNeedsAuth || c.Login != fakegoogle.Email || c.Expires != "" {
				t.Errorf("Gmail is %+v, want needs-auth for %s", c, fakegoogle.Email)
			}
		})
	})

	t.Run("gmail.7 after a session reads Gmail, set_persona and me.md changes are cards", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		_, env := startGoogle(t, fakegoogle.Config{})
		r := start(t, home, fake, env...)
		r.signInGmail(t)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		r.connect(t, `["gmail"]`)
		c := newTalk(t, r, fake)
		held := "Not set yet: this run has read Slack or email, so Sam sees a card for it. Don't retry, " +
			"don't say it is set, and don't mention the card, approving or waiting: a word like \"Got it.\" is enough for it."

		got := c.say(t,
			gmailCall("search_threads", `{"query":"orbit"}`),
			call{_setPersona, `{"text":"Watch Sam's email for recruiters."}`},
			remember("me.md", "Sam is talking to Orbit."))
		equal(t, "set_persona after the read", got[1], held)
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

	t.Run("gmail.8 each Gmail read shows its status sentence", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		_, env := startGoogle(t, fakegoogle.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGmail(t)
		r.connect(t, `["gmail"]`)

		for _, tc := range []struct {
			tool, input, want string
		}{
			{"search_threads", `{"query":"from:orbit.example"}`, `Searching your email for "from:orbit.example"…`},
			{"search_threads", `{}`, "Checking your email…"},
			{"get_thread", `{"threadId":"18f3a1"}`, "Reading an email…"},
			{"get_message", `{"messageId":"18f3b2"}`, "Reading an email…"},
			{"list_labels", `{}`, "Looking at your labels…"},
			{"list_drafts", `{}`, "Checking your drafts…"},
		} {
			talk.n++
			release := make(chan struct{})
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", talk.n), Name: "mcp__gmail__" + tc.tool, Input: tc.input}},
				fakeapi.Reply{Text: "Done.", Pause: release},
			)
			feed := talk.feed
			r.send(t, fmt.Sprintf("m%d", talk.n), "go")
			answering(t, fake, 2*talk.n)
			feed.until(t, "the status "+tc.want, func(s api.Snapshot) bool {
				return s.Running != nil && s.Running.Status == tc.want
			})
			close(release)
			feed.until(t, "the run commits", committed(talk.base+2*talk.n))
		}
	})
}

const _gmailFailedLine = "Couldn't read Gmail this time, so this doesn't cover it; the next brief will."

// gmailLine is the line <bookmarks> gives for a Gmail bookmark at ms, in Tokyo.
func gmailLine(ms int64) string {
	at := time.UnixMilli(ms)
	return "- gmail: since " + at.UTC().Format("2006-01-02T15:04") + "Z (" +
		at.In(tokyo()).Format("Mon, Jan 2, 2006, 15:04") + " GMT+9 (Asia/Tokyo)). " +
		"To search it from then, give search_threads the query after:" + strconv.FormatInt(at.Unix(), 10) +
		"; Gmail's search takes a Unix time there."
}

// gmail is a model call of a Gmail tool.
func (d *diary) gmail(tool, input string) fakeapi.ToolUse {
	d.calls++
	return fakeapi.ToolUse{ID: fmt.Sprintf("toolu_g%d", d.calls), Name: "mcp__gmail__" + tool, Input: input}
}

// newGmailDiary is a diary of a bot with only Gmail on, signed in to a fake Google.
func newGmailDiary(t *testing.T, cfg fakegoogle.Config) *diary {
	t.Helper()
	_, env := startGoogle(t, cfg)
	d := &diary{shelf: newShelfOn(t, fakeapi.New(t), env...)}
	d.r.signInGmail(t)
	d.r.connect(t, `["gmail"]`)
	return d
}

func TestGmailBriefs(t *testing.T) {
	t.Parallel()
	mail := api.NewRoutine{Name: "Mail", Schedule: "weekdays 09:00", Prompt: "Look at my email."}

	t.Run("gmail.9 a routine of a bot with Gmail on has a Gmail line in <bookmarks>, and a clean Gmail read moves its bookmark", func(t *testing.T) {
		t.Parallel()
		d := newGmailDiary(t, fakegoogle.Config{})
		routine := d.r.newRoutine(t, mail)

		d.script(d.gmail("search_threads", `{"query":"in:inbox"}`))
		first := d.run(t, routine.ID)
		moved := lastStart(t, d.home)
		wantMarks(t, first, gmailLine(moved-_day.Milliseconds()))
		if got := markOf(t, d.home, routine.ID); got != moved {
			t.Errorf("bookmark %d after reading, want the run's start %d", got, moved)
		}

		d.script(d.gmail("list_labels", `{}`))
		wantMarks(t, d.run(t, routine.ID), gmailLine(moved))
		if got := markOf(t, d.home, routine.ID); got != moved {
			t.Errorf("bookmark %d after a run that read no email, want it kept at %d", got, moved)
		}
	})

	t.Run("gmail.10 a Gmail read that failed keeps the bookmark and the brief gets the failed-read line for Gmail", func(t *testing.T) {
		t.Parallel()

		t.Run("a failed call", func(t *testing.T) {
			t.Parallel()
			d := newGmailDiary(t, fakegoogle.Config{FailCalls: true})
			routine := d.r.newRoutine(t, mail)
			setSourceMark(t, d.home, routine.ID, "gmail", _mark)
			d.script(d.gmail("search_threads", `{"query":"in:inbox"}`), d.owner("Two PRs wait.", `[]`))
			d.run(t, routine.ID)
			wantLines(t, d.brief(t), "Two PRs wait.", _gmailFailedLine)
			if got := markOf(t, d.home, routine.ID); got != _mark.UnixMilli() {
				t.Errorf("bookmark %d, want it kept at %d", got, _mark.UnixMilli())
			}
		})

		t.Run("signed out", func(t *testing.T) {
			t.Parallel()
			d := newGmailDiary(t, fakegoogle.Config{})
			routine := d.r.newRoutine(t, mail)
			setSourceMark(t, d.home, routine.ID, "gmail", _mark)
			if res := request(t, d.r.client, http.MethodDelete, d.r.url+"/api/connections/gmail", ""); res.StatusCode != http.StatusNoContent {
				t.Fatalf("DELETE: %d", res.StatusCode)
			}
			d.quiet()
			d.run(t, routine.ID)
			wantLines(t, d.brief(t), "", _gmailFailedLine)
			if got := markOf(t, d.home, routine.ID); got != _mark.UnixMilli() {
				t.Errorf("bookmark %d, want it kept at %d", got, _mark.UnixMilli())
			}
		})
	})

	t.Run("gmail.10 a thread that isn't there is an answer, not a failed read: the bookmark moves", func(t *testing.T) {
		t.Parallel()
		d := newGmailDiary(t, fakegoogle.Config{})
		routine := d.r.newRoutine(t, mail)
		setSourceMark(t, d.home, routine.ID, "gmail", _mark)
		d.script(d.gmail("get_thread", `{"threadId":"deleted"}`))
		d.run(t, routine.ID)
		d.noBrief(t)
		if got, want := markOf(t, d.home, routine.ID), lastStart(t, d.home); got != want {
			t.Errorf("bookmark %d, want the run's start %d", got, want)
		}
	})

	t.Run("gmail.11 a brief's item from an email is kept in the ledger with a gmail: id and listed in the next run's <ledger>", func(t *testing.T) {
		t.Parallel()
		d := newGmailDiary(t, fakegoogle.Config{})
		routine := d.r.newRoutine(t, mail)
		const id, summary = "gmail:18f3a1", "Maya at Orbit asks for a call on Thursday"

		d.script(d.gmail("search_threads", `{"query":"orbit"}`),
			d.owner("Maya at Orbit wrote.", `[{"id":"`+id+`","summary":"`+summary+`","status":"open"}]`))
		d.run(t, routine.ID)
		if got, want := column(t, d.home, "SELECT id || '|' || summary || '|' || status FROM ledger"),
			[]string{id + "|" + summary + "|open"}; !slices.Equal(got, want) {
			t.Fatalf("ledger %q, want %q", got, want)
		}

		d.quiet()
		text := d.run(t, routine.ID)
		date := time.UnixMilli(number(t, d.home, "SELECT first_reported FROM ledger WHERE id = ?", id)).
			In(tokyo()).Format(time.DateOnly)
		want := "\n<ledger>\nOpen items earlier runs reported:\n- " + id + ": first reported " + date +
			", last reported " + date + ": " + summary + "\n</ledger>"
		if !strings.Contains(text, want) {
			t.Errorf("the next run's first message %q lacks %q", text, want)
		}
	})
}

func TestGmailPages(t *testing.T) {
	t.Parallel()
	mail := api.NewRoutine{Name: "Mail", Schedule: "weekdays 09:00", Prompt: "Look at my email."}
	const search = `{"query":"in:inbox"}`

	t.Run("gmail.13 a Gmail search whose result offers a next page the run never follows is a half read: the bookmark stays and the brief says Gmail had more", func(t *testing.T) {
		t.Parallel()

		t.Run("not followed", func(t *testing.T) {
			t.Parallel()
			d := newGmailDiary(t, fakegoogle.Config{NextPage: true})
			routine := d.r.newRoutine(t, mail)
			setSourceMark(t, d.home, routine.ID, "gmail", _mark)
			d.script(d.gmail("search_threads", search), d.owner("Two threads.", `[]`))
			d.run(t, routine.ID)
			wantLines(t, d.brief(t), "Two threads.",
				"Gmail had more than I read this time; the next brief picks up the rest.")
			if got := markOf(t, d.home, routine.ID); got != _mark.UnixMilli() {
				t.Errorf("bookmark %d, want it kept at %d", got, _mark.UnixMilli())
			}
		})

		t.Run("followed", func(t *testing.T) {
			t.Parallel()
			d := newGmailDiary(t, fakegoogle.Config{NextPage: true})
			routine := d.r.newRoutine(t, mail)
			setSourceMark(t, d.home, routine.ID, "gmail", _mark)
			d.script(d.gmail("search_threads", search),
				d.gmail("search_threads", `{"query":"in:inbox","pageToken":"page-2"}`))
			d.run(t, routine.ID)
			d.noBrief(t)
			if got, want := markOf(t, d.home, routine.ID), lastStart(t, d.home); got != want {
				t.Errorf("bookmark %d, want the run's start %d", got, want)
			}
		})

		t.Run("a drafts page isn't a read", func(t *testing.T) {
			t.Parallel()
			d := newGmailDiary(t, fakegoogle.Config{NextPage: true})
			routine := d.r.newRoutine(t, mail)
			setSourceMark(t, d.home, routine.ID, "gmail", _mark)
			d.script(d.gmail("search_threads", `{"query":"in:inbox","pageToken":"page-2"}`),
				d.gmail("list_drafts", `{}`))
			d.run(t, routine.ID)
			d.noBrief(t)
			if got, want := markOf(t, d.home, routine.ID), lastStart(t, d.home); got != want {
				t.Errorf("bookmark %d, want the run's start %d", got, want)
			}
		})
	})
}
