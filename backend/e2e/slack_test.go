package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/connections"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
)

const _signIn = "Slack isn't signed in: sign in under Settings › Connections."

func slackTools(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return !strings.HasPrefix(n, "mcp__slack__")
	})
}

func TestSlack(t *testing.T) {
	t.Parallel()

	t.Run("slack.1 a bot with Slack on reads channels and threads through Slack's server, and one without has no Slack tools", func(t *testing.T) {
		t.Parallel()
		seed := fakeslack.Default(t)
		root := seed.Channels["C_ENG"].TS(1) // "p99 on /charge went from 180ms to 900ms"
		fake := fakeapi.New(t)
		slack := newSlack(t, fake, fakeslack.Config{Slack: seed})
		r := start(t, t.TempDir(), fake)
		talk := newTalk(t, r, fake)

		talk.say(t) // Slack is off
		if got := slackTools(offered(t, fake.Requests()[0])); len(got) != 0 {
			t.Fatalf("a bot without Slack has %v", got)
		}
		if got := r.connections(t); !slices.Equal(got, []api.Connection{{Name: "slack", Status: "connected", Login: fakeslack.Team}, {Name: "github", Status: "missing"}}) {
			t.Fatalf("connections %+v", got)
		}

		r.connect(t, `["slack"]`)
		got := talk.say(t,
			slackCall("read_channel", `{"channel_id":"eng"}`),
			slackCall("read_thread", fmt.Sprintf(`{"channel_id":"eng","message_ts":%q}`, root)),
		)
		tools := slackTools(deferred(t, fake.Requests()[1]))
		for _, want := range []string{"mcp__slack__slack_read_channel", "mcp__slack__slack_read_thread"} {
			if !slices.Contains(tools, want) {
				t.Errorf("tools %v lack %s", tools, want)
			}
		}
		if !strings.Contains(got[0], `Message from Priya Shah <priya.shah@example.com> (U_PRIYA) at `) ||
			!strings.Contains(got[0], `\n> @Bhanu can you review the retry-loop fix PR by Thursday?`) ||
			!strings.Contains(got[0], `\n> Lunch order for Friday team lunch`) {
			t.Errorf("channel read: %s", got[0])
		}
		if !strings.Contains(got[1], `THREAD PARENT MESSAGE`) || !strings.Contains(got[1], `Message TS: `+root) ||
			!strings.Contains(got[1], `\n> p99 on /charge went from 180ms to 900ms`) ||
			!strings.Contains(got[1], `THREAD REPLIES (1 total)`) ||
			!strings.Contains(got[1], `\n> Rolled back to 4.1.`) || strings.Contains(got[1], "Lunch order") {
			t.Errorf("thread read: %s", got[1])
		}
		calls := slack.Calls()
		if len(calls) != 2 || calls[0].Tool != "slack_read_channel" || calls[1].Tool != "slack_read_thread" {
			t.Errorf("calls %+v", calls)
		}
	})

	t.Run("slack.2 Slack's own writes are hidden, and a Slack tool outside the allowed reads is denied", func(t *testing.T) {
		t.Parallel()
		r, fake, slack := startSlack(t, fakeslack.Config{})
		talk := newTalk(t, r, fake)

		var calls []call
		for _, w := range fakeslack.Writes {
			calls = append(calls, slackCall(w, `{"channel_id":"C_ENG","message":"hi"}`))
		}
		calls = append(calls, slackCall("pin_message", `{"channel_id":"C_ENG","timestamp":"1"}`))
		got := talk.say(t, calls...)
		tools := slackTools(offered(t, fake.Requests()[0]))
		for _, w := range fakeslack.Writes {
			if slices.Contains(tools, "mcp__slack__slack_"+w) {
				t.Errorf("the model can see %s in %v", w, tools)
			}
		}
		if !slices.Contains(tools, "mcp__slack__slack_read_channel") ||
			!slices.Contains(tools, "mcp__slack__slack_pin_message") {
			t.Fatalf("the reads and the tool outside the list should be listed, got %v", tools)
		}
		for i, w := range fakeslack.Writes {
			if !strings.Contains(got[i], "No such tool") {
				t.Errorf("the hidden write %s: %q", w, got[i])
			}
		}
		if last := got[len(got)-1]; last != "Slack is read-only in this test." {
			t.Errorf("a tool outside the reads: %q", last)
		}
		if calls := slack.Calls(); len(calls) != 0 {
			t.Errorf("Slack was called: %+v", calls)
		}
	})

	t.Run("slack.3 each Slack read shows its status sentence, with the channel's name once a result has named it", func(t *testing.T) {
		t.Parallel()
		search := slackCall("search_channels", `{"query":"eng"}`)
		for _, c := range []struct {
			name  string
			calls []call // the last one's sentence is checked
			want  string
		}{
			{"channel seen in a search", []call{search, slackCall("read_channel", `{"channel_id":"C_ENG"}`)}, "Checking #eng…"},
			{"channel not seen", []call{slackCall("read_channel", `{"channel_id":"C_ENG"}`)}, "Checking a channel…"},
			{"channel by name", []call{slackCall("read_channel", `{"channel_id":"#eng"}`)}, "Checking #eng…"},
			{"thread, channel seen in a read", []call{
				slackCall("read_channel", `{"channel_id":"C_ENG"}`),
				slackCall("read_thread", `{"channel_id":"C_ENG","message_ts":"1764000000.000100"}`),
			}, "Reading the thread in #eng…"},
			{"search", []call{slackCall("search_public", `{"query":"retry"}`)}, `Searching Slack for "retry"…`},
			{"channels", []call{search}, "Looking at your channels…"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				r, fake, _ := startSlack(t, fakeslack.Config{})
				release := make(chan struct{})
				for i, tc := range c.calls {
					fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", i), Name: tc.name, Input: tc.input}})
				}
				fake.Queue(fakeapi.Reply{Text: "Done.", Pause: release})
				feed := r.watch(t)
				r.send(t, "m1", "go")
				answering(t, fake, len(c.calls)+1)
				feed.until(t, "the status "+c.want, func(s api.Snapshot) bool {
					return s.Running != nil && s.Running.Status == c.want
				})
				close(release)
				feed.until(t, "the run commits", committed(2))
			})
		}
	})

	t.Run("slack.4 a long channel reads to the end through the connector's cursor pages", func(t *testing.T) {
		t.Parallel()
		var msgs []fakeslack.Message
		for i := range 120 {
			msgs = append(msgs, fakeslack.Message{
				TS: fmt.Sprintf("2026-12-01T%02d:%02d", 8+i/60, i%60), User: "U",
				Text: fmt.Sprintf("message %03d", i),
			})
		}
		r, fake, _ := startSlack(t, fakeslack.Config{Slack: fakeslack.Slack{
			Users:    map[string]string{"U": "Una"},
			Channels: map[string]fakeslack.Channel{"C_BIG": {Name: "big", Messages: msgs}},
		}})
		talk := newTalk(t, r, fake)

		var read []string // the text of each message, across the pages, newest first
		cursor, pages := "", 0
		for {
			pages++
			input := `{"channel_id":"C_BIG"}`
			if cursor != "" {
				input = fmt.Sprintf(`{"channel_id":"C_BIG","cursor":%q}`, cursor)
			}
			var page struct {
				Messages       string `json:"messages"`
				PaginationInfo string `json:"pagination_info"`
			}
			if err := json.Unmarshal([]byte(unwrap(talk.say(t, slackCall("read_channel", input))[0])), &page); err != nil {
				t.Fatalf("page %d: %v", pages, err)
			}
			for _, l := range strings.Split(page.Messages, "\n") {
				if text, ok := strings.CutPrefix(l, "> "); ok {
					read = append(read, text)
				}
			}
			next := regexp.MustCompile("cursor: `([^`]+)`").FindStringSubmatch(page.PaginationInfo)
			if next == nil {
				break
			}
			if pages > 5 {
				t.Fatal("more pages than the messages need")
			}
			cursor = next[1]
		}
		if pages != 2 || len(read) != 120 {
			t.Fatalf("%d pages with %d messages, want 2 pages and 120 messages", pages, len(read))
		}
		for i, text := range read {
			if want := fmt.Sprintf("message %03d", 119-i); text != want {
				t.Fatalf("message %d is %q, want %q: a message was skipped or repeated", i, text, want)
			}
		}
	})

	t.Run("slack.5 a bot that isn't signed in to Slack is told so and its replies have no line, and once the sign-in works and is lost the next reply has the sign-in line, once", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		slack := fakeslack.New(t, fakeslack.Config{})
		r := start(t, t.TempDir(), fake, slack.Env()...)
		r.connect(t, `["slack"]`)
		talk := newTalk(t, r, fake)
		reply := func(what string) string {
			talk.say(t)
			snap := talk.feed.until(t, what, committed(talk.base+2*talk.n))
			return snap.Messages[len(snap.Messages)-1].Text
		}

		got := r.connections(t)
		got[0] = unlinked(t, got[0])
		if !slices.Equal(got, []api.Connection{{Name: "slack", Status: "missing"}, {Name: "github", Status: "missing"}}) {
			t.Fatalf("connections %+v", got)
		}
		if got := reply("the reply"); got != "Done." {
			t.Errorf("reply %q, want no sign-in line, as <known> says it", got)
		}
		out := "\n- Slack: signed out; sign in under Settings › Connections\n"
		if first := userTexts(t, fake.Requests()[0])[0]; !strings.Contains(first, out) {
			t.Errorf("the first message:\n%s\nwant it to hold %q", first, out)
		}
		if tools := slackTools(offered(t, fake.Requests()[0])); len(tools) != 0 {
			t.Errorf("a bot with no sign-in has tools %v", tools)
		}

		// The owner signs in: a resumed session would keep its tool list without Slack, so the next
		// run starts a new one.
		r.signInSlack(t)
		if got := reply("the second reply"); got != "Done." {
			t.Errorf("reply %q after signing in", got)
		}
		reqs := fake.Requests()
		last := reqs[len(reqs)-1]
		newSession(t, userTexts(t, last), "go")
		if tools := slackTools(deferred(t, last)); !slices.Contains(tools, "mcp__slack__slack_read_channel") {
			t.Errorf("after signing in the tools are %v, want Slack's reads", tools)
		}
		if first := userTexts(t, last)[0]; strings.Contains(first, "- Slack:") {
			t.Errorf("after signing in the first message still names Slack:\n%s", first)
		}

		slack.Revoke()
		if got := reply("the third reply"); got != "Done.\n\n"+_signIn {
			t.Errorf("reply %q after the sign-in was revoked", got)
		}
		if got := reply("the fourth reply"); got != "Done." {
			t.Errorf("reply %q, want the sign-in line once", got)
		}
	})

	t.Run("slack.11 a chat run whose Slack failed at start-up says so in its reply and reefd.log, and the next run starts a new session", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		slack := newSlack(t, fake, fakeslack.Config{})
		r := start(t, t.TempDir(), fake)
		r.connect(t, `["slack"]`)
		slack.Stop() // the run gets the server and it fails to connect
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "one", fakeapi.Reply{Text: "1."}), "one")
		snap := c.feed.until(t, "the reply", committed(c.msgs))
		if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "1.\n\nCouldn't reach Slack: this reply has nothing from it." {
			t.Errorf("reply %q", reply)
		}
		logged, err := os.ReadFile(filepath.Join(r.home, "logs", "reefd.log"))
		if want := fmt.Sprintf(`msg="run has no Slack" bot=%d`, r.bot); err != nil || !strings.Contains(string(logged), want) {
			t.Errorf("reefd.log %q, %v, want it to contain %q", logged, err, want)
		}
		// A Slack that gives no answer says nothing of the token, so the sign-in stays.
		if rec, err := connections.ReadSlack(r.home); err != nil || rec.AccessToken != "xoxe.xoxp-1" {
			t.Errorf("the record is %+v, %v, want the sign-in kept", rec, err)
		}
		newSession(t, c.ask(t, "two", fakeapi.Reply{Text: "2."}), "two")
	})

	t.Run("slack.12 with Slack on and not signed in, a chat run is told so and reefd.log says it, and a bot in setup gets the sign-in line", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		r.connect(t, `["slack"]`)
		c := newChat(t, r, fake)

		told := "\n- Slack: signed out; sign in under Settings › Connections\n"
		if first := c.ask(t, "one", fakeapi.Reply{Text: "1."})[0]; !strings.Contains(first, told) {
			t.Errorf("the first message:\n%s\nwant it to hold %q", first, told)
		}
		snap := c.feed.until(t, "the reply", committed(c.msgs))
		if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "1." {
			t.Errorf("reply %q, want no line, as <known> says it", reply)
		}
		logged, err := os.ReadFile(filepath.Join(r.home, "logs", "reefd.log"))
		if want := fmt.Sprintf(`msg="run has no Slack" bot=%d down=false`, r.bot); err != nil || !strings.Contains(string(logged), want) {
			t.Errorf("reefd.log %q, %v, want it to contain %q", logged, err, want)
		}

		if res := r.patch(t, r.bot, `{"persona":""}`); res.StatusCode != http.StatusOK {
			t.Fatalf("persona: %d", res.StatusCode)
		}
		c.ask(t, "two", fakeapi.Reply{Text: "2."})
		snap = c.feed.until(t, "the second reply", committed(c.msgs))
		if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "2.\n\n"+_signIn {
			t.Errorf("reply %q in setup", reply)
		}
	})

	t.Run("slack.17 Connect signs the owner in to Slack in the browser, and the token is kept under an entry named for the home", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		slack := fakeslack.New(t, fakeslack.Config{})
		r := start(t, home, fake, slack.Env()...)

		from := time.Now()
		started := r.signInSlack(t)
		if started.Status != api.ConnectionSigningIn || !strings.HasPrefix(started.URL, slack.URL()+"/oauth/v2_user/authorize?") {
			t.Fatalf("the sign-in started as %+v", started)
		}
		equal(t, "what was opened", readFile(t, filepath.Join(r.bin, "opened")), started.URL+"\n")
		reqs := slack.Requests()
		if len(reqs) != 3 || reqs[0].Path != "/oauth/v2_user/authorize" || reqs[1].Path != "/api/oauth.v2.user.access" ||
			reqs[2].Path != "/api/auth.test" {
			t.Fatalf("Slack got %+v", reqs)
		}
		asked := reqs[0].Form
		equal(t, "client_id", asked.Get("client_id"), _clientID)
		equal(t, "redirect_uri", asked.Get("redirect_uri"), "http://localhost:"+r.url[strings.LastIndex(r.url, ":")+1:]+"/oauth/slack")
		equal(t, "response_type", asked.Get("response_type"), "code")
		equal(t, "code_challenge_method", asked.Get("code_challenge_method"), "S256")
		equal(t, "scope", asked.Get("scope"), "search:read.public search:read.private search:read.mpim search:read.im "+
			"search:read.files search:read.users channels:history groups:history mpim:history im:history "+
			"channels:read groups:read mpim:read im:read users:read users:read.email "+
			"files:read canvases:read lists:read reactions:read emoji:read chat:write")
		equal(t, "grant_type", reqs[1].Form.Get("grant_type"), "authorization_code")
		if reqs[1].Form.Has("client_secret") {
			t.Error("the token request has a client secret")
		}
		if got := r.connections(t); !slices.Equal(got, []api.Connection{{Name: "slack", Status: "connected", Login: fakeslack.Team}, {Name: "github", Status: "missing"}}) {
			t.Errorf("connections %+v", got)
		}
		rec, err := connections.ReadSlack(home)
		if err != nil || rec.ClientID != _clientID || rec.AccessToken != "xoxe.xoxp-1" || rec.RefreshToken != "xoxe-1-1" ||
			rec.Team != fakeslack.Team || rec.User != "U_BHANU" {
			t.Fatalf("the record for %s is %+v, %v", home, rec, err)
		}
		if life := rec.ExpiresAt.Sub(from); life < 12*time.Hour-time.Minute || life > 12*time.Hour+time.Minute {
			t.Errorf("the token lives %s, want Slack's 12 h", life)
		}
		if runtime.GOOS == "darwin" {
			if err := exec.Command("security", "find-generic-password", "-s", "Reef", "-a", "slack:"+home).Run(); err != nil {
				t.Errorf("no keychain entry Reef, slack:%s: %v", home, err)
			}
		}
	})

	t.Run("slack.18 a wrong or reused state is refused and leaves the open sign-in alone, and a refusal shows on the row", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		slack := fakeslack.New(t, fakeslack.Config{})
		r := start(t, t.TempDir(), fake, slack.Env()...)
		const refused = "Slack isn't connected. Start again in Reef, under Settings › Connections.\n"

		// back starts a sign-in and gives the address Slack's page sends the browser back to.
		back := func(r *reefd) *url.URL {
			var started api.Connection
			decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/slack/sign-in",
				`{"clientId":"`+_clientID+`"}`), &started)
			res := request(t, noRedirect(nil), http.MethodGet, started.URL, "")
			to, err := res.Location()
			if err != nil {
				t.Fatal(err)
			}
			return to
		}
		// follow opens it as the browser does, with no cookie.
		follow := func(to string) (int, string) {
			res := request(t, &http.Client{}, http.MethodGet, to, "")
			body, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(body)
		}

		to := back(r)
		rebound, err := http.NewRequestWithContext(t.Context(), http.MethodGet, to.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		rebound.Host = "attacker.example"
		res, err := http.DefaultClient.Do(rebound)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("the return with another Host: %d, want 403", res.StatusCode)
		}
		wrong := *to
		q := wrong.Query()
		q.Set("state", "another")
		wrong.RawQuery = q.Encode()
		if status, body := follow(wrong.String()); status != http.StatusBadRequest || body != refused {
			t.Errorf("a wrong state: %d %q", status, body)
		}
		if got := r.connections(t)[0]; got.Status != api.ConnectionSigningIn || got.Error != "" {
			t.Errorf("after a wrong state Slack is %+v, want the sign-in still open", got)
		}
		if status, body := follow(to.String()); status != http.StatusOK || body != "Slack is connected. You can close this tab.\n" {
			t.Errorf("the sign-in: %d %q", status, body)
		}
		if status, body := follow(to.String()); status != http.StatusBadRequest || body != refused {
			t.Errorf("the same state again: %d %q", status, body)
		}
		if got := r.connections(t)[0]; got != (api.Connection{Name: "slack", Status: "connected", Login: fakeslack.Team}) {
			t.Errorf("after a reused state Slack is %+v", got)
		}

		deny := fakeslack.New(t, fakeslack.Config{Deny: true})
		r = start(t, t.TempDir(), fake, deny.Env()...)
		if status, body := follow(back(r).String()); status != http.StatusBadRequest || body != refused {
			t.Errorf("a refusal at Slack: %d %q", status, body)
		}
		want := api.Connection{Name: "slack", Status: "missing", Error: "Slack didn't allow the sign-in."}
		if got := unlinked(t, r.connections(t)[0]); got != want {
			t.Errorf("after a refusal Slack is %+v, want %+v", got, want)
		}
	})

	t.Run("slack.19 a token with under an hour left is refreshed before the run, which reads with the new one", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		slack := newSlack(t, fake, fakeslack.Config{SignInLife: 30 * time.Minute})
		r := start(t, home, fake)
		r.connect(t, `["slack"]`)
		talk := newTalk(t, r, fake)

		talk.say(t, slackCall("read_channel", `{"channel_id":"eng"}`))
		if rec, err := connections.ReadSlack(home); err != nil || rec.AccessToken != "xoxe.xoxp-2" ||
			rec.RefreshToken != "xoxe-1-2" || rec.Team != fakeslack.Team || rec.User != "U_BHANU" {
			t.Errorf("the record is %+v, %v, want the refreshed pair", rec, err)
		}
		if calls := slack.Calls(); len(calls) != 1 {
			t.Errorf("calls %+v, want the read", calls)
		}
	})

	t.Run("slack.19 a rejected refresh runs without Slack, and the reply gets the sign-in line, once", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		newSlack(t, fake, fakeslack.Config{SignInLife: 30 * time.Minute, BadRefresh: true})
		r := start(t, t.TempDir(), fake)
		r.connect(t, `["slack"]`)
		talk := newTalk(t, r, fake)

		for i, want := range []string{"Done.\n\n" + _signIn, "Done."} {
			talk.say(t)
			snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != want {
				t.Errorf("reply %d is %q, want %q", i+1, reply, want)
			}
		}
		if tools := slackTools(offered(t, fake.Requests()[0])); len(tools) != 0 {
			t.Errorf("the run has tools %v", tools)
		}
		if got := r.connections(t)[0]; got != (api.Connection{Name: "slack", Status: "needs-auth", Login: fakeslack.Team}) {
			t.Errorf("Slack is %+v", got)
		}
	})

	t.Run("slack.19 a routine whose Slack token was revoked drops the sign-in, and the next chat reply has the line", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		slack := newSlack(t, fake, fakeslack.Config{})
		r := start(t, t.TempDir(), fake)
		r.connect(t, `["slack"]`)
		talk := newTalk(t, r, fake)
		routine := r.newRoutine(t, api.NewRoutine{Name: "Standup", Schedule: "weekdays 09:00", Prompt: "Summarise Slack."})
		slack.Revoke()

		fake.Queue(fakeapi.Reply{Text: "Nothing."})
		r.runNow(t, routine.ID)
		timerRunsEnded(t, r.home, fake, 1)
		if got := r.connections(t)[0].Status; got != "needs-auth" {
			t.Fatalf("Slack is %s after the routine, want needs-auth", got)
		}
		talk.say(t)
		snap := talk.feed.until(t, "the reply", func(s api.Snapshot) bool {
			return len(s.Messages) > 0 && strings.HasPrefix(s.Messages[len(s.Messages)-1].Text, "Done.")
		})
		if got := snap.Messages[len(snap.Messages)-1].Text; got != "Done.\n\n"+_signIn {
			t.Errorf("reply %q, want the sign-in line", got)
		}
	})

	t.Run("slack.20 sign out deletes the token and the bots keep their switch", func(t *testing.T) {
		t.Parallel()
		r, _, _ := startSlack(t, fakeslack.Config{})

		if res := request(t, r.client, http.MethodDelete, r.url+"/api/connections/slack", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("sign out: %d", res.StatusCode)
		}
		if rec, err := connections.ReadSlack(r.home); err != nil || rec != (connections.SlackRecord{}) {
			t.Errorf("the record is %+v, %v, want none", rec, err)
		}
		if got := unlinked(t, r.connections(t)[0]); got != (api.Connection{Name: "slack", Status: "missing"}) {
			t.Errorf("Slack is %+v", got)
		}
		if got := r.bots(t)[0].Connections; !slices.Equal(got, []string{"slack"}) {
			t.Errorf("the bot's connections are %v", got)
		}
	})

	t.Run("slack.21 the Client ID is the owner's: a bad one is refused with nothing opened or logged, Sign in again and a refresh use the stored one, and the create link's app has the sign-in's scopes", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		slack := fakeslack.New(t, fakeslack.Config{SignInLife: 30 * time.Minute})
		r := start(t, home, fake, slack.Env()...)
		if runtime.GOOS == "darwin" {
			fakeslack.RecordKeychain(t, "Reef", "slack:"+home)
		}
		t.Cleanup(func() { _ = connections.DeleteSlack(home) })
		post := func(body string) *http.Response {
			return request(t, r.client, http.MethodPost, r.url+"/api/connections/slack/sign-in", body)
		}

		link := r.connections(t)[0].URL
		const secret = "0123456789abcdef0123456789abcdef"
		for body, want := range map[string]string{
			"":                                      "Paste your Slack app's Client ID first.",
			`{}`:                                    "Paste your Slack app's Client ID first.",
			`{"clientId":"  "}`:                     "Paste your Slack app's Client ID first.",
			`{"clientId":"` + secret + `"}`:         "That isn't a Slack Client ID. It looks like 1234567890.1234567890.",
			`{"clientId":"1111111111.2222222222x"}`: "That isn't a Slack Client ID. It looks like 1234567890.1234567890.",
		} {
			res := post(body)
			var refused api.Error
			if err := json.NewDecoder(res.Body).Decode(&refused); err != nil || res.StatusCode != http.StatusBadRequest {
				t.Fatalf("%q: %d, %v", body, res.StatusCode, err)
			}
			equal(t, body, refused.Error, want)
		}
		if _, err := os.Stat(filepath.Join(r.bin, "opened")); !os.IsNotExist(err) {
			t.Errorf("a refused sign-in opened a page: %v", err)
		}
		if got := r.connections(t)[0].Status; got != api.ConnectionMissing || len(slack.Requests()) != 0 {
			t.Errorf("after the refusals Slack is %s and got %+v", got, slack.Requests())
		}
		if logged := readFile(t, filepath.Join(r.home, "logs", "reefd.log")); strings.Contains(logged, secret) {
			t.Errorf("reefd.log holds what was pasted:\n%s", logged)
		}

		// What the create link fills in Slack's new app page with.
		page, err := url.Parse(link)
		if err != nil || page.Scheme+"://"+page.Host+page.Path != "https://api.slack.com/apps" || page.Query().Get("new_app") != "1" {
			t.Fatalf("the create link is %q, %v", link, err)
		}
		var manifest, wanted map[string]any
		if err := json.Unmarshal([]byte(page.Query().Get("manifest_json")), &manifest); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(`{
			"display_information": {"name": "Reef", "description": "Lets Reef on your Mac read Slack and send what you approve"},
			"oauth_config": {
				"redirect_urls": ["http://localhost"],
				"scopes": {"user": ["search:read.public", "search:read.private", "search:read.mpim", "search:read.im",
					"search:read.files", "search:read.users", "channels:history", "groups:history", "mpim:history",
					"im:history", "channels:read", "groups:read", "mpim:read", "im:read", "users:read",
					"users:read.email", "files:read", "canvases:read", "lists:read", "reactions:read", "emoji:read",
					"chat:write"]},
				"pkce_enabled": true
			},
			"settings": {"org_deploy_enabled": false, "socket_mode_enabled": false, "token_rotation_enabled": true,
				"is_mcp_enabled": true}
		}`), &wanted); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(manifest, wanted) {
			t.Errorf("the manifest is %v, want %v", manifest, wanted)
		}

		const own = "3333333333.4444444444"
		var started api.Connection
		decode(t, post(`{"clientId":" `+own+` "}`), &started)
		request(t, &http.Client{}, http.MethodGet, started.URL, "")
		asked := slack.Requests()[0].Form
		var app struct {
			OAuth struct {
				Scopes struct {
					User []string `json:"user"`
				} `json:"scopes"`
			} `json:"oauth_config"`
		}
		if err := json.Unmarshal([]byte(page.Query().Get("manifest_json")), &app); err != nil {
			t.Fatal(err)
		}
		equal(t, "the manifest's scopes", strings.Join(app.OAuth.Scopes.User, " "), asked.Get("scope"))

		r.connect(t, `["slack"]`)
		newTalk(t, r, fake).say(t) // the token is due: the run refreshes it first
		decode(t, post(""), &started)

		var ids []string
		for _, req := range slack.Requests() {
			if id := req.Form.Get("client_id"); id != "" {
				ids = append(ids, req.Form.Get("grant_type")+" "+id)
			}
		}
		// The authorize page, the code's exchange, the refresh.
		if want := []string{" " + own, "authorization_code " + own, "refresh_token " + own}; !slices.Equal(ids, want) {
			t.Errorf("Slack got the Client IDs %q, want %q", ids, want)
		}
		if page, err := url.Parse(started.URL); err != nil || page.Query().Get("client_id") != own {
			t.Errorf("Sign in again opens %q, %v, want the stored Client ID", started.URL, err)
		}
		if rec, err := connections.ReadSlack(home); err != nil || rec.ClientID != own || rec.AccessToken != "xoxe.xoxp-2" {
			t.Errorf("the record is %+v, %v, want the refreshed token and the Client ID kept", rec, err)
		}
	})

	t.Run("slack.13 a chat run with Slack and GitHub on has their tools deferred behind ToolSearch and all of Reef's loaded", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		newSlack(t, fake, fakeslack.Config{})
		_, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)
		r.connect(t, `["slack","github","github:code"]`)

		talk.say(t)
		req := fake.Requests()[0]
		loaded := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return n == "DeferredToolPlaceholder" })
		slices.Sort(loaded)
		wantLoaded := []string{
			"Edit", "Glob", "Read", "ToolSearch", "Write",
			"mcp__memory__edit_memory", "mcp__memory__read_memory", "mcp__memory__remember",
			"mcp__progress__drop_progress", "mcp__progress__read_progress", "mcp__progress__save_progress",
			"mcp__routines__set_routine", "mcp__send__send_message", "mcp__setup__set_persona",
			"mcp__skills__read_skill", "mcp__skills__set_skill",
			"mcp__timers__cancel_followup", "mcp__timers__list_timers", "mcp__timers__schedule_followup",
		}
		if !slices.Equal(loaded, wantLoaded) {
			t.Errorf("the tools in the request are %v, want %v", loaded, wantLoaded)
		}
		later := slices.Sorted(slices.Values(deferred(t, req)))
		wantLater := []string{
			"mcp__github__get_commit", "mcp__github__get_file_contents", "mcp__github__get_me",
			"mcp__github__list_branches", "mcp__github__list_commits", "mcp__github__search_code",
			"mcp__github__search_repositories",
			"mcp__slack__slack_pin_message", "mcp__slack__slack_read_channel", "mcp__slack__slack_read_thread",
			"mcp__slack__slack_search_channels", "mcp__slack__slack_search_public",
		}
		if !slices.Equal(later, wantLater) {
			t.Errorf("the deferred tools are %v, want %v", later, wantLater)
		}
	})

	t.Run("slack.14 the send run has Slack's send loaded and no ToolSearch", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		sent := d.r.recordEngineInput(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		d.goesOut(_shipOut)
		if _, got := d.click(t, c.ID, `{"accept":true}`); got.State != api.CardDone {
			t.Fatalf("card %+v", got)
		}

		req := d.fake.Requests()[2] // the send run's first model call
		tools := toolNames(t, req)
		if !slices.Contains(tools, "mcp__slack__slack_send_message") {
			t.Errorf("the send run's tools %v lack Slack's send", tools)
		}
		if slices.Contains(tools, "ToolSearch") || len(deferred(t, req)) != 0 {
			t.Errorf("the send run has ToolSearch or deferred tools: %v, %v", tools, deferred(t, req))
		}
		var loaded []any // alwaysLoad in the Slack server config of each run the engine got
		for _, line := range strings.Split(readFile(t, sent), "\n") {
			var msg struct {
				Params struct {
					Options struct {
						MCPServers map[string]map[string]any `json:"mcpServers"`
					} `json:"options"`
				} `json:"params"`
			}
			if json.Unmarshal([]byte(line), &msg) == nil && msg.Params.Options.MCPServers["slack"] != nil {
				loaded = append(loaded, msg.Params.Options.MCPServers["slack"]["alwaysLoad"])
			}
		}
		if !slices.Equal(loaded, []any{nil, true}) {
			t.Errorf("alwaysLoad in the Slack config of the chat run and the send run is %v, want [<nil> true]", loaded)
		}
	})

	t.Run("slack.16 a Slack tool on neither list has no schema in the request and is denied at the gate", func(t *testing.T) {
		t.Parallel()
		r, fake, slack := startSlack(t, fakeslack.Config{})
		talk := newTalk(t, r, fake)

		got := talk.say(t, slackCall("pin_message", `{"channel_id":"C_ENG","timestamp":"1"}`))
		if tools := slackTools(toolNames(t, fake.Requests()[0])); len(tools) != 0 {
			t.Errorf("the request has Slack's tools %v, want none loaded", tools)
		}
		if len(got) != 1 || got[0] != "Slack is read-only in this test." {
			t.Errorf("the call of slack_pin_message got %q", got)
		}
		if calls := slack.Calls(); len(calls) != 0 {
			t.Errorf("Slack was called: %+v", calls)
		}
	})

	t.Run("slack.6 turning Slack on or off starts a new session on the next run", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		newSlack(t, fake, fakeslack.Config{})
		r := start(t, t.TempDir(), fake)
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "one", fakeapi.Reply{Text: "1."}), "one")
		resumed(t, c.ask(t, "two", fakeapi.Reply{Text: "2."}), 2, "two")
		r.connect(t, `["slack"]`)
		newSession(t, c.ask(t, "three", fakeapi.Reply{Text: "3."}), "three")
		resumed(t, c.ask(t, "four", fakeapi.Reply{Text: "4."}), 2, "four")
		r.connect(t, `[]`)
		newSession(t, c.ask(t, "five", fakeapi.Reply{Text: "5."}), "five")
	})

	t.Run("slack.7 after a session reads Slack, set_persona during setup is a card, also in a later resumed run", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		newSlack(t, fake, fakeslack.Config{})
		r := start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		r.connect(t, `["slack"]`)
		c := newTalk(t, r, fake)
		held := `{"status":"pending_approval","action":"persona","visible_to_owner":true,"read":["slack"]}`
		states := func() []string {
			var out []string
			for _, card := range c.feed.until(t, "the chat", first).Cards {
				out = append(out, card.Kind+" "+card.State)
			}
			return out
		}

		got := c.say(t, slackCall("read_channel", `{"channel_id":"eng"}`),
			call{_setPersona, `{"text":"You watch #eng for Sam."}`})
		equal(t, "after the read", got[1], held)
		equal(t, "persona", persona(t, r), "")
		if got := states(); !slices.Equal(got, []string{"persona pending"}) {
			t.Errorf("cards %v", got)
		}

		// The next run reads nothing, but it resumes the session that did.
		got = c.say(t, call{_setPersona, `{"text":"You watch #eng and #ops for Sam."}`})
		// The pending persona card is in <known>, so the run is sent it again, in the same session.
		reqs := fake.Requests()
		if texts := userTexts(t, reqs[len(reqs)-1]); len(texts) != 2 || !strings.HasSuffix(texts[1], "\n</known>\n\ngo") ||
			!strings.Contains(texts[1], `change the persona to "You watch #eng for Sam."`) {
			t.Errorf("want the session's second message to send <known> again with the pending persona card and end with %q, got %d messages: %q", "go", len(texts), texts)
		}
		equal(t, "in the resumed run", got[0], held)
		equal(t, "persona", persona(t, r), "")
		if got := states(); !slices.Equal(got, []string{"persona replaced", "persona pending"}) {
			t.Errorf("cards %v", got)
		}

		// A new session has read nothing itself; its recent chat came of a run that did.
		ageLastRun(t, home, 2*time.Hour)
		got = c.say(t, call{_setPersona, `{"text":"You watch #eng closely."}`})
		equal(t, "in a new session", got[0],
			`{"status":"pending_approval","action":"persona","visible_to_owner":true,"read":["chat"]}`)
		equal(t, "persona", persona(t, r), "")
		if got := states(); !slices.Equal(got, []string{"persona replaced", "persona replaced", "persona pending"}) {
			t.Errorf("cards %v", got)
		}
	})

	t.Run("slack.10 a run learns the workspace's link base from a Slack result with a link and lists it in <known>", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		newSlack(t, fake, fakeslack.Config{Slack: fakeslack.Default(t)})
		r := start(t, home, fake)
		r.connect(t, `["slack"]`)
		c := newTalk(t, r, fake)
		none := unusable("", _gitHubOut+_codingOff+_webOff) + "\nSlack links: none known yet; give the channel and the time instead of a link.\n</known>"
		known := unusable("", _gitHubOut+_codingOff+_webOff) + "\nSlack links: https://example.slack.com/archives/<channel id>/p<ts without the dot>\n</known>"

		// opening is the message that opened the session of the request at index i.
		opening := func(i int) string { return userTexts(t, fake.Requests()[i])[0] }

		got := c.say(t, slackCall("read_channel", `{"channel_id":"C_ENG"}`))
		if first := opening(0); !strings.Contains(first, none) {
			t.Errorf("first run's message:\n%s\nwant it to hold %q", first, none)
		}
		if strings.Contains(got[0], "slack.com/archives/") {
			t.Fatalf("a channel read carries a link: %s", got[0])
		}

		ageLastRun(t, home, 2*time.Hour)
		before := len(fake.Requests())
		got = c.say(t, slackCall("search_public", `{"query":"retry"}`))
		if !strings.Contains(got[0], "https://example.slack.com/archives/") {
			t.Fatalf("search result carries no link: %s", got[0])
		}
		if second := opening(before); !strings.Contains(second, none) {
			t.Errorf("second run's message:\n%s\nwant it to hold %q", second, none)
		}

		ageLastRun(t, home, 2*time.Hour)
		before = len(fake.Requests())
		c.say(t)
		if third := opening(before); !strings.Contains(third, known) || strings.Contains(third, "none known") {
			t.Errorf("third run's message:\n%s\nwant it to hold %q", third, known)
		}
	})

	t.Run("slack.8 a new bot has no connections, and Slack turns on and off", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake)
		got := func() []string { return r.bots(t)[0].Connections }

		body, _ := io.ReadAll(r.get(t, "/api/bots").Body)
		if !strings.Contains(string(body), `"connections":[]`) { // [], not null
			t.Fatalf("a new bot: %s", body)
		}
		if res := r.patch(t, r.bot, `{"connections":["slack","slack"]}`); res.StatusCode != http.StatusOK {
			t.Fatalf("turn on: %d", res.StatusCode)
		}
		if got := got(); !slices.Equal(got, []string{"slack"}) {
			t.Fatalf("after turning on, twice named: %v", got)
		}
		if res := r.patch(t, r.bot, `{"connections":["gmail"]}`); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("an unknown connection: %d, want 400", res.StatusCode)
		}
		if res := r.patch(t, r.bot, `{"name":"Renamed"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("rename: %d", res.StatusCode)
		}
		if got := got(); !slices.Equal(got, []string{"slack"}) {
			t.Fatalf("a refused change or another field changed it: %v", got)
		}
		r.connect(t, `[]`)
		if got := got(); got == nil || len(got) != 0 {
			t.Fatalf("after turning off: %#v, want []", got)
		}
		signedOut := r.connections(t)
		signedOut[0] = unlinked(t, signedOut[0])
		if !slices.Equal(signedOut, []api.Connection{{Name: "slack", Status: "missing"}, {Name: "github", Status: "missing"}}) {
			t.Fatalf("signed out: %+v", signedOut)
		}
	})
}
