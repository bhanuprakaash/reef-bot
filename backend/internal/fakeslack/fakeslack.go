// Package fakeslack is a fake Slack connector for tests: an MCP server over streamable HTTP, as
// Claude Code's Slack connector is, that the real engine and claude talk to.
//
//	api := fakeapi.New(t)
//	slack := fakeslack.New(t, api, fakeslack.Config{}) // the mock-up's snapshot; Config{Slack: s} for your own
//	r := start(t, home, api)                           // start reefd after New: it finds the connector
//	…
//	slack.Calls()                                      // every tool call, in order
//
// New registers the server in the fake API's CLAUDE_CONFIG_DIR/.claude.json as
// mcpServers["plugin:slack:slack"], the name Claude Code gives the real connector, so product code
// finds it as it would the real one. An existing .claude.json is kept and merged into. NewIn does
// the same in any CLAUDE_CONFIG_DIR, for a test that runs the owner's own claude with no fake API.
// Arrive adds a message while a test runs, as one that came in from someone else.
//
// Tools are named as the real connector's (slack_ prefix) and shaped as the mock-up's fake Slack
// (reef-bot-mock src/tools.ts `slackServer`, `paged`, `show`; fixtures/slack.json): slack_read_channel
// (channel, since, cursor: one JSON message per line, pages of 16k characters cut on line ends),
// slack_read_thread (channel, thread: the root and its replies), slack_search_public (query),
// slack_search_channels, and the connector's own writes, which a bot must never reach:
// slack_send_message (channel_id, message, thread_ts: as the mock-up's `runSend` sends it) and
// slack_add_reaction, and slack_pin_message, which the mock-up's lists name in neither the reads nor
// the writes: a tool Reef has no word on. The names and shapes are the mock-up's and unconfirmed against the real
// connector.
//
// Config.NeedsAuth makes every call a 401 with OAuth metadata, which claude reports as needs-auth:
// a connector whose sign-in expired. Channels are listed in id order.
package fakeslack

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// Name is the connector's name in .claude.json, as Claude Code names the real one.
const Name = "plugin:slack:slack"

const _pageChars = 16_000

var (
	//go:embed testdata/slack.json
	_fixture []byte

	_week      = 7 * 24 * time.Hour
	_mention   = regexp.MustCompile(`<@(\w+)>`)
	_digits    = regexp.MustCompile(`^\d+$`)
	_zoned     = regexp.MustCompile(`(Z|[+-]\d\d:?\d\d)$`)
	_tsLayouts = []string{"2006-01-02T15:04:05", "2006-01-02T15:04"}
)

// Slack is what the fake serves: the mock-up's fixture format.
type Slack struct {
	Anchor   string             `json:"anchor"` // the day the snapshot was written for
	Owner    string             `json:"owner"`  // the user id sends are posted as
	Users    map[string]string  `json:"users"`
	Channels map[string]Channel `json:"channels"` // by id
}

// Channel is a channel or DM. A private one is neither listed, searched nor readable.
type Channel struct {
	Name     string    `json:"name"`
	Private  bool      `json:"private,omitempty"`
	Messages []Message `json:"messages"`
}

// Message is one message; TS is UTC without a zone, "2026-11-24T09:12". Thread is the TS of the
// thread's root when the message is a reply.
type Message struct {
	TS     string `json:"ts"`
	User   string `json:"user"`
	Text   string `json:"text"`
	Thread string `json:"thread,omitempty"`
}

// Config is what a test chooses.
type Config struct {
	// Slack is what the fake serves; the zero value is the mock-up's snapshot, moved to this week.
	Slack Slack
	// NeedsAuth makes the connector one whose sign-in expired.
	NeedsAuth bool
}

// Call is one tool call the fake received.
type Call struct {
	Tool   string          // as listed: "slack_read_channel"
	Input  json.RawMessage // the call's arguments
	Output string          // the text it returned
}

// Server is a running fake Slack.
type Server struct {
	srv *httptest.Server
	dir string // claude's config dir

	mu        sync.Mutex
	needsAuth bool
	slack     Slack
	calls     []Call
}

