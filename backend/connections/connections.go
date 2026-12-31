// Package connections keeps the owner's sign-ins and says what a bot with one turned on gets: its
// MCP server, which of its tools the model may use, and its status sentences. Reef provides both
// connections: it signs the owner in and keeps the token (slack.go, github.go; tokens.go is what
// they share).
package connections

import (
	"bytes"
	"context"
	"encoding/json"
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
	"reefbot/protocol"
)

// Slack is the name of the Slack connection, and of the MCP server a run gets for it: its tools are
// mcp__slack__<tool>.
const Slack = "slack"

// All are the connections, by the name their tools carry: mcp__<name>__<tool>. Every tool of one is
// an outside read, flagged under its name, which is also a store read kind.
var All = []string{Slack, GitHub}

const (
	_signedOut       = "Slack isn't signed in: sign in under Settings › Connections."
	_githubSignedOut = "GitHub's sign-in expired: sign in again in Settings › Connections."
	// SlackDown is the line for a run of a signed-in bot with Slack on that got none of it.
	SlackDown = "Couldn't reach Slack: this reply has nothing from it."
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

// Connections keeps the owner's sign-ins under home.
type Connections struct {
	home string
	http *http.Client
	log  *slog.Logger

	mu           sync.Mutex // held to read or write a sign-in's record and state, never across a request
	signing      *signing   // GitHub's device-flow sign-in in progress, nil when none
	signInError  string     // why GitHub's latest sign-in failed
	slackSigning *slackSigning
	slackError   string // why Slack's latest sign-in failed
	closed       bool
	wg           sync.WaitGroup     // GitHub's sign-in goroutine and a token refresh in flight
	refreshes    singleflight.Group // token refreshes by connection, so callers share one
}

// New returns Connections that keep the sign-ins for home.
func New(home string, log *slog.Logger) *Connections {
	return &Connections{home: home, http: &http.Client{Timeout: 30 * time.Second}, log: log}
}

// List returns the connections as they stand.
func (c *Connections) List() []api.Connection {
	c.mu.Lock()
	defer c.mu.Unlock()
	return []api.Connection{c.slack(), c.github()}
}

// Statuses are the connections' statuses by name, as a run has them. One that is signing in again
// still has its token, so it is connected.
func (c *Connections) Statuses() map[string]string {
	all := map[string]string{}
	for _, conn := range c.List() {
		all[conn.Name] = conn.Status
	}
	if all[GitHub] == api.ConnectionSigningIn {
		if rec, err := ReadGitHub(c.home); err == nil && rec.AccessToken != "" {
			all[GitHub] = api.ConnectionConnected
		}
	}
	if all[Slack] == api.ConnectionSigningIn {
		if rec, err := ReadSlack(c.home); err == nil && rec.AccessToken != "" {
			all[Slack] = api.ConnectionConnected
		}
	}
	return all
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
	switch name {
	case Slack:
		return c.SlackRejected(ctx, token)
	case GitHub:
		return c.GitHubRejected(ctx, token)
	}
	return false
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
	// MCPServers are the servers claude connects to itself, by the name their tools carry.
	MCPServers map[string]json.RawMessage
	// Disallowed are those servers' tools hidden from the model.
	Disallowed []string
	// GitHub are the GitHub tools the model may use, as mcp__github__<tool>: those of the bot's
	// groups, when the run has GitHub's server.
	GitHub []string
	// Tokens are the tokens the run's servers got, by connection name; one with no token has none.
	Tokens map[string]string
	// SignedOut are the connections that are on and have no usable sign-in, so the run has no
	// server for them.
	SignedOut []string
	// SlackUser is the owner's Slack user id, "" when the run has no Slack or the sign-in kept none.
	SlackUser string
}

// ForRun returns what a run of a bot with these connections turned on adds. A connection with no
// usable sign-in adds nothing and is in SignedOut. GitHub is added from its groups among names.
func (c *Connections) ForRun(ctx context.Context, names []string) Run {
	var run Run
	if slices.Contains(names, Slack) {
		c.addSlack(ctx, &run)
	}
	if slices.Contains(names, GitHub) {
		c.addGitHub(ctx, names, &run)
	}
	return run
}

// add gives the run a connection's server, with the token its config holds.
func (r *Run) add(name, token string, config map[string]any) {
	if r.MCPServers == nil {
		r.MCPServers, r.Tokens = map[string]json.RawMessage{}, map[string]string{}
	}
	r.MCPServers[name], _ = json.Marshal(config)
	r.Tokens[name] = token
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

// Names reads the channels a Slack tool result names, as name by id ("C0ENG": "eng"). reefd asks
// Slack for no names: the server's own results are where a name meets its id.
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
