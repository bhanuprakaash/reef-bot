package run

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/cards"
	"reefbot/connections"
	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
	"reefbot/jobs"
	"reefbot/prompt"
	"reefbot/protocol"
	"reefbot/skills"
	"reefbot/store"
	"reefbot/timers"
)

// read runs the hook of a run of bot id for event (PostToolUse or PostToolUseFailure) of tool called
// with input, as claude does: only when a matcher of the run for that event matches tool. It returns
// what the run has read from outside once it is done.
func read(t *testing.T, wk *Worker, id int64, event, tool string, input any) store.Reads {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	var outside store.Reads
	spec := wk.spec(t.Context(), &bot{id: id}, store.Claim{}, prompt.Plan{}, toolset{}, &outside, nil)
	for _, h := range spec.Hooks {
		if h.Event != event {
			continue
		}
		re, err := regexp.Compile(h.Matcher)
		if err != nil {
			t.Fatal(err)
		}
		if re.MatchString(tool) {
			spec.Hook(protocol.HookParams{Event: event, Input: raw})
			break
		}
	}
	return outside
}

func worker(t *testing.T) (*Worker, int64) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bots, err := st.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	return &Worker{store: st, art: artifacts.New(home), log: slog.New(slog.DiscardHandler)}, bots[0].ID
}

func TestSpec_outsideReads(t *testing.T) {
	t.Parallel()

	t.Run("web.9 reading a research job with jobs sets the outside-read flag", func(t *testing.T) {
		t.Parallel()
		wk, bot := worker(t)
		for _, j := range []store.NewJob{
			{ID: "r1", Key: "r1", Bot: bot, Kind: jobs.KindResearch, Brief: "{}"},
			{ID: "c1", Key: "c1", Bot: bot, Kind: jobs.KindCode, Brief: "{}", Repo: "/work/a", RepoName: "a"},
			{ID: "e1", Key: "e1", Bot: bot, Kind: jobs.KindExplore, Brief: "{}", Repo: "/work/a", RepoName: "a"},
		} {
			if err := wk.store.AddJob(t.Context(), j); err != nil {
				t.Fatal(err)
			}
		}
		t.Run("cards.53 an explore job's log", func(t *testing.T) {
			got := read(t, wk, bot, "PostToolUse", jobs.ReadTool, map[string]string{"id": "e1", "part": "log"})
			if want := (store.Reads{"explore"}); !slices.Equal(got, want) {
				t.Errorf("reads %v, want %v", got, want)
			}
		})
		tests := []struct {
			name  string
			event string
			give  map[string]string
			want  store.Reads
		}{
			{"a research job's report", "PostToolUse", map[string]string{"id": "r1"}, store.Reads{store.ReadResearch}},
			{"a research job's log", "PostToolUse", map[string]string{"id": "r1", "part": "log"}, store.Reads{store.ReadResearch}},
			{"a code job", "PostToolUse", map[string]string{"id": "c1"}, nil},
			{"a failed read of a research job", "PostToolUseFailure", map[string]string{"id": "r1"}, nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := read(t, wk, bot, tt.event, jobs.ReadTool, tt.give)
				if !slices.Equal(got, tt.want) {
					t.Errorf("reads %v, want %v", got, tt.want)
				}
			})
		}
	})

	t.Run("art.6 reading an artifact a job made sets the outside-read flag; reading one the bot made does not", func(t *testing.T) {
		t.Parallel()
		wk, bot := worker(t)
		if _, err := wk.art.Add(bot, "r1", "fares.md", strings.NewReader("Fares.\n")); err != nil {
			t.Fatal(err)
		}
		own := filepath.Join(wk.art.Dir(bot), "own.md")
		if err := os.WriteFile(own, []byte("# Own\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.art.Commit(t.Context(), bot, own); err != nil {
			t.Fatal(err)
		}
		tests := []struct {
			name string
			give string
			want store.Reads
		}{
			{"made by a job", "fares.md", store.Reads{store.ReadArtifact}},
			{"made by the bot", "own.md", nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := read(t, wk, bot, "PostToolUse", "Read", map[string]string{"file_path": filepath.Join(wk.art.Dir(bot), tt.give)})
				if !slices.Equal(got, tt.want) {
					t.Errorf("reads %v, want %v", got, tt.want)
				}
			})
		}
	})
}