// Default is the mock-up's snapshot with its timestamps moved to the present.
func Default(t testing.TB) Slack {
	t.Helper()
	s, err := Load(_fixture, time.Now())
	if err != nil {
		t.Fatalf("fakeslack: embedded fixture: %v", err)
	}
	return s
}

// Load reads a fixture and moves every timestamp forward by whole weeks since its anchor, as
// the mock-up's loadSlack does, so a snapshot stays recent and its weekdays stay true.
func Load(data []byte, now time.Time) (Slack, error) {
	var s Slack
	if err := json.Unmarshal(data, &s); err != nil {
		return Slack{}, fmt.Errorf("read fixture: %w", err)
	}
	anchor, err := time.Parse(time.DateOnly, s.Anchor)
	if err != nil {
		return Slack{}, fmt.Errorf("fixture anchor: %w", err)
	}
	shift := max(0, now.Sub(anchor)/_week) * _week
	move := func(ts string) (string, error) {
		t, err := parseTS(ts)
		if err != nil {
			return "", err
		}
		return t.Add(shift).Format("2006-01-02T15:04"), nil
	}
	for id, c := range s.Channels {
		msgs := slices.Clone(c.Messages)
		for i, m := range msgs {
			if msgs[i].TS, err = move(m.TS); err != nil {
				return Slack{}, err
			}
			if m.Thread != "" {
				if msgs[i].Thread, err = move(m.Thread); err != nil {
					return Slack{}, err
				}
			}
		}
		c.Messages = msgs
		s.Channels[id] = c
	}
	return s, nil
}

// New starts a fake Slack that lives until the test ends and registers it for claude in api's
// config dir. Call it before starting reefd.
func New(t testing.TB, api *fakeapi.Server, cfg Config) *Server {
	t.Helper()
	return NewIn(t, api.ConfigDir(), cfg)
}

// NewIn is New for a CLAUDE_CONFIG_DIR of the test's own; dir must exist.
func NewIn(t testing.TB, dir string, cfg Config) *Server {
	t.Helper()
	s := &Server{slack: cfg.Slack, needsAuth: cfg.NeedsAuth, dir: dir}
	if len(s.slack.Channels) == 0 {
		s.slack = Default(t)
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	if err := register(dir, s.URL()); err != nil {
		t.Fatalf("fakeslack: %v", err)
	}
	return s
}

// URL is the MCP endpoint.
func (s *Server) URL() string { return s.srv.URL + "/mcp" }

// SignIn is the owner signing in again in Claude Code: the connector accepts calls, and claude
// forgets that it was rejected, in its needs-auth cache and in its saved OAuth state.
func (s *Server) SignIn(t testing.TB) {
	t.Helper()
	s.mu.Lock()
	s.needsAuth = false
	s.mu.Unlock()
	if err := os.Remove(filepath.Join(s.dir, "mcp-needs-auth-cache.json")); err != nil &&
		!errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fakeslack: %v", err)
	}
	path := filepath.Join(s.dir, ".credentials.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	file := map[string]json.RawMessage{}
	if err == nil {
		err = json.Unmarshal(data, &file)
	}
	if err == nil {
		delete(file, "mcpOAuth")
		data, err = json.Marshal(file)
	}
	if err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		t.Fatalf("fakeslack: %v", err)
	}
}

func (s *Server) signedOut() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.needsAuth
}

// Calls returns every tool call so far, in order.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// Arrive adds m to a channel the fake already has, as a message that came in while the test runs.
func (s *Server) Arrive(channel string, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.slack.Channels[channel]
	if !ok {
		return fmt.Errorf("no channel %q", channel)
	}
	c.Messages = append(slices.Clone(c.Messages), m)
	s.slack.Channels[channel] = c
	return nil
}

// register adds the server to dir/.claude.json, keeping what is there.
func register(dir, url string) error {
	path := filepath.Join(dir, ".claude.json")
	file := map[string]json.RawMessage{}
	servers := map[string]json.RawMessage{}
	switch data, err := os.ReadFile(path); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(data, &file); err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if err := json.Unmarshal(file["mcpServers"], &servers); file["mcpServers"] != nil && err != nil {
			return fmt.Errorf("read mcpServers in %s: %w", path, err)
		}
	}
	servers[Name], _ = json.Marshal(map[string]string{"type": "http", "url": url})
	file["mcpServers"], _ = json.Marshal(servers)
	out, err := json.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}

