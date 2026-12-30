// Package connections finds the connectors in the owner's Claude Code and says what a bot with one
// turned on gets: its MCP server, which of its tools the model may use, and its status sentences.
// Slack is borrowed: Claude Code's own Slack connector, which keeps its sign-in. GitHub is provided:
// Reef signs the owner in and keeps the token (github.go).
package connections

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/protocol"
)

// Slack is the name of the Slack connection, and of the MCP server a run gets for it: its tools are
// mcp__slack__<tool>.
const Slack = "slack"

// All are the connections, by the name their tools carry: mcp__<name>__<tool>. Every tool of one is
// an outside read, flagged under its name, which is also a store read kind.
var All = []string{Slack, GitHub}

const (
	_signedOut       = "Slack's sign-in expired: sign in again in Claude Code (/mcp)."
	_githubSignedOut = "GitHub's sign-in expired: sign in again in Settings › Connections."
	_slackDown       = "Couldn't reach Slack: this reply has nothing from it."
	_slackMissing    = "Slack: Not set up in Claude Code (/mcp)."
)

const (
	// _slackTTL is how long a Slack probe is current. A later use still gets its result and starts a
	// new probe.
	_slackTTL = 5 * time.Minute
	// _failedTTL is how long a failed Slack status is current, so a Slack that is down isn't probed on
	// every use.
	_failedTTL  = 30 * time.Second
	_probeLimit = 30 * time.Second
	// _recheckTTL and _recheckLimit are how old a signed-out Slack status must be for a run to check it
	// again first, and how long the run waits for that.
	_recheckTTL   = time.Second
	_recheckLimit = 10 * time.Second
)

var (
	// _reads are the Slack tools a bot may use. A Slack tool not in it is denied.
	_reads = prefixed("read_channel read_thread read_canvas read_file read_list read_list_comments " +
		"read_user_profile search_channels search_emojis search_public search_public_and_private " +
		"search_users list_user_channels list_channel_members get_reactions")
	// _naming are the reads whose results SlackNames knows the lines of.
	_naming = prefixed("read_channel read_thread search_channels search_public search_public_and_private search_users")
	// _writes are the known Slack writes, hidden from the model: a send goes through our
	// own tool.
	_writes = prefixed("send_message send_message_draft schedule_message add_reaction add_list_comment " +
		"add_list_record create_canvas create_conversation create_list update_canvas update_list " +
		"update_list_comment update_list_record get_file_upload_url complete_file_upload")
)

var (
	// _channel is a channel as a Slack result writes it: "#eng (C0ENG)", or "#eng (ID: C0ENG)" in
	// search_public.
	_channel = regexp.MustCompile(`#([\p{L}\p{N}_-]+) \((?:ID: )?([A-Z][A-Z0-9_]*)\)`)
	// _id is what a channel id looks like; a channel's name never does, as Slack's are lowercase.
	_id = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	// _named are the lines a Slack result gives an id's name on: the name first, then the id. A person
	// is on a From:, message or Name: line, and a channel, with its "#", on a Channel: or numbered one; a DM's id starts with D and names nobody there.
	_named = []*regexp.Regexp{
		regexp.MustCompile(`(?m)^(?:From:|=== Message from) ([^<\n]+?) <[^<>\n]*> \((?:ID: )?([A-Z][A-Z0-9_]*)\)`),
		regexp.MustCompile(`(?m)^Name: (.+)\nUser ID: ([A-Z][A-Z0-9_]*)`),
		regexp.MustCompile(`(?m)^(?:Channel:|\d+\.) (#[^ \n]+) \((?:ID: )?([CG][A-Z0-9_]*)\)`),
	}
	// _dm is the first line of read_channel on a DM: "Channel: DM (D0DM)".
	_dm = regexp.MustCompile(`^Channel: .+ \((D[A-Z0-9_]*)\)`)
	// _host is the start of a message link in a Slack result, up to the path.
	_host = regexp.MustCompile(`https://[A-Za-z0-9.-]+\.slack\.com/archives/`)
)

func prefixed(names string) []string {
	tools := strings.Fields(names)
	for i, t := range tools {
		tools[i] = "mcp__slack__slack_" + t
	}
	return tools
}