func TestSpec_everyOutsideRead(t *testing.T) {
	t.Parallel()

	t.Run("every connection's tools, WebSearch and a research job's report set the outside-read flag", func(t *testing.T) {
		t.Parallel()
		wk, bot := worker(t)
		for _, j := range []store.NewJob{
			{ID: "r1", Key: "r1", Bot: bot, Kind: jobs.KindResearch, Brief: "{}"},
			{ID: "c1", Key: "c1", Bot: bot, Kind: jobs.KindCode, Brief: "{}", Repo: "/work/a", RepoName: "a"},
		} {
			if err := wk.store.AddJob(t.Context(), j); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range connections.All {
			if !slices.Contains(store.ReadKinds, name) {
				t.Errorf("connection %q is not a store read kind %v", name, store.ReadKinds)
			}
			if got := read(t, wk, bot, "PostToolUse", "mcp__"+name+"__x", map[string]string{}); !slices.Equal(got, store.Reads{name}) {
				t.Errorf("a %s tool: reads %v, want %v", name, got, store.Reads{name})
			}
		}
		tests := []struct {
			name string
			tool string
			give map[string]string
			want store.Reads
		}{
			{"slack", "mcp__slack__x", nil, store.Reads{"slack"}},
			{"github", "mcp__github__x", nil, store.Reads{"github"}},
			{"WebSearch", "WebSearch", map[string]string{"query": "fares"}, store.Reads{"web"}},
			{"a research job's report", jobs.ReadTool, map[string]string{"id": "r1"}, store.Reads{"research"}},
			{"a code job's report", jobs.ReadTool, map[string]string{"id": "c1"}, nil},
			{"another server's tool", "mcp__other__x", nil, nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if got := read(t, wk, bot, "PostToolUse", tt.tool, tt.give); !slices.Equal(got, tt.want) {
					t.Errorf("reads %v, want %v", got, tt.want)
				}
			})
		}
	})
}