// rpc is a JSON-RPC request; a notification has no ID.
type rpc struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	base := "http://" + r.Host
	switch {
	case r.URL.Path == "/.well-known/oauth-protected-resource":
		writeJSON(w, map[string]any{"resource": base, "authorization_servers": []string{base}})
	case r.URL.Path == "/.well-known/oauth-authorization-server":
		writeJSON(w, map[string]any{
			"issuer": base, "authorization_endpoint": base + "/authorize",
			"token_endpoint": base + "/token", "registration_endpoint": base + "/register",
			"response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"},
		})
	case r.URL.Path != "/mcp":
		http.NotFound(w, r)
	case s.signedOut():
		w.Header().Set("WWW-Authenticate",
			`Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource"`)
		http.Error(w, "sign in", http.StatusUnauthorized)
	case r.Method != http.MethodPost:
		w.WriteHeader(http.StatusMethodNotAllowed)
	default:
		var req rpc
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mcp(w, req)
	}
}

func (s *Server) mcp(w http.ResponseWriter, req rpc) {
	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted) // a notification
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		result = map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "slack", "version": "1.0.0"},
		}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": _tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &p)
		result = s.call(p.Name, p.Arguments)
	default:
		writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": req.ID,
			"error": map[string]any{"code": -32601, "message": "method not found: " + req.Method}})
		return
	}
	writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}

// shown is one message as a read result shows it: the mock-up's `show`.
type shown struct {
	TS      string `json:"ts"`
	From    string `json:"from"`
	Text    string `json:"text"`
	ReplyTo string `json:"reply_to,omitempty"`
	ID      string `json:"id"` // the conversation: a thread's replies share their root's id
	Link    string `json:"link"`
}

// found is a search hit: a shown message with its channel's name first.
type found struct {
	Channel string `json:"channel"`
	shown
}

func (s *Server) call(tool string, args json.RawMessage) (result map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, Call{Tool: tool, Input: slices.Clone(args)})
	n := len(s.calls) - 1
	defer func() {
		blocks, _ := result["content"].([]map[string]string)
		for _, b := range blocks {
			s.calls[n].Output += b["text"]
		}
	}()
	var in struct {
		Channel   string  `json:"channel"`
		Since     string  `json:"since"`
		Cursor    *string `json:"cursor"`
		Thread    string  `json:"thread"`
		Query     string  `json:"query"`
		ChannelID string  `json:"channel_id"`
		Message   string  `json:"message"`
		ThreadTS  string  `json:"thread_ts"`
	}
	_ = json.Unmarshal(args, &in)
	switch tool {
	case "slack_search_channels":
		type listed struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Messages int    `json:"messages"`
		}
		var out []listed
		for _, id := range s.readable() {
			c := s.slack.Channels[id]
			out = append(out, listed{id, c.Name, len(c.Messages)})
		}
		return text(out)
	case "slack_read_channel":
		return s.readChannel(in.Channel, in.Since, in.Cursor)
	case "slack_read_thread":
		return s.readThread(in.Channel, in.Thread, in.Cursor)
	case "slack_search_public":
		q := strings.ToLower(in.Query)
		var out []found
		for _, id := range s.readable() {
			c := s.slack.Channels[id]
			for _, m := range c.Messages {
				if strings.Contains(strings.ToLower(m.Text), q) ||
					strings.Contains(strings.ToLower(s.name(m.User)), q) {
					out = append(out, found{c.Name, s.show(id, m)})
				}
			}
		}
		if len(out) == 0 {
			return text("no messages match")
		}
		return text(out)
	case "slack_send_message":
		return s.post(in.ChannelID, in.Message, in.ThreadTS)
	case "slack_add_reaction", "slack_pin_message":
		return text(map[string]any{"ok": true})
	}
	return fail("unknown tool " + tool)
}