// Connections probes the owner's connectors when first needed and keeps the answer. A later use gets
// that answer at once; when it is older than _slackTTL, or failed and older than _failedTTL, the use
// starts a probe in the background, shared by all.
type Connections struct {
	eng  engine.Config
	home string
	http *http.Client
	log  *slog.Logger

	mu       sync.Mutex // held to read or write the last probe, never across one
	probed   bool       // a probe has succeeded
	probedAt time.Time  // when the latest probe, failed or not, started
	slack    found

	life      context.Context // probes run on it, so Close ends them; no caller's context
	stopProbe context.CancelFunc

	ghMu        sync.Mutex // held to read or write the GitHub record and the sign-in state, never across a request
	signing     *signing   // the device-flow sign-in in progress, nil when none
	signInError string     // why the latest sign-in failed
	closed      bool
	wg          sync.WaitGroup     // the sign-in's goroutine, a token refresh and a probe in flight
	refreshes   singleflight.Group // token refreshes and the Slack probe by provider, so callers share one
}

// found is the Slack connector as last probed.
type found struct {
	status string          // an api.Connection status
	config json.RawMessage // the SDK's config, which may carry sign-in headers
}

// New returns Connections that probe through engines started from eng, and keep GitHub's sign-in
// for home.
func New(eng engine.Config, home string, log *slog.Logger) *Connections {
	life, stop := context.WithCancel(context.Background())
	return &Connections{eng: eng, home: home, http: &http.Client{Timeout: 30 * time.Second}, log: log,
		life: life, stopProbe: stop}
}

// List returns the connections as last probed. Only before the first probe does it wait for one.
func (c *Connections) List(ctx context.Context) ([]api.Connection, error) {
	slack, err := c.slackNow(ctx)
	if err != nil {
		return nil, err
	}
	return c.list(slack), nil
}

// Statuses are the connections' statuses by name, as a run has them. It never waits: a stale Slack
// status is returned as it is and starts a probe. One never probed is empty and stays so: a probe here
// would change <known> in the middle of the first session. A GitHub that is signing in again still has
// its token, so it is connected.
func (c *Connections) Statuses() map[string]string {
	c.mu.Lock()
	slack := c.slack
	stale := c.probed && time.Since(c.probedAt) > _slackTTL
	c.mu.Unlock()
	if stale {
		c.refreshes.DoChan(Slack, c.probe)
	}
	all := map[string]string{}
	for _, conn := range c.list(slack) {
		all[conn.Name] = conn.Status
	}
	if all[GitHub] == api.ConnectionSigningIn {
		if rec, err := ReadGitHub(c.home); err == nil && rec.AccessToken != "" {
			all[GitHub] = api.ConnectionConnected
		}
	}
	return all
}

// SlackFailed lists the connections when Slack couldn't be probed: Slack failed with why, GitHub as
// it stands.
func (c *Connections) SlackFailed(why string) []api.Connection {
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	return []api.Connection{{Name: Slack, Status: api.ConnectionFailed, Error: why}, c.github()}
}

// Refresh probes again, after the owner signed in in Claude Code. It waits for a probe that started
// after the call: one already running may have asked claude before the sign-in, so it is only
// shared as far as it goes, and a new one follows.
func (c *Connections) Refresh(ctx context.Context) ([]api.Connection, error) {
	called := time.Now()
	for {
		started, err := c.probeSlack(ctx)
		if !started.IsZero() && started.Before(called) {
			continue
		}
		if err != nil {
			return nil, err
		}
		break
	}
	c.mu.Lock()
	slack := c.slack
	c.mu.Unlock()
	return c.list(slack), nil
}

// Of is the connection a tool belongs to, as All names them; ok is false for any other tool.
func Of(tool string) (name string, ok bool) {
	rest, ok := strings.CutPrefix(tool, "mcp__")
	name, _, _ = strings.Cut(rest, "__")
	return name, ok && slices.Contains(All, name)
}

// Rejected asks the connection name whether it rejects token, the one a run gave its server, and when
// it does, drops its stored sign-in. False for any other answer, or none.
func (c *Connections) Rejected(ctx context.Context, name, token string) bool {
	return name == GitHub && c.GitHubRejected(ctx, token)
}

