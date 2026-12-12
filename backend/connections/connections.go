// Package connections finds the connectors in the owner's Claude Code and says what a bot with one
// turned on gets: its MCP server, which of its tools the model may use, and its status sentences.
// Slack is borrowed: Claude Code's own Slack connector, which keeps its sign-in. GitHub is provided:
// Reef signs the owner in and keeps the token (github.go).
package connections

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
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
)

var (
	// _reads are the Slack tools a bot may use. A Slack tool not in it is denied.
	_reads = prefixed("read_channel read_thread read_canvas read_file read_list read_list_comments " +
		"read_user_profile search_channels search_emojis search_public search_public_and_private " +
		"search_users list_user_channels list_channel_members get_reactions")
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

// Connections probes the owner's connectors once, when first needed, and remembers the answer until
// Refresh.
type Connections struct {
	eng  engine.Config
	home string
	http *http.Client
	log  *slog.Logger

	mu     sync.Mutex // held while probing, so concurrent first uses probe once
	probed bool
	slack  found

	ghMu        sync.Mutex // held to read or write the GitHub record and the sign-in state, never across a request
	signing     *signing   // the device-flow sign-in in progress, nil when none
	signInError string     // why the latest sign-in failed
	closed      bool
	wg          sync.WaitGroup     // the sign-in's goroutine and a token refresh in flight
	refreshes   singleflight.Group // token refreshes by provider, so callers share one
}

// found is the Slack connector as last probed.
type found struct {
	status string          // an api.Connection status
	config json.RawMessage // the SDK's config with alwaysLoad, which may carry sign-in headers
}

// New returns Connections that probe through engines started from eng, and keep GitHub's sign-in
// for home.
func New(eng engine.Config, home string, log *slog.Logger) *Connections {
	return &Connections{eng: eng, home: home, http: &http.Client{Timeout: 30 * time.Second}, log: log}
}

// List returns the connections as last probed, probing first if none was.
func (c *Connections) List(ctx context.Context) ([]api.Connection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.probed {
		if err := c.probe(ctx); err != nil {
			return nil, err
		}
	}
	return c.list(), nil
}

// SlackFailed lists the connections when Slack couldn't be probed: Slack failed with why, GitHub as
// it stands.
func (c *Connections) SlackFailed(why string) []api.Connection {
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	return []api.Connection{{Name: Slack, Status: api.ConnectionFailed, Error: why}, c.github()}
}

// Refresh probes again, after the owner signed in in Claude Code.
func (c *Connections) Refresh(ctx context.Context) ([]api.Connection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.probe(ctx); err != nil {
		return nil, err
	}
	return c.list(), nil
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
		if err := c.addSlack(ctx, &run); err != nil {
			return Run{}, err
		}
	}
	if slices.Contains(names, GitHub) {
		c.addGitHub(ctx, names, &run)
	}
	return run, nil
}

func (c *Connections) addSlack(ctx context.Context, run *Run) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.probed {
		if err := c.probe(ctx); err != nil {
			return err
		}
	}
	if c.slack.status != api.ConnectionMissing {
		run.MCPServers = map[string]json.RawMessage{Slack: c.slack.config}
		run.Disallowed = slices.Clone(_writes)
	}
	return nil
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
// ones a run's init reported needing sign-in and those ForRun left out as signed out. "" when none.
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

func (c *Connections) list() []api.Connection {
	c.ghMu.Lock()
	defer c.ghMu.Unlock()
	return []api.Connection{{Name: Slack, Status: c.slack.status}, c.github()}
}

// probe asks claude for the owner's connectors; mu is held. A failed probe changes nothing.
func (c *Connections) probe(ctx context.Context) error {
	all, err := engine.Connectors(ctx, c.eng)
	if err != nil {
		return fmt.Errorf("probe connectors: %w", err)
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
		config, err := alwaysLoad(k.Config)
		if err != nil {
			return fmt.Errorf("connector %s: %w", k.Name, err)
		}
		slack = found{status: st, config: config}
	}
	c.slack, c.probed = slack, true
	return nil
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

// alwaysLoad adds alwaysLoad to a config: its tools must be in the prompt, not behind tool search.
func alwaysLoad(config json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(config, &fields); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	fields["alwaysLoad"] = json.RawMessage("true")
	return json.Marshal(fields)
}