// It turns on every connection in Settings' list, so a new one is covered once it is there. Not
// parallel: the sign-ins reach the fakes through the environment.
func TestSpec_everyMCPServer(t *testing.T) {
	t.Run("every MCP server a run can get is a connection whose tools are outside reads", func(t *testing.T) {
		t.Setenv("REEF_SLACK_URL", fakeslack.New(t, fakeslack.Config{}).URL())
		t.Setenv("REEF_GITHUB_URL", fakegithub.New(t, fakegithub.Config{}).URL())
		wk, id := worker(t)
		signInAll(t, wk)

		c := store.Claim{Bot: id, Coding: api.CodingCode, Web: true, Timer: &store.Fire{Kind: api.TimerRoutine},
			Connections: []string{connections.GitHub + ":code"}}
		for _, conn := range wk.conn.List() {
			c.Connections = append(c.Connections, conn.Name)
		}
		tools, err := wk.tools(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		var outside store.Reads
		servers := wk.spec(t.Context(), &bot{id: id}, c, prompt.Plan{}, tools, &outside, nil).MCPServers
		if len(servers) < len(wk.conn.List()) {
			t.Fatalf("the run has %d MCP servers, want one for each of %+v", len(servers), wk.conn.List())
		}
		for name := range servers {
			got := read(t, wk, id, "PostToolUse", "mcp__"+name+"__x", map[string]string{})
			if want := (store.Reads{name}); !slices.Equal(got, want) {
				t.Errorf("a %s tool: reads %v, want %v", name, got, want)
			}
		}
	})
}

// signInAll gives wk Reef's connections, signed in to the fakes.
func signInAll(t *testing.T, wk *Worker) {
	t.Helper()
	home := t.TempDir()
	wk.conn, wk.worked = connections.New(home, slog.New(slog.DiscardHandler)), map[string]bool{}
	t.Cleanup(func() {
		wk.conn.Close()
		_, _ = connections.DeleteSlack(home), connections.DeleteGitHub(home)
	})

	started, err := wk.conn.SignInSlack("127.0.0.1:1", "1111111111.2222222222")
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(started.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	back, err := res.Location()
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.conn.CompleteSlack(t.Context(), back.Query().Get("state"), back.Query().Get("code"), ""); err != nil {
		t.Fatal(err)
	}

	if _, err := wk.conn.SignInGitHub(t.Context()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if rec, err := connections.ReadGitHub(home); rec.AccessToken != "" {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("no GitHub sign-in: %v", err)
		}
	}
}

func TestSpotlight_unknownShape(t *testing.T) {
	t.Parallel()

	for _, response := range []string{``, `null`, `"plain text"`, `{"results":[{"title":"t"}]}`, `[{"type":"image"}]`, `{"type":"image","file":{"base64":"x"}}`, `[{"type":"text"}]`} {
		t.Run("chat.73 a response of an unknown shape is not rewritten: "+response, func(t *testing.T) {
			t.Parallel()
			if got := spotlight(store.ReadWeb, "toolu_1", json.RawMessage(response)); got.HookSpecificOutput != nil {
				t.Errorf("spotlight(%s) rewrote it: %s", response, got.HookSpecificOutput.UpdatedToolOutput)
			}
		})
	}
}

func TestQuiet(t *testing.T) {
	t.Run("slack.5 a lost sign-in gets one line after it worked, and none when the owner ended it or it never worked", func(t *testing.T) {
		wk := &Worker{worked: map[string]bool{}}
		bot := store.Claim{Persona: "p"}
		out := toolset{statuses: map[string]string{"slack": api.ConnectionNeedsAuth, "github": api.ConnectionMissing}}
		if !wk.quiet(bot, out, "slack") {
			t.Error("a Slack that never worked gets the line")
		}
		wk.setWorked(map[string]string{"slack": api.ConnectionConnected, "github": api.ConnectionConnected})
		if wk.quiet(bot, out, "slack") {
			t.Error("a Slack that was lost gets no line")
		}
		if !wk.quiet(bot, out, "github") {
			t.Error("a GitHub the owner signed out of gets the line")
		}
		if wk.quiet(store.Claim{}, out, "github") {
			t.Error("a bot in setup gets no line")
		}
		wk.setSaid([]string{"slack"})
		if !wk.quiet(bot, out, "slack") {
			t.Error("a lost Slack gets the line twice")
		}
	})
}

func TestKnown_noSlackAddress(t *testing.T) {
	t.Parallel()

	t.Run("slack.22 a run with no address for the workspace gets no Slack links line", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		wk.skills = skills.New(t.TempDir(), wk.log)
		known, _, err := wk.known(t.Context(), store.Claim{Bot: id, Coding: api.CodingOff}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(known, "Slack links") {
			t.Errorf("<known> holds a Slack links line:\n%s", known)
		}
	})
}

// The gate and the call run one after the other on one goroutine, and a tool's hook can run between
// them, which no scripted model can time.
func TestSpec_readBetweenGateAndCall(t *testing.T) {
	t.Parallel()

	t.Run("cards.71 a read that lands between the gate and the call leaves the change waiting, and the call is no error", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		if err := wk.store.AddMessage(t.Context(), id, "m1", "brief me at 9"); err != nil {
			t.Fatal(err)
		}
		c, err := wk.store.Claim(t.Context(), id, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		var outside store.Reads
		spec := wk.spec(t.Context(), &bot{id: id, wk: wk}, c, prompt.Plan{},
			toolset{servers: []protocol.Server{{Name: "routines"}}}, &outside, map[string]string{})
		in := json.RawMessage(`{"name":"Brief","schedule":"daily 09:00","prompt":"Read #eng."}`)

		gate := spec.Gate(protocol.CanUseToolParams{ToolName: timers.SetRoutine, Input: in})
		if gate.Behavior != "allow" {
			t.Fatalf("the gate answered %+v, want it to let the call through", gate)
		}
		outside = outside.With(connections.Slack)
		got := spec.CallTool(protocol.CallToolParams{Server: "routines", Tool: "set_routine", Input: in})

		const held = `{"status":"pending_approval","action":"routine","visible_to_owner":true}`
		if got.IsError || len(got.Content) != 1 || got.Content[0].Text != held {
			t.Errorf("the call answered %+v, want %s and no error", got, held)
		}
		made, err := wk.store.RunCards(t.Context(), c.RunID, api.CardRoutine)
		if err != nil || len(made) != 1 || made[0].State != api.CardPending {
			t.Errorf("cards %+v, %v, want one pending", made, err)
		}
		if ts, err := wk.store.Timers(t.Context(), id); err != nil || slices.ContainsFunc(ts, func(t store.Timer) bool {
			return t.Name == "Brief"
		}) {
			t.Errorf("timers %+v, %v, want no Brief", ts, err)
		}
	})
}

func TestSpec_leftoverCard(t *testing.T) {
	t.Parallel()
	t.Run("cards.71 a card a cut-off run left to apply is an ordinary one once the run has read outside", func(t *testing.T) {
		t.Parallel()
		wk, id := worker(t)
		if err := wk.store.AddMessage(t.Context(), id, "m1", "brief me at 9"); err != nil {
			t.Fatal(err)
		}
		c, err := wk.store.Claim(t.Context(), id, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		_, left, err := cards.ProposeRoutine(t.Context(), wk.store, c.RunID, "Sam",
			api.RoutineChange{Name: "Brief", Schedule: "daily 09:00"}, "Read #eng.", true)
		if err != nil || !left.Applied {
			t.Fatalf("card %+v, %v, want one to apply at once", left, err)
		}
		outside := store.Reads{}.With(connections.Slack)
		spec := wk.spec(t.Context(), &bot{id: id, wk: wk}, c, prompt.Plan{},
			toolset{servers: []protocol.Server{{Name: "routines"}}}, &outside, map[string]string{})
		in := json.RawMessage(`{"name":"Brief","schedule":"daily 09:00","prompt":"Read #eng."}`)
		if gate := spec.Gate(protocol.CanUseToolParams{ToolName: timers.SetRoutine, Input: in}); gate.Behavior != "deny" {
			t.Errorf("the gate answered %+v, want deny", gate)
		}
		got, err := wk.store.Card(t.Context(), id, left.ID)
		if err != nil || got.State != api.CardPending || got.Applied {
			t.Errorf("card %+v, %v, want it pending with no Undo", got, err)
		}
	})
}
