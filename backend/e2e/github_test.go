package e2e

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

const _githubSignIn = "GitHub's sign-in expired: sign in again in Settings › Connections."

// startGitHub starts a fake GitHub for the reefd that will run on home, and returns the env that
// points reefd at it. On macOS the sign-in is a keychain entry named for home, so the test's end
// removes it, and the next run's TestMain when the test was killed first.
func startGitHub(t *testing.T, home string, cfg fakegithub.Config) (*fakegithub.Server, []string) {
	t.Helper()
	gh := fakegithub.New(t, cfg)
	if runtime.GOOS == "darwin" {
		fakeslack.RecordKeychain(t, "Reef", "github:"+home)
	}
	t.Cleanup(func() { _ = connections.DeleteGitHub(home) })
	return gh, []string{"REEF_GITHUB_URL=" + gh.URL(), "REEF_GITHUB_MCP_URL=" + gh.MCPURL()}
}

// github is GitHub's connection as the app lists it.
func (r *reefd) github(t *testing.T) api.Connection {
	t.Helper()
	for _, c := range r.connections(t, http.MethodGet) {
		if c.Name == connections.GitHub {
			return c
		}
	}
	t.Fatal("GET /api/connections lists no GitHub")
	return api.Connection{}
}

// signInGitHub signs in to the fake GitHub through the API, waits until reefd is signed in, and
// returns the connection as the sign-in started.
func (r *reefd) signInGitHub(t *testing.T) api.Connection {
	t.Helper()
	var started api.Connection
	decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/github/sign-in", ""), &started)
	for deadline := time.Now().Add(15 * time.Second); r.github(t).Status != api.ConnectionConnected; {
		if time.Now().After(deadline) {
			t.Fatalf("GitHub is still %+v", r.github(t))
		}
		time.Sleep(100 * time.Millisecond)
	}
	return started
}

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

// recordEngineInput makes each engine the reefd runs copy what reefd sends it to the returned file.
func (r *reefd) recordEngineInput(t *testing.T) string {
	t.Helper()
	engine := filepath.Join(r.bin, "reef-engine")
	binary, err := os.Readlink(engine)
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(r.bin, "engine-input")
	writeFile(t, record, "")
	if err := os.Remove(engine); err != nil {
		t.Fatal(err)
	}
	writeFile(t, engine, "#!/bin/bash\nexec "+binary+" \"$@\" < <(tee -a "+record+")\n")
	if err := os.Chmod(engine, 0o755); err != nil {
		t.Fatal(err)
	}
	return record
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

	t.Run("github.3 a bot with GitHub on gets the read-only server with only its groups' tools, always loaded, and one without has none", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		gh, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		sent := r.recordEngineInput(t)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)

		talk.say(t) // GitHub is off
		if got := githubTools(toolNames(t, fake.Requests()[0])); len(got) != 0 {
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
		if tools := githubTools(toolNames(t, fake.Requests()[1])); !slices.Equal(slices.Sorted(slices.Values(tools)), want) {
			t.Errorf("tools %v, want %v", tools, want)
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
		if !slices.Equal(loaded, []any{true}) {
			t.Errorf("alwaysLoad in the engine's GitHub server configs is %v, want [true]", loaded)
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
		if tools := githubTools(toolNames(t, fake.Requests()[0])); !slices.Contains(tools, "mcp__github__actions_list") {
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
			if tools := githubTools(toolNames(t, fake.Requests()[0])); len(tools) != 0 {
				t.Errorf("a run without a sign-in has tools %v", tools)
			}
			if got := mcpRequests(gh); len(got) != 0 {
				t.Errorf("the server saw %+v", got)
			}
			if c := r.github(t); c.Status != api.ConnectionNeedsAuth || c.Login != fakegithub.Login {
				t.Errorf("GitHub is %+v, want needs-auth for octocat", c)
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
			if tools := githubTools(toolNames(t, fake.Requests()[0])); len(tools) != 0 {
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
		held := "Not set yet: this run has read GitHub, so Sam sees a card for it. Don't retry, " +
			"don't say it is set, and don't mention the card, approving or waiting: a word like \"Got it.\" is enough for it."

		got := c.say(t,
			githubCall("get_file_contents", `{"owner":"octocat","repo":"hello-world","path":"README.md"}`),
			call{_setPersona, `{"text":"Watch octocat/hello-world for Sam."}`},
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
		off := "\nGitHub: Pull requests, CI off for you; the owner turns them on in your Profile."

		r.connect(t, `["github","github:code","github:issues"]`)
		texts := c.ask(t, "one", fakeapi.Reply{Text: "1."})
		newSession(t, texts, "one")
		if !strings.Contains(texts[0], off) {
			t.Errorf("the first message:\n%s\nwant it to hold %q", texts[0], off)
		}

		r.connect(t, _allGroups)
		texts = c.ask(t, "two", fakeapi.Reply{Text: "2."})
		newSession(t, texts, "two")
		if strings.Contains(texts[0], "\nGitHub:") {
			t.Errorf("with every group on the message is:\n%s", texts[0])
		}
	})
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
	if runtime.GOOS == "darwin" {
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
