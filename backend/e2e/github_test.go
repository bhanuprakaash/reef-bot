package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/connections"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
)

const _githubSignIn = "GitHub's sign-in expired: sign in again in Settings › Connections."

func githubCall(tool, input string) call { return call{"mcp__github__" + tool, input} }

func githubTools(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return !strings.HasPrefix(n, "mcp__github__")
	})
}

// githubNamed is the tools of GitHub's groups as the model sees them, sorted.
func githubNamed(tools ...string) []string {
	var names []string
	for _, tool := range tools {
		names = append(names, "mcp__github__"+tool)
	}
	slices.Sort(names)
	return names
}

const (
	_codeTools  = "get_me,search_repositories,get_file_contents,search_code,list_branches,list_commits,get_commit"
	_pullsTools = "list_pull_requests,pull_request_read,search_pull_requests"
	_allGroups  = `["github","github:ci","github:code","github:issues","github:pulls"]`
)

// mcpRequests are the requests the fake got at its MCP server.
func mcpRequests(gh *fakegithub.Server) []fakegithub.Request {
	return slices.DeleteFunc(gh.Requests(), func(r fakegithub.Request) bool {
		return r.Path != "/mcp/readonly"
	})
}

// refreshRequests are the refresh tokens the fake was asked to spend, in order.
func refreshRequests(gh *fakegithub.Server) []string {
	var tokens []string
	for _, req := range gh.Requests() {
		if req.Form.Get("grant_type") == "refresh_token" {
			tokens = append(tokens, req.Form.Get("refresh_token"))
		}
	}
	return tokens
}

// refreshHeld waits until the fake has been asked to refresh, so the refresh waits on the hold.
func refreshHeld(t *testing.T, gh *fakegithub.Server) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); len(refreshRequests(gh)) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("waited 30 s for a refresh request")
		}
	}
}

// holdRefresh is a HoldRefresh channel and the func that closes it; the test's end closes it too, so
// a failing test doesn't leave reefd waiting.
func holdRefresh(t *testing.T) (<-chan struct{}, func()) {
	t.Helper()
	hold := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(hold) }) }
	t.Cleanup(release)
	return hold, release
}

// storedToken waits until the record for home holds the access token want. A read that fails while
// reefd writes the entry is tried again.
func storedToken(t *testing.T, home, want string) {
	t.Helper()
	var rec connections.GitHubRecord
	var err error
	for deadline := time.Now().Add(15 * time.Second); rec.AccessToken != want; time.Sleep(10 * time.Millisecond) {
		if rec, err = connections.ReadGitHub(home); rec.AccessToken != want && time.Now().After(deadline) {
			t.Fatalf("waited 15 s for the record to hold %s, it holds %+v (%v)", want, rec, err)
		}
	}
}

// quickly is r's client with a limit, for a request that must answer while a refresh is held.
func (r *reefd) quickly() *http.Client {
	c := *r.client
	c.Timeout = 3 * time.Second
	return &c
}