// Valid is true for a connection name Reef knows: Slack, GitHub or one of GitHub's groups
// ("github:code").
func Valid(name string) bool {
	if name == Slack || name == GitHub {
		return true
	}
	id, ok := strings.CutPrefix(name, GitHub+":")
	return ok && slices.ContainsFunc(_githubGroupData, func(g Group) bool { return g.ID == id })
}

// Run is what a run of a bot adds for its connections.
type Run struct {
	// MCPServers are the connectors claude connects to itself, by the name their tools carry.
	MCPServers map[string]json.RawMessage
	// Disallowed are the connectors' tools hidden from the model.
	Disallowed []string
	// GitHub are the GitHub tools the model may use, as mcp__github__<tool>: those of the bot's
	// groups, when the run has GitHub's server.
	GitHub []string
	// Tokens are the tokens the run's servers got, by connection name; one with no token has none.
	Tokens map[string]string
	// SignedOut are the connections that are on and have no usable sign-in, so the run has no
	// server for them: "github".
	SignedOut []string
}

// ForRun returns what a run of a bot with these connections turned on adds. A connection whose
// connector Claude Code doesn't have adds nothing; one whose sign-in expired is added, and the run
// reports it. GitHub is added from its groups among names, with the token.
func (c *Connections) ForRun(ctx context.Context, names []string) (Run, error) {
	var run Run
	if slices.Contains(names, Slack) {
		c.recheckSlack(ctx)
		slack, err := c.slackNow(ctx)
		if err != nil {
			return Run{}, err
		}
		if slack.status != api.ConnectionMissing {
			run.MCPServers = map[string]json.RawMessage{Slack: slack.config}
			run.Disallowed = slices.Clone(_writes)
		}
	}
	if slices.Contains(names, GitHub) {
		c.addGitHub(ctx, names, &run)
	}
	return run, nil
}

// Gate answers a canUseTool for a Slack or GitHub tool: a Slack read is allowed, any other Slack
// tool is denied, and a GitHub tool is allowed when it is in github, the tools the run's bot has,
// except that without the CI group a pull request's check runs and status are denied too, as is one
// whose method isn't a plain string.
// ok is false for a tool that is neither's.
func Gate(p protocol.CanUseToolParams, github []string) (res protocol.CanUseToolResult, ok bool) {
	switch {
	case strings.HasPrefix(p.ToolName, "mcp__slack__"):
		if !slices.Contains(_reads, p.ToolName) {
			return protocol.CanUseToolResult{Behavior: "deny", Message: "Slack is read-only in this test."}, true
		}
	case strings.HasPrefix(p.ToolName, "mcp__github__"):
		if !slices.Contains(github, p.ToolName) {
			return protocol.CanUseToolResult{Behavior: "deny", Message: "That GitHub tool is off for this bot."}, true
		}
		if p.ToolName == "mcp__github__pull_request_read" && !ciOn(github) {
			var in map[string]json.RawMessage
			var method any
			err := json.Unmarshal(p.Input, &in)
			if err == nil {
				err = json.Unmarshal(in["method"], &method)
			}
			m, isString := method.(string)
			if err != nil || !isString || m == "get_check_runs" || m == "get_status" {
				return protocol.CanUseToolResult{Behavior: "deny", Message: "CI is off for this bot."}, true
			}
		}
	default:
		return protocol.CanUseToolResult{}, false
	}
	return protocol.CanUseToolResult{Behavior: "allow"}, true
}

// ciOn is true when github, the tools a run's bot has, holds a tool of the CI group.
func ciOn(github []string) bool {
	return slices.ContainsFunc(_githubGroupData, func(g Group) bool {
		return g.ID == "ci" && slices.ContainsFunc(g.Tools, func(t string) bool {
			return slices.Contains(github, "mcp__"+GitHub+"__"+t)
		})
	})
}

// Names reads the channels a Slack tool result names, as name by id ("C0ENG": "eng"). reefd has no
// Slack token: the connector's own results are the only place a name meets its id.
func Names(result []byte) map[string]string {
	names := map[string]string{}
	for _, m := range _channel.FindAllSubmatch(result, -1) {
		names[string(m[2])] = string(m[1])
	}
	return names
}