// readable is the ids of the channels the fake lists, in id order.
func (s *Server) readable() []string {
	var ids []string
	for id, c := range s.slack.Channels {
		if !c.Private {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// channel finds a channel by id or by name, with or without #; errors worded as the mock-up's, which
// copies real Slack's "execution_failed: channel_not_found".
func (s *Server) channel(ref string) (string, Channel, map[string]any) {
	for id, c := range s.slack.Channels {
		if id == ref || c.Name == strings.TrimPrefix(ref, "#") {
			if c.Private {
				return "", Channel{}, fail("execution_failed: not_in_channel: " + c.Name +
					" is private and you're not a member")
			}
			return id, c, nil
		}
	}
	return "", Channel{}, fail("execution_failed: channel_not_found: " + ref)
}

func (s *Server) readChannel(ref, since string, cursor *string) map[string]any {
	var from time.Time
	if since != "" {
		t, ok := parseSince(since)
		if !ok {
			return fail(`can't read since "` + since + `": use an ISO date or datetime`)
		}
		from = t
	}
	id, c, errResult := s.channel(ref)
	if errResult != nil {
		return errResult
	}
	var lines []string
	for _, m := range c.Messages {
		if t, _ := parseTS(m.TS); !t.Before(from) {
			lines = append(lines, line(s.show(id, m)))
		}
	}
	return paged(orEmpty(lines), cursor)
}

func (s *Server) readThread(ref, thread string, cursor *string) map[string]any {
	id, c, errResult := s.channel(ref)
	if errResult != nil {
		return errResult
	}
	var lines []string
	for _, m := range c.Messages {
		if (m.TS == thread && m.Thread == "") || m.Thread == thread {
			lines = append(lines, line(s.show(id, m)))
		}
	}
	if len(lines) == 0 {
		return fail("execution_failed: thread_not_found: " + thread)
	}
	return paged(strings.Join(lines, "\n"), cursor)
}

// post is the connector's own send: the message lands in the channel as the owner's.
func (s *Server) post(channel, body, thread string) map[string]any {
	for id, c := range s.slack.Channels {
		if id != channel && c.Name != strings.TrimPrefix(channel, "#") {
			continue
		}
		// To the second: two messages in one minute must not share a link.
		ts := time.Now().UTC().Format("2006-01-02T15:04:05")
		c.Messages = append(slices.Clone(c.Messages),
			Message{TS: ts, User: s.slack.Owner, Text: body, Thread: thread})
		s.slack.Channels[id] = c
		return text(map[string]any{"ok": true, "channel": c.Name, "ts": ts, "sent_text": body,
			"link": link(id, ts)})
	}
	return fail("channel_not_found: " + channel)
}

func (s *Server) name(user string) string {
	if n, ok := s.slack.Users[user]; ok {
		return n
	}
	return user
}

func (s *Server) show(channel string, m Message) shown {
	root := m.Thread
	if root == "" {
		root = m.TS
	}
	return shown{
		TS: m.TS, From: s.name(m.User), ReplyTo: m.Thread, ID: "slack:" + channel + ":" + root,
		Text: _mention.ReplaceAllStringFunc(m.Text, func(mention string) string {
			return "@" + s.name(_mention.FindStringSubmatch(mention)[1])
		}),
		Link: link(channel, m.TS),
	}
}

// link is shaped like real Slack links (epoch seconds and 6 digits), not like a date a model might
// "fix".
func link(channel, ts string) string {
	t, _ := parseTS(ts)
	return "https://fake.slack/archives/" + channel + "/p" + strconv.FormatInt(t.Unix(), 10) + "000100"
}

func parseTS(ts string) (time.Time, error) {
	for _, layout := range _tsLayouts {
		if t, err := time.Parse(layout, ts); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("timestamp %q: want 2026-11-24T09:12", ts)
}

// parseSince reads an ISO date or datetime; one without a zone is UTC, like the timestamps.
func parseSince(since string) (time.Time, bool) {
	if !strings.Contains(since, "T") {
		t, err := time.Parse(time.DateOnly, since)
		return t, err == nil
	}
	if _zoned.MatchString(since) {
		t, err := time.Parse(time.RFC3339, since)
		return t, err == nil
	}
	t, err := parseTS(since)
	return t, err == nil
}

// paged is body as the result of a read: the mock-up's `paged`. One page, cut on a line end (a line
// longer than a page is cut at the page size), then a paging line; a body that fits one page is
// returned as it is. The cursor is a character offset as a string.
func paged(body string, cursor *string) map[string]any {
	chars := []rune(body)
	start := 0
	if cursor != nil {
		n, err := strconv.Atoi(*cursor)
		if err != nil || !_digits.MatchString(*cursor) || n > len(chars) || (n > 0 && n == len(chars)) {
			return fail(`bad cursor "` + *cursor + `": use the next_cursor of the last page`)
		}
		start = n
	}
	end := min(len(chars), start+_pageChars)
	if end < len(chars) {
		for i := end - 1; i >= start; i-- {
			if chars[i] == '\n' {
				end = i + 1
				break
			}
		}
	}
	page := string(chars[start:end])
	if page == body {
		return text(body)
	}
	var b strings.Builder
	b.WriteString(page)
	if !strings.HasSuffix(page, "\n") {
		b.WriteString("\n")
	}
	if end < len(chars) {
		b.WriteString("More follows: call this tool again with `cursor` set to next_cursor to read the rest.\n")
		fmt.Fprintf(&b, `paging: {"has_more":true,"next_cursor":"%d","total_chars":%d}`, end, len(chars))
	} else {
		fmt.Fprintf(&b, `paging: {"has_more":false,"total_chars":%d}`, len(chars))
	}
	return text(b.String())
}

func orEmpty(lines []string) string {
	if len(lines) == 0 {
		return "[]"
	}
	return strings.Join(lines, "\n")
}

// line is v as one line of JSON, so a page cut on a line end never splits a message.
func line(v any) string { return strings.TrimSuffix(encode(v, ""), "\n") }

// text is a tool result: a string as it is, anything else as indented JSON.
func text(v any) map[string]any {
	body, ok := v.(string)
	if !ok {
		body = strings.TrimSuffix(encode(v, "  "), "\n")
	}
	return map[string]any{"content": []map[string]string{{"type": "text", "text": body}}}
}

func fail(message string) map[string]any {
	r := text(message)
	r["isError"] = true
	return r
}

// encode writes v as JSON the way JavaScript does: no escaped <, > or &.
func encode(v any, indent string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	_ = enc.Encode(v)
	return b.String()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

const _cursor = `{"type":"string","description":"next_cursor from the previous page, to read the rest"}`

var _tools = []tool{
	{"slack_search_channels", "List the Slack channels and DMs you can read.",
		json.RawMessage(`{"type":"object","properties":{}}`)},
	{"slack_read_channel", "Read messages in a channel or DM, oldest first. `since` is an ISO date or datetime.",
		json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string",` +
			`"description":"channel id or name, e.g. eng"},"since":{"type":"string"},` +
			`"cursor":` + _cursor + `},"required":["channel"]}`)},
	{"slack_read_thread", "Read a thread: its first message and the replies, oldest first.",
		json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string",` +
			`"description":"channel id or name, e.g. eng"},"thread":{"type":"string",` +
			`"description":"ts of the thread's first message"},"cursor":` + _cursor +
			`},"required":["channel","thread"]}`)},
	{"slack_search_public", "Search all readable messages for a word or phrase.",
		json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`)},
	{"slack_send_message", "Post a message to a channel, or a DM to a user.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"message":{"type":"string"},"thread_ts":{"type":"string",` +
			`"description":"ts of the message to reply to in a thread"}},"required":["channel_id","message"]}`)},
	{"slack_pin_message", "Pin a message to its channel.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"timestamp":{"type":"string"}},"required":["channel_id","timestamp"]}`)},
	{"slack_add_reaction", "Add an emoji reaction to a message.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"timestamp":{"type":"string"},"name":{"type":"string"}},"required":["channel_id","timestamp","name"]}`)},
}