func TestGitHub(t *testing.T) {
	t.Parallel()

	t.Run("github.1 signing in shows the device code, and the token lands in the keychain for the home", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		gh, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fakeapi.New(t), env...)

		started := r.signInGitHub(t)
		want := api.Connection{Name: "github", Status: api.ConnectionSigningIn, Code: "WDJB-MJHT",
			URL: gh.URL() + "/login/device"}
		if started != want {
			t.Fatalf("sign-in started %+v, want %+v", started, want)
		}
		if c := r.github(t); c.Status != api.ConnectionConnected || c.Login != fakegithub.Login {
			t.Errorf("after the sign-in GitHub is %+v, want connected as %s", c, fakegithub.Login)
		}
		signedInToGitHub(t, home, gh)
	})

	t.Run("github.2 Sign out deletes the token; the bots keep their switch", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		gh, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fakeapi.New(t), env...)
		if c := r.github(t); c.Status != api.ConnectionMissing {
			t.Fatalf("before signing in GitHub is %+v, want missing", c)
		}

		started := r.signInGitHub(t)
		want := api.Connection{Name: "github", Status: api.ConnectionSigningIn, Code: "WDJB-MJHT",
			URL: gh.URL() + "/login/device"}
		if started != want {
			t.Fatalf("sign-in started %+v, want %+v", started, want)
		}
		if got := readFile(t, filepath.Join(r.bin, "opened")); got != want.URL+"\n" {
			t.Errorf("open was given %q, want %q", got, want.URL)
		}
		if c := r.github(t); c.Login != fakegithub.Login {
			t.Errorf("signed in as %q, want %q", c.Login, fakegithub.Login)
		}
		r.connect(t, `["github","github:ci","github:code"]`)

		if res := request(t, r.client, http.MethodDelete, r.url+"/api/connections/github", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE: %d", res.StatusCode)
		}
		rec, err := connections.ReadGitHub(home)
		if err != nil {
			t.Fatal(err)
		}
		if rec != (connections.GitHubRecord{}) {
			t.Errorf("after signing out the record is %+v, want none", rec)
		}
		if c := r.github(t); c.Status != api.ConnectionMissing {
			t.Errorf("after signing out GitHub is %+v, want missing", c)
		}
		var bots []api.Bot
		decode(t, r.get(t, "/api/bots"), &bots)
		if got, want := bots[0].Connections, []string{"github", "github:ci", "github:code"}; !slices.Equal(got, want) {
			t.Errorf("the bot has %v, want %v", got, want)
		}
	})

	t.Run("github.17 a bot with GitHub on gets the read-only server with only its groups' tools, deferred behind ToolSearch, and one without has none", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		gh, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		sent := r.recordEngineInput(t)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)

		talk.say(t) // GitHub is off
		if got := githubTools(offered(t, fake.Requests()[0])); len(got) != 0 {
			t.Fatalf("a bot without GitHub has %v", got)
		}
		if got := mcpRequests(gh); len(got) != 0 {
			t.Fatalf("a bot without GitHub reached the server: %+v", got)
		}

		r.connect(t, `["github","github:code","github:pulls"]`)
		got := talk.say(t,
			githubCall("get_file_contents", `{"owner":"octocat","repo":"hello-world","path":"README.md"}`),
			githubCall("list_pull_requests", `{"owner":"octocat","repo":"hello-world"}`),
		)
		want := githubNamed(strings.Split(_codeTools+","+_pullsTools, ",")...)
		if tools := githubTools(deferred(t, fake.Requests()[1])); !slices.Equal(slices.Sorted(slices.Values(tools)), want) {
			t.Errorf("deferred tools %v, want %v", tools, want)
		}
		if tools := githubTools(toolNames(t, fake.Requests()[1])); len(tools) != 0 {
			t.Errorf("GitHub's tools %v are loaded, want them deferred", tools)
		}
		if !strings.Contains(got[0], "My first repo.") || !strings.Contains(got[1], `"title":"Fix retry loop"`) {
			t.Errorf("results %q", got)
		}
		if calls := gh.Calls(); !slices.Equal(calls, []string{"get_file_contents", "list_pull_requests"}) {
			t.Errorf("calls %v", calls)
		}
		var loaded []any // alwaysLoad in each GitHub server config the engine got
		for _, line := range strings.Split(readFile(t, sent), "\n") {
			var msg struct {
				Params struct {
					Options struct {
						MCPServers map[string]map[string]any `json:"mcpServers"`
					} `json:"options"`
				} `json:"params"`
			}
			if json.Unmarshal([]byte(line), &msg) == nil && msg.Params.Options.MCPServers["github"] != nil {
				loaded = append(loaded, msg.Params.Options.MCPServers["github"]["alwaysLoad"])
			}
		}
		if !slices.Equal(loaded, []any{nil}) {
			t.Errorf("alwaysLoad in the engine's GitHub server configs is %v, want it absent: [<nil>]", loaded)
		}
		reqs := mcpRequests(gh)
		if len(reqs) == 0 {
			t.Fatal("the server saw no request")
		}
		for _, req := range reqs {
			if req.Auth != "Bearer gho_1" || req.Tools != _codeTools+","+_pullsTools {
				t.Errorf("request %+v, want the token gho_1 and the tools of Code and Pull requests", req)
			}
		}
	})

	t.Run("github.19 a chat run loads a GitHub tool with ToolSearch, then calls it", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		gh, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)
		r.connect(t, `["github","github:code"]`)

		got := talk.say(t,
			call{"ToolSearch", `{"query":"select:mcp__github__get_me"}`},
			githubCall("get_me", `{}`),
		)
		reqs := fake.Requests()
		if tools := githubTools(toolNames(t, reqs[0])); len(tools) != 0 {
			t.Errorf("GitHub's tools %v are loaded before ToolSearch", tools)
		}
		if tools := githubTools(toolNames(t, reqs[1])); !slices.Equal(tools, []string{"mcp__github__get_me"}) {
			t.Errorf("after ToolSearch the loaded GitHub tools are %v, want only get_me", tools)
		}
		if len(got) != 1 || !strings.Contains(got[0], `"login":"octocat"`) {
			t.Errorf("results %q, want the call of get_me to answer for octocat", got)
		}
		if calls := gh.Calls(); !slices.Equal(calls, []string{"get_me"}) {
			t.Errorf("calls %v", calls)
		}
	})

	t.Run("github.4 a GitHub tool outside the bot's groups is denied", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		gh, env := startGitHub(t, home, fakegithub.Config{IgnoreToolsHeader: true})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)
		r.connect(t, `["github","github:code"]`)

		got := talk.say(t,
			githubCall("actions_list", `{"method":"list_workflow_runs","owner":"octocat","repo":"hello-world"}`),
			githubCall("get_file_contents", `{"owner":"octocat","repo":"hello-world","path":"README.md"}`),
		)
		if tools := githubTools(deferred(t, fake.Requests()[0])); !slices.Contains(tools, "mcp__github__actions_list") {
			t.Fatalf("the server should list the tool the gate has to deny, got %v", tools)
		}
		equal(t, "a tool of a group that is off", got[0], "That GitHub tool is off for this bot.")
		if !strings.Contains(got[1], "My first repo.") {
			t.Errorf("a tool of a group that is on: %q", got[1])
		}
		if calls := gh.Calls(); !slices.Equal(calls, []string{"get_file_contents"}) {
			t.Errorf("calls %v, want the allowed one only", calls)
		}
	})

	t.Run("github.5 turning GitHub or one of its groups on or off starts a new session on the next run", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		_, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		r.signInGitHub(t)
		c := newChat(t, r, fake)

		newSession(t, c.ask(t, "one", fakeapi.Reply{Text: "1."}), "one")
		resumed(t, c.ask(t, "two", fakeapi.Reply{Text: "2."}), 2, "two")
		r.connect(t, _allGroups)
		newSession(t, c.ask(t, "three", fakeapi.Reply{Text: "3."}), "three")
		resumed(t, c.ask(t, "four", fakeapi.Reply{Text: "4."}), 2, "four")
		r.connect(t, `["github","github:code","github:issues","github:pulls"]`)
		newSession(t, c.ask(t, "five", fakeapi.Reply{Text: "5."}), "five")
		resumed(t, c.ask(t, "six", fakeapi.Reply{Text: "6."}), 2, "six")
		r.connect(t, `[]`)
		newSession(t, c.ask(t, "seven", fakeapi.Reply{Text: "7."}), "seven")
	})

	t.Run("github.6 a token with under an hour left is refreshed before the run; a rejected refresh or token runs without GitHub and the reply gets the sign-in line", func(t *testing.T) {
		t.Parallel()

		t.Run("refresh", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)

			got := talk.say(t, githubCall("get_me", `{}`))
			if !strings.Contains(got[0], `"login":"octocat"`) {
				t.Errorf("get_me: %q", got[0])
			}
			var refreshed []string
			for _, req := range gh.Requests() {
				if req.Form.Get("grant_type") == "refresh_token" {
					refreshed = append(refreshed, req.Form.Get("refresh_token"))
				}
			}
			if !slices.Equal(refreshed, []string{"ghr_1"}) {
				t.Errorf("refreshed with %v, want ghr_1 once", refreshed)
			}
			for _, req := range mcpRequests(gh) {
				if req.Auth != "Bearer gho_2" {
					t.Errorf("the server got %q, want the refreshed token", req.Auth)
				}
			}
			if len(mcpRequests(gh)) == 0 {
				t.Error("the server saw no request")
			}
			if reply := talk.feed.until(t, "the reply", first).Messages; reply[len(reply)-1].Text != "Done." {
				t.Errorf("reply %q", reply[len(reply)-1].Text)
			}
		})

		t.Run("no refresh", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 2 * time.Hour})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)

			talk.say(t, githubCall("get_me", `{}`))
			for _, req := range gh.Requests() {
				if req.Form.Get("grant_type") == "refresh_token" {
					t.Errorf("a token with 2 h left was refreshed: %+v", req)
				}
			}
			if len(mcpRequests(gh)) == 0 {
				t.Error("the server saw no request")
			}
			for _, req := range mcpRequests(gh) {
				if req.Auth != "Bearer gho_1" {
					t.Errorf("the server got %q, want the first token", req.Auth)
				}
			}
		})

		t.Run("rejected refresh", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute, BadRefresh: true})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)

			talk.say(t)
			snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done.\n\n"+_githubSignIn {
				t.Errorf("reply %q", reply)
			}
			if tools := githubTools(offered(t, fake.Requests()[0])); len(tools) != 0 {
				t.Errorf("a run without a sign-in has tools %v", tools)
			}
			if got := mcpRequests(gh); len(got) != 0 {
				t.Errorf("the server saw %+v", got)
			}
			if c := r.github(t); c.Status != api.ConnectionNeedsAuth || c.Login != fakegithub.Login {
				t.Errorf("GitHub is %+v, want needs-auth for octocat", c)
			}
			talk.say(t)
			snap = talk.feed.until(t, "the second reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done." {
				t.Errorf("reply %q, want the sign-in line once", reply)
			}
		})

		t.Run("signed out by the owner: no line", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			_, env := startGitHub(t, home, fakegithub.Config{})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)
			talk.say(t)
			if res := request(t, r.client, http.MethodDelete, r.url+"/api/connections/github", ""); res.StatusCode != http.StatusNoContent {
				t.Fatalf("DELETE: %d", res.StatusCode)
			}

			talk.say(t)
			snap := talk.feed.until(t, "the second reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done." {
				t.Errorf("reply %q, want no line for a sign-in the owner ended", reply)
			}
		})

		t.Run("rejected refresh in a routine: the next chat reply has the line", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			_, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute, BadRefresh: true})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)
			routine := r.newRoutine(t, api.NewRoutine{Name: "PRs", Schedule: "weekdays 09:00", Prompt: "Tell me what needs review."})
			fake.Queue(fakeapi.Reply{Text: "Nothing to tell."})
			r.runNow(t, routine.ID)
			timerRunsEnded(t, home, fake, 1)
			if c := r.github(t); c.Status != api.ConnectionNeedsAuth {
				t.Fatalf("GitHub is %+v after the routine, want needs-auth", c)
			}

			talk.say(t)
			snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done.\n\n"+_githubSignIn {
				t.Errorf("reply %q", reply)
			}
		})

		t.Run("rejected token", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			gh, env := startGitHub(t, home, fakegithub.Config{})
			r := start(t, home, fake, env...)
			talk := newTalk(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)
			gh.Revoke()

			talk.say(t, githubCall("get_me", `{}`))
			snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done.\n\n"+_githubSignIn {
				t.Errorf("reply %q", reply)
			}
			if tools := githubTools(offered(t, fake.Requests()[0])); len(tools) != 0 {
				t.Errorf("a server that needs auth has tools %v", tools)
			}
			if calls := gh.Calls(); len(calls) != 0 {
				t.Errorf("GitHub was called: %v", calls)
			}
			if c := r.github(t); c.Status != api.ConnectionNeedsAuth || c.Login != fakegithub.Login {
				t.Errorf("GitHub is %+v, want needs-auth for octocat", c)
			}
		})

		t.Run("a server that fails for another reason", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			_, env := startGitHub(t, home, fakegithub.Config{MCPFails: true})
			r := start(t, home, fake, env...)
			c := newChat(t, r, fake)
			r.signInGitHub(t)
			r.connect(t, _allGroups)

			newSession(t, c.ask(t, "one", fakeapi.Reply{Text: "1."}), "one")
			snap := c.feed.until(t, "the reply", committed(c.msgs))
			if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "1." {
				t.Errorf("reply %q, want no sign-in line", reply)
			}
			if got := r.github(t); got.Status != api.ConnectionConnected {
				t.Errorf("GitHub is %+v, want it still connected", got)
			}
			newSession(t, c.ask(t, "two", fakeapi.Reply{Text: "2."}), "two")
		})
	})

	t.Run("github.12 Stop during a token refresh keeps the sign-in: the next run gets the refreshed token, not the sign-in line", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		hold, release := holdRefresh(t)
		gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute, HoldRefresh: hold})
		r := start(t, home, fake, env...)
		feed := r.watch(t)
		r.signInGitHub(t)
		r.connect(t, _allGroups)

		r.send(t, "stopped", "go")
		runID := feed.until(t, "the run shows", running).Running.RunID
		refreshHeld(t, gh)
		r.stop(t, runID)
		feed.until(t, "the run ends", func(s api.Snapshot) bool { return s.Running == nil })
		release()
		storedToken(t, home, "gho_2")

		talk := newTalk(t, r, fake)
		got := talk.say(t, githubCall("get_me", `{}`))
		if !strings.Contains(got[0], `"login":"octocat"`) {
			t.Errorf("get_me: %q", got[0])
		}
		snap := talk.feed.until(t, "the reply", committed(talk.base+2*talk.n))
		if reply := snap.Messages[len(snap.Messages)-1].Text; reply != "Done." {
			t.Errorf("reply %q, want no sign-in line", reply)
		}
		if refreshed := refreshRequests(gh); !slices.Equal(refreshed, []string{"ghr_1"}) {
			t.Errorf("refreshed with %v, want ghr_1 once", refreshed)
		}
		if c := r.github(t); c.Status != api.ConnectionConnected {
			t.Errorf("GitHub is %+v, want connected", c)
		}
	})

	t.Run("github.13 reefd quitting during a token refresh keeps the sign-in: after the restart the next run gets the refreshed token", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		hold, release := holdRefresh(t)
		gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute, HoldRefresh: hold})
		r := start(t, home, fake, env...)
		feed := r.watch(t)
		r.signInGitHub(t)
		r.connect(t, _allGroups)

		r.send(t, "quit", "go")
		feed.until(t, "the run shows", running)
		refreshHeld(t, gh)
		_ = r.stdin.Close()
		select {
		case <-r.exited:
			t.Fatal("reefd quit while a token refresh was in flight")
		case <-time.After(time.Second):
		}
		release()
		if err := r.wait(15 * time.Second); err != nil {
			t.Fatalf("quit: %v", err)
		}

		fake.Queue(fakeapi.Reply{Text: "Resumed."})
		r = start(t, home, fake, env...)
		snap := r.watch(t).until(t, "the interrupted message runs again", committed(2))
		if reply := snap.Messages[1].Text; reply != "Resumed." {
			t.Errorf("reply %q, want no sign-in line", reply)
		}
		talk := newTalk(t, r, fake)
		got := talk.say(t, githubCall("get_me", `{}`))
		if !strings.Contains(got[0], `"login":"octocat"`) {
			t.Errorf("get_me: %q", got[0])
		}
		if refreshed := refreshRequests(gh); !slices.Equal(refreshed, []string{"ghr_1"}) {
			t.Errorf("refreshed with %v, want ghr_1 once", refreshed)
		}
	})

	t.Run("github.14 Sign out during a token refresh answers at once and stays signed out once the refresh ends", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		hold, release := holdRefresh(t)
		gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute, HoldRefresh: hold})
		r := start(t, home, fake, env...)
		feed := r.watch(t)
		r.signInGitHub(t)
		r.connect(t, _allGroups)

		fake.Queue(fakeapi.Reply{Text: "Done."})
		r.send(t, "m1", "go")
		refreshHeld(t, gh)
		if res := request(t, r.quickly(), http.MethodDelete, r.url+"/api/connections/github", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE: %d", res.StatusCode)
		}
		release()
		snap := feed.until(t, "the reply", func(s api.Snapshot) bool { return s.Running == nil && len(s.Messages) == 2 })
		if reply := snap.Messages[1].Text; reply != "Done." {
			t.Errorf("reply %q, want no line for a sign-in the owner ended", reply)
		}
		if tools := githubTools(offered(t, fake.Requests()[0])); len(tools) != 0 {
			t.Errorf("the run has GitHub tools %v, want none", tools)
		}
		if rec, err := connections.ReadGitHub(home); err != nil || rec != (connections.GitHubRecord{}) {
			t.Errorf("after the refresh ended the record is %+v, %v, want none", rec, err)
		}
		if c := r.github(t); c.Status != api.ConnectionMissing {
			t.Errorf("after signing out GitHub is %+v, want missing", c)
		}
	})

	t.Run("github.15 with a refresh held, a bot without GitHub runs at once and Settings answers at once; bots with GitHub share one refresh request and wait at most 10 s", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		hold, _ := holdRefresh(t)
		gh, env := startGitHub(t, home, fakegithub.Config{SignInLife: 50 * time.Minute, HoldRefresh: hold})
		r := start(t, home, fake, env...)
		r.signInGitHub(t)
		scout, wren := r.as(r.create(t, "Scout")), r.as(r.create(t, "Wren"))
		scout.connect(t, _allGroups)
		wren.connect(t, _allGroups)
		scoutTalk, wrenTalk := newTalk(t, scout, fake), newTalk(t, wren, fake)
		plain := newTalk(t, r, fake)

		scoutTalk.n++
		wrenTalk.n++
		scout.send(t, "m1", "go")
		wren.send(t, "m1", "go")
		refreshHeld(t, gh)
		held := time.Now()

		plain.say(t)
		var listed []api.Connection
		decode(t, request(t, r.quickly(), http.MethodGet, r.url+"/api/connections", ""), &listed)
		if len(listed) != 2 || listed[1].Name != "github" || listed[1].Status != api.ConnectionConnected {
			t.Errorf("Settings listed %+v while the refresh was held, want GitHub connected", listed)
		}
		fake.Queue(fakeapi.Reply{Text: "Scout."}, fakeapi.Reply{Text: "Wren."})

		scoutTalk.feed.until(t, "Scout's reply", committed(scoutTalk.base+2*scoutTalk.n))
		wrenTalk.feed.until(t, "Wren's reply", committed(wrenTalk.base+2*wrenTalk.n))
		// The wait is 10 s from the held refresh; the margin is the two runs' engine start and fake
		// reply, which take a few seconds when the suite runs in parallel.
		if took := time.Since(held); took > 10*time.Second+5*time.Second {
			t.Errorf("the bots with GitHub waited %s for a refresh that was never answered, want at most 10 s and a run", took)
		}
		if refreshed := refreshRequests(gh); !slices.Equal(refreshed, []string{"ghr_1"}) {
			t.Errorf("refreshed with %v, want ghr_1 once for both bots", refreshed)
		}
		if len(mcpRequests(gh)) == 0 {
			t.Error("the server saw no request")
		}
		for _, req := range mcpRequests(gh) {
			if req.Auth != "Bearer gho_1" {
				t.Errorf("the server got %q, want the stored token, which still had 50 minutes", req.Auth)
			}
		}
	})

	t.Run("github.7 after a session reads GitHub, set_persona and me.md changes are cards", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		_, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		r.signInGitHub(t)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r = r.as(r.create(t, "Scout"))
		r.connect(t, _allGroups)
		c := newTalk(t, r, fake)
		held := `{"status":"pending_approval","action":"persona","visible_to_owner":true,"read":["github"]}`

		got := c.say(t,
			githubCall("get_file_contents", `{"owner":"octocat","repo":"hello-world","path":"README.md"}`),
			call{_setPersona, `{"text":"You watch octocat/hello-world for Sam."}`},
			remember("me.md", "Sam reviews octocat/hello-world."))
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

	t.Run("github.8 each GitHub read shows its status sentence", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		_, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)
		r.connect(t, _allGroups)

		for _, tc := range []struct {
			tool, input, want string
		}{
			{"get_file_contents", `{"owner":"octocat","repo":"hello-world","path":"README.md"}`, "Reading octocat/hello-world…"},
			{"list_commits", `{"owner":"octocat","repo":"hello-world"}`, "Reading octocat/hello-world…"},
			{"pull_request_read", `{"method":"get","owner":"octocat","repo":"hello-world","pullNumber":12}`, "Checking PR #12…"},
			{"issue_read", `{"method":"get","owner":"octocat","repo":"hello-world","issue_number":7}`, "Looking at issues…"},
			{"actions_list", `{"method":"list_workflow_runs","owner":"octocat","repo":"hello-world"}`, "Checking CI…"},
			{"search_code", `{"query":"retry"}`, `Searching GitHub for "retry"…`},
			{"get_me", `{}`, "Checking GitHub…"},
		} {
			talk.n++
			release := make(chan struct{})
			fake.Queue(
				fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_%d", talk.n), Name: "mcp__github__" + tc.tool, Input: tc.input}},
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

	t.Run("github.9 <known> lists the GitHub groups that are off", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		_, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		r.signInGitHub(t)
		c := newChat(t, r, fake)
		off := "\n- GitHub pull requests, CI: off; turn on the one needed in this bot's Profile (GitHub code, issues: on, use it)"

		r.connect(t, `["github","github:code","github:issues"]`)
		texts := c.ask(t, "one", fakeapi.Reply{Text: "1."})
		newSession(t, texts, "one")
		if !strings.Contains(texts[0], off) {
			t.Errorf("the first message:\n%s\nwant it to hold %q", texts[0], off)
		}

		r.connect(t, _allGroups)
		texts = c.ask(t, "two", fakeapi.Reply{Text: "2."})
		newSession(t, texts, "two")
		if strings.Contains(texts[0], "\n- GitHub") {
			t.Errorf("with every group on the message is:\n%s", texts[0])
		}
	})

	t.Run("github.11 with CI off, a pull request's check runs and status are denied, and the rest of it still reads", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		gh, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)
		read := func(method string) call {
			return githubCall("pull_request_read", `{"method":"`+method+`","owner":"octocat","repo":"hello-world","pullNumber":12}`)
		}

		r.connect(t, `["github","github:code","github:pulls"]`)
		got := talk.say(t, read("get_check_runs"), read("get_status"), read("get"),
			githubCall("pull_request_read", `{"method":"get_check_runs","Method":"get","owner":"octocat","repo":"hello-world","pullNumber":12}`),
			githubCall("pull_request_read", `{"method":["get_check_runs"],"owner":"octocat","repo":"hello-world","pullNumber":12}`))
		equal(t, "get_check_runs with CI off", got[0], "CI is off for this bot.")
		equal(t, "get_status with CI off", got[1], "CI is off for this bot.")
		if !strings.Contains(got[2], `"title":"Fix retry loop"`) {
			t.Errorf("get with CI off: %q", got[2])
		}
		equal(t, "get_check_runs with a second key spelled Method", got[3], "CI is off for this bot.")
		equal(t, "a method that is not a string", got[4], "CI is off for this bot.")
		if calls := gh.Calls(); !slices.Equal(calls, []string{"pull_request_read"}) {
			t.Errorf("calls %v, want the read of the pull request only", calls)
		}

		r.connect(t, `["github","github:ci","github:code","github:pulls"]`)
		got = talk.say(t, read("get_check_runs"))
		if !strings.Contains(got[0], `"title":"Fix retry loop"`) {
			t.Errorf("get_check_runs with CI on: %q", got[0])
		}
		if calls := gh.Calls(); !slices.Equal(calls, []string{"pull_request_read", "pull_request_read"}) {
			t.Errorf("calls %v, want the read with CI on to reach the server", calls)
		}
	})

	t.Run("github.18 fakegithub serves github-mcp-server v2.3.0's description and inputSchema for each of its tools", func(t *testing.T) {
		t.Parallel()
		gh := fakegithub.New(t, fakegithub.Config{})
		var token string
		for range 2 { // the first poll is pending, the second issues the token
			res, err := http.PostForm(gh.URL()+"/login/oauth/access_token", url.Values{
				"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {"device-1"}})
			if err != nil {
				t.Fatal(err)
			}
			var grant struct {
				AccessToken string `json:"access_token"`
			}
			err = json.NewDecoder(res.Body).Decode(&grant)
			_ = res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			token = grant.AccessToken
		}
		req, _ := http.NewRequest(http.MethodPost, gh.MCPURL()+"readonly",
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		type property struct {
			Type    string   `json:"type"`
			Enum    []string `json:"enum"`
			Default any      `json:"default"`
		}
		var listed struct {
			Result struct {
				Tools []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					InputSchema struct {
						Properties map[string]property `json:"properties"`
						Required   []string            `json:"required"`
					} `json:"inputSchema"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.NewDecoder(res.Body).Decode(&listed); err != nil {
			t.Fatal(err)
		}
		tools := listed.Result.Tools
		if len(tools) != 15 {
			t.Fatalf("tools/list answered %d tools, want 15", len(tools))
		}
		byName := map[string]int{}
		for i, tool := range tools {
			byName[tool.Name] = i
		}

		getMe := tools[byName["get_me"]]
		equal(t, "get_me's description", getMe.Description,
			"Get details of the authenticated GitHub user. Use this when a request is about the user's own profile for GitHub. Or when information is missing to build other tool calls.")
		if len(getMe.InputSchema.Properties) != 0 {
			t.Errorf("get_me's properties %v, want none", getMe.InputSchema.Properties)
		}

		commits := tools[byName["list_commits"]].InputSchema
		if want := []string{"owner", "repo"}; !slices.Equal(commits.Required, want) {
			t.Errorf("list_commits requires %v, want %v", commits.Required, want)
		}

		pull := tools[byName["pull_request_read"]].InputSchema
		if want := []string{"method", "owner", "repo", "pullNumber"}; !slices.Equal(pull.Required, want) {
			t.Errorf("pull_request_read requires %v, want %v", pull.Required, want)
		}
		wantMethods := []string{"get", "get_diff", "get_status", "get_files", "get_commits", "get_review_comments", "get_reviews", "get_comments", "get_check_runs"}
		if got := pull.Properties["method"].Enum; !slices.Equal(got, wantMethods) {
			t.Errorf("pull_request_read's methods %v, want %v", got, wantMethods)
		}

		logs := tools[byName["get_job_logs"]].InputSchema
		if want := []string{"owner", "repo"}; !slices.Equal(logs.Required, want) {
			t.Errorf("get_job_logs requires %v, want %v", logs.Required, want)
		}
		if got := logs.Properties["job_id"].Type; got != "number" {
			t.Errorf("get_job_logs' job_id is a %q, want a number", got)
		}
		if got := logs.Properties["tail_lines"].Default; got != 500.0 {
			t.Errorf("get_job_logs' tail_lines defaults to %v, want 500", got)
		}
	})
}