// SlackNames reads the names a Slack tool result gives for ids, as name by id ("U0SAM": "Sam Lee",
// "C0ENG": "#eng"). Only the start of a line counts: each line of a message's own text starts with
// "> ", so a message can't give a name. The lines are those of the decoded text, as in the raw JSON a
// "\n" a message holds reads like a line break. Only the tools whose results are known to do so count, as
// a canvas or a file may hold any line. A search repeats its query, which the bot writes, so a call with
// a line break in its input gives no name.
func SlackNames(tool string, input json.RawMessage, result []byte) map[string]string {
	var in any
	_ = json.Unmarshal(input, &in)
	if sent, _ := json.Marshal(in); !slices.Contains(_naming, tool) || bytes.Contains(sent, []byte(`\n`)) {
		return nil
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(result, &blocks)
	names := map[string]string{}
	for _, b := range blocks {
		texts := []string{b.Text}
		var fields map[string]string
		if json.Unmarshal([]byte(b.Text), &fields) == nil {
			texts = slices.Collect(maps.Values(fields))
		}
		for _, text := range texts {
			var people []string // in the order the text names them
			for i, re := range _named {
				for _, m := range re.FindAllStringSubmatch(text, -1) {
					names[m[2]] = m[1]
					if i == 0 && !slices.Contains(people, m[1]) {
						people = append(people, m[1])
					}
				}
			}
			// One writer alone may be the owner, so only two or more say whose DM it is. A "; " parts them,
			// as a person's own name may hold a comma ("Shah, Priya"): the card's name check splits on it.
			if m := _dm.FindStringSubmatch(text); m != nil && len(people) > 1 {
				slices.Sort(people)
				names[m[1]] = strings.Join(people, "; ")
			}
		}
	}
	return names
}

// Host reads the workspace's link base ("https://acme.slack.com") from a Slack tool result that
// carries a message link (search_public's permalink, a send's message_link), "" when none does. The
// connector's reads give a message's ts and no link, and the bot must not guess the host.
func Host(result []byte) string {
	m := _host.Find(result)
	return strings.TrimSuffix(string(m), "/archives/")
}

// Sentence is the status line for a Slack tool call ("slack.slack_read_channel"); ok is false for any
// other tool. names are the channels the run has seen (see Names): the
// connector takes ids, so a channel id not in names shows as "a channel".
func Sentence(tool string, input json.RawMessage, names map[string]string) (line string, ok bool) {
	server, name, _ := strings.Cut(tool, ".")
	if server == GitHub {
		return githubSentence(name, input), true
	}
	if server != Slack {
		return "", false
	}
	var in struct {
		ChannelID string `json:"channel_id"`
		Query     string `json:"query"`
	}
	_ = json.Unmarshal(input, &in)
	channel := "a channel"
	if name, ok := names[in.ChannelID]; ok {
		channel = "#" + name
	} else if in.ChannelID != "" && !_id.MatchString(in.ChannelID) {
		channel = "#" + strings.TrimPrefix(in.ChannelID, "#")
	}
	switch strings.TrimPrefix(name, "slack_") {
	case "read_channel":
		return "Checking " + channel + "…", true
	case "read_thread":
		return "Reading the thread in " + channel + "…", true
	case "search_public":
		return `Searching Slack for "` + in.Query + `"…`, true
	case "search_channels":
		return "Looking at your channels…", true
	}
	return "", false
}

// SignIn is the line a reply gets for each of these connections, named as their MCP servers are: the
// ones whose sign-in a run's end status reported expired and those ForRun left out as signed out.
// "" when none.
func SignIn(lost []string) string {
	var lines []string
	if slices.Contains(lost, Slack) {
		lines = append(lines, _signedOut)
	}
	if slices.Contains(lost, GitHub) {
		lines = append(lines, _githubSignedOut)
	}
	return strings.Join(lines, "\n\n")
}

// NoSlack is the line for a run of a bot with Slack on that got none of it: its server didn't connect
// (down), or Claude Code has no Slack connector.
func NoSlack(down bool) string {
	if down {
		return _slackDown
	}
	return _slackMissing
}

func (c *Connections) list(slack found) []api.Connection {
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	return []api.Connection{{Name: Slack, Status: slack.status}, c.github()}
}

// slackNow is the last Slack probe. Only before the first one does it wait for a probe. One older
// than _slackTTL, or failed and older than _failedTTL, is returned as it is, and starts a probe that
// nobody waits for.
func (c *Connections) slackNow(ctx context.Context) (found, error) {
	c.mu.Lock()
	slack, probed := c.slack, c.probed
	age := time.Since(c.probedAt)
	stale := age > _slackTTL || (slack.status == api.ConnectionFailed && age > _failedTTL)
	c.mu.Unlock()
	if !probed {
		if _, err := c.probeSlack(ctx); err != nil {
			return found{}, err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.slack, nil
	}
	if stale {
		c.refreshes.DoChan(Slack, c.probe)
	}
	return slack, nil
}

// SlackSignedOut records what a run found: Slack needs a sign-in, though the last probe
// had one or failed.
func (c *Connections) SlackSignedOut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.slack.status != api.ConnectionMissing {
		c.slack.status = api.ConnectionNeedsAuth
	}
}

// recheckSlack probes a Slack last seen signed out or not set up, as the owner may have signed in since:
// the bot would be told it has no Slack while its tools are there. A probe that fails or is slow
// leaves the run what is known.
func (c *Connections) recheckSlack(ctx context.Context) {
	c.mu.Lock()
	out := c.slack.status == api.ConnectionMissing || c.slack.status == api.ConnectionNeedsAuth
	due := c.probed && out && time.Since(c.probedAt) > _recheckTTL
	c.mu.Unlock()
	if !due {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, _recheckLimit)
	defer cancel()
	_, _ = c.probeSlack(ctx)
}

// probeSlack waits for a probe, the one running or a new one, and returns when it started; a caller
// whose ctx ends stops waiting while the probe goes on.
func (c *Connections) probeSlack(ctx context.Context) (started time.Time, err error) {
	select {
	case res := <-c.refreshes.DoChan(Slack, c.probe):
		started, _ = res.Val.(time.Time)
		return started, res.Err
	case <-ctx.Done():
		return time.Time{}, ctx.Err()
	}
}

// probe asks claude for the owner's connectors, on a context of its own that Close ends, and returns
// when it started. A failed probe before the first leaves nothing known; after it, the last config
// stays for the runs and a connector that had a sign-in shows as failed until a probe succeeds.
func (c *Connections) probe() (any, error) {
	c.ghMu.Lock()
	if c.closed {
		c.ghMu.Unlock()
		return nil, errors.New("reef is stopping")
	}
	c.wg.Add(1)
	defer c.wg.Done()
	c.ghMu.Unlock()
	started := time.Now()
	ctx, cancel := context.WithTimeout(c.life, _probeLimit)
	defer cancel()
	slack, err := c.ask(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.probed {
			c.log.Warn("probe connectors", "err", err)
			// A connector Claude Code doesn't have stays missing, and one that is signed out stays so.
			if len(c.slack.config) > 0 && c.slack.status != api.ConnectionNeedsAuth {
				c.slack.status = api.ConnectionFailed
			}
			c.probedAt = started
		}
		return started, err
	}
	c.slack, c.probed, c.probedAt = slack, true, started
	return started, nil
}

// ask is what claude says of the Slack connector.
func (c *Connections) ask(ctx context.Context) (found, error) {
	all, err := engine.Connectors(ctx, c.eng)
	if err != nil {
		return found{}, fmt.Errorf("probe connectors: %w", err)
	}
	slack := found{status: api.ConnectionMissing}
	for _, k := range all {
		if !isSlack(k.Name) || len(k.Config) == 0 {
			continue
		}
		st := status(k.Status)
		// One connector: the first that is connected, else the first.
		if slack.status == api.ConnectionConnected ||
			(slack.status != api.ConnectionMissing && st != api.ConnectionConnected) {
			continue
		}
		slack = found{status: st, config: k.Config}
	}
	return slack, nil
}

// isSlack is true for Claude Code's Slack connector: its name is "slack" or ends in ":slack"
// ("plugin:slack:slack" on a Mac with the plugin).
func isSlack(name string) bool {
	name = strings.ToLower(name)
	return name == Slack || strings.HasSuffix(name, ":"+Slack)
}

// status maps the SDK's connector status to the api's.
func status(sdk string) string {
	switch sdk {
	case "connected":
		return api.ConnectionConnected
	case "needs-auth":
		return api.ConnectionNeedsAuth
	}
	return api.ConnectionFailed
}
