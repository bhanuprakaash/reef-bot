// Package fakeslack is a fake Slack connector for tests: an MCP server over streamable HTTP, as
// Claude Code's Slack connector is, that the real engine and claude talk to.
//
//	api := fakeapi.New(t)
//	slack := fakeslack.New(t, api, fakeslack.Config{}) // the default snapshot; Config{Slack: s} for your own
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
// Tools are named and shaped as the real connector's, as captured from it on 2026-12-04: every
// result is one text block holding a JSON object of strings. slack_read_channel (channel_id, oldest,
// limit, cursor: newest first, 100 messages a page by default, the next page's cursor in
// pagination_info),
// slack_read_thread (channel_id, message_ts: the parent and its replies), slack_search_public (query,
// after: a Unix time) and slack_search_channels (query), and the connector's own writes, which a bot must never reach:
// slack_send_message (channel_id, which may be a user's id to DM them, message, thread_ts: answers
// {message_link, message_context}) and
// slack_add_reaction (channel_id, message_ts, emoji). A message's ts is Slack's "seconds.micros".
// The fake also resolves a channel's name where the connector wants its id. Not captured, so
// invented: the wording of a channel's cursor sentence and a thread's last one, add_reaction's
// result, and slack_pin_message, a tool Reef has no word on, which is there so the "denied" path
// can be tested. The connector's other writes are listed by name with an open schema (Writes has
// all 15), so a test can see that none reaches the model. A channel in slack_search_channels has no creator or date: the fixture has none.
//
// Config.NeedsAuth makes every call a 401 with OAuth metadata, which claude reports as needs-auth:
// a connector whose sign-in expired. On macOS claude keeps that state in the login Keychain, in an
// entry named for the config dir: SignIn clears it and the test's end removes it. RecordKeychain
// lists it too, and the next ForgetLeftovers removes it when the test was killed first. Channels are
// listed in id order.
package fakeslack

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// Name is the connector's name in .claude.json, as Claude Code names the real one.
const Name = "plugin:slack:slack"

const (
	_pageSize = 100 // most messages in a channel read, and its default
	// _keychainNotFound is the exit code of `security` for an entry that isn't there.
	_keychainNotFound = 44
)

var (
	//go:embed testdata/slack.json
	_fixture []byte

	_week      = 7 * 24 * time.Hour
	_mention   = regexp.MustCompile(`<@(\w+)>`)
	_tsLayouts = []string{"2006-01-02T15:04:05", "2006-01-02T15:04"}
)

// Slack is what the fake serves.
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

// Message is one message; TS is UTC without a zone, "2026-11-24T09:12", and is served as Slack's
// ts (see Channel.TS). Thread is the TS of the thread's root when the message is a reply.
type Message struct {
	TS     string `json:"ts"`
	User   string `json:"user"`
	Text   string `json:"text"`
	Thread string `json:"thread,omitempty"`
}

// TS is the ts the connector serves for message i: Slack's "seconds.micros". The micros are the
// message's place in the channel, so two messages in one second have two ts.
func (c Channel) TS(i int) string {
	t, _ := parseTS(c.Messages[i].TS)
	return fmt.Sprintf("%d.%06d", t.Unix(), 100+i)
}

// root is the place of message i's thread root, i itself when it isn't a reply, or -1.
func (c Channel) root(i int) int {
	if c.Messages[i].Thread == "" {
		return i
	}
	return slices.IndexFunc(c.Messages, func(m Message) bool { return m.TS == c.Messages[i].Thread && m.Thread == "" })
}

// Config is what a test chooses.
type Config struct {
	// Slack is what the fake serves; the zero value is the default snapshot, moved to this week.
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

// Default is the bundled snapshot with its timestamps moved to the present.
func Default(t testing.TB) Slack {
	t.Helper()
	s, err := Load(_fixture, time.Now())
	if err != nil {
		t.Fatalf("fakeslack: embedded fixture: %v", err)
	}
	return s
}

// Load reads a fixture and moves every timestamp forward by whole weeks since its anchor,
// so a snapshot stays recent and its weekdays stay true.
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
	if runtime.GOOS == "darwin" {
		t.Logf("fakeslack: this config dir's Keychain service is %q", keychainService(dir))
		RecordKeychain(t, keychainService(dir), "")
		t.Cleanup(func() { forgetKeychain(t, dir) })
	}
	if err := register(dir, s.URL()); err != nil {
		t.Fatalf("fakeslack: %v", err)
	}
	return s
}

// URL is the MCP endpoint.
func (s *Server) URL() string { return s.srv.URL + "/mcp" }

// Stop takes the connector down: it refuses connections from now on, as one whose server is gone,
// which claude reports as not connected.
func (s *Server) Stop() { s.srv.Close() }

// SignOut is the connector's sign-in expiring: it rejects every call from now on.
func (s *Server) SignOut() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.needsAuth = true
}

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
	if runtime.GOOS == "darwin" {
		forgetKeychain(t, s.dir)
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

// keychainService is the login Keychain entry claude keeps for a config dir on macOS: its
// credentials and MCP OAuth state, under "Claude Code-credentials-" and the first 8 hex digits of the
// SHA-256 of the path as claude is given it.
func keychainService(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return "Claude Code-credentials-" + hex.EncodeToString(sum[:4])
}

// forgetKeychain deletes the one entry of dir's service. It never matches by pattern: the entry
// without a suffix is the owner's own login.
func forgetKeychain(t testing.TB, dir string) {
	t.Helper()
	if err := deleteKeychain(keychainService(dir), ""); err != nil {
		t.Errorf("fakeslack: %v", err)
	}
}

// deleteKeychain deletes the login Keychain entry of service and account, of service alone when
// account is "". One that isn't there is no error.
func deleteKeychain(service, account string) error {
	args := []string{"delete-generic-password", "-s", service}
	if account != "" {
		args = append(args, "-a", account)
	}
	out, err := exec.Command("security", args...).CombinedOutput()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != _keychainNotFound) {
		return fmt.Errorf("delete Keychain entry %q %q: %w: %s", service, account, err, out)
	}
	return nil
}

// leftovers is where RecordKeychain lists entries: in this checkout, one file per test process.
func leftovers() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", ".dev", "test", "keychain")
}

// RecordKeychain lists a login Keychain entry the test makes, so that when the test process is
// killed before its cleanup runs, the next ForgetLeftovers deletes it. account "" is any account.
func RecordKeychain(t testing.TB, service, account string) {
	t.Helper()
	err := os.MkdirAll(leftovers(), 0o700)
	var f *os.File
	if err == nil {
		f, err = os.OpenFile(filepath.Join(leftovers(), strconv.Itoa(os.Getpid())),
			os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	}
	if err == nil {
		_, err = fmt.Fprintf(f, "%s\t%s\n", service, account)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		t.Fatalf("fakeslack: %v", err)
	}
}

// ForgetLeftovers deletes the entries RecordKeychain listed for test processes that have exited,
// then their lists. A process that still runs keeps its entries and its list.
func ForgetLeftovers() error {
	files, err := os.ReadDir(leftovers())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, f := range files {
		if pid, err := strconv.Atoi(f.Name()); err != nil || syscall.Kill(pid, 0) != syscall.ESRCH {
			continue
		}
		path := filepath.Join(leftovers(), f.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(data)) {
			// A line cut short could name the owner's own entry, so only whole lines count.
			line, whole := strings.CutSuffix(line, "\n")
			service, account, tab := strings.Cut(line, "\t")
			if !whole || !tab || service == "" {
				continue
			}
			if err := deleteKeychain(service, account); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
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

// Leave makes every channel private, so a read or a send to any of them is refused. A DM to a user
// with no DM channel yet makes a new one, which is not private.
func (s *Server) Leave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.slack.Channels {
		c.Private = true
		s.slack.Channels[id] = c
	}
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
		result = map[string]any{"tools": slices.Concat(_tools, writeTools())}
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

// output is a tool result's JSON object: the text, then pagination_info.
type output struct {
	Messages       string `json:"messages,omitempty"`
	Results        string `json:"results,omitempty"`
	PaginationInfo string `json:"pagination_info"`
}

// sent is slack_send_message's result.
type sent struct {
	Link    string      `json:"message_link"`
	Context sentContext `json:"message_context"`
}

type sentContext struct {
	TS        string `json:"message_ts"`
	ChannelID string `json:"channel_id"`
}

const _endOfResults = "End of results - No more pages available.\n"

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
		ChannelID string `json:"channel_id"`
		MessageTS string `json:"message_ts"`
		Oldest    string `json:"oldest"`
		Limit     int    `json:"limit"`
		Cursor    string `json:"cursor"`
		Query     string `json:"query"`
		After     string `json:"after"`
		Message   string `json:"message"`
		ThreadTS  string `json:"thread_ts"`
	}
	_ = json.Unmarshal(args, &in)
	switch tool {
	case "slack_search_channels":
		return s.searchChannels(in.Query)
	case "slack_read_channel":
		return s.readChannel(in.ChannelID, in.Oldest, in.Cursor, in.Limit)
	case "slack_read_thread":
		return s.readThread(in.ChannelID, in.MessageTS)
	case "slack_search_public":
		return s.searchPublic(in.Query, in.After)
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

// channel finds a channel by id or by name, with or without #; errors copy
// real Slack's "execution_failed: channel_not_found".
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

func (s *Server) searchChannels(query string) map[string]any {
	q := strings.ToLower(strings.TrimPrefix(query, "#"))
	var b strings.Builder
	n := 0
	for _, id := range s.readable() {
		c := s.slack.Channels[id]
		if !strings.Contains(strings.ToLower(c.Name), q) {
			continue
		}
		kind := "public_channel"
		if strings.HasPrefix(id, "D") {
			kind = "im"
		}
		n++
		fmt.Fprintf(&b, "%d. #%s (%s) - %s - Not Archived\n", n, c.Name, id, kind)
	}
	return found(query, "Channels", n, b.String())
}

// searchPublic finds messages holding the query's words, as one phrase. As real Slack, an
// after:YYYY-MM-DD in the query keeps messages from the next day on, any other after: (a Unix time)
// finds nothing, and after, the parameter, is a Unix time.
func (s *Server) searchPublic(query, after string) map[string]any {
	var from time.Time
	if sec, err := strconv.ParseInt(after, 10, 64); err == nil {
		from = time.Unix(sec, 0)
	}
	var words []string
	for _, w := range strings.Fields(query) {
		date, ok := strings.CutPrefix(w, "after:")
		if !ok {
			words = append(words, w)
			continue
		}
		day, err := time.Parse(time.DateOnly, date)
		if err != nil {
			return found(query, "Messages", 0, "")
		}
		from = day.AddDate(0, 0, 1)
	}
	q := strings.ToLower(strings.Join(words, " "))
	var hits []string
	for _, id := range s.readable() {
		c := s.slack.Channels[id]
		for i, m := range c.Messages {
			if at, _ := parseTS(m.TS); at.Before(from) {
				continue
			}
			if !strings.Contains(strings.ToLower(m.Text), q) &&
				!strings.Contains(strings.ToLower(s.name(m.User)), q) {
				continue
			}
			hits = append(hits, fmt.Sprintf("Channel: #%s (ID: %s)\nFrom: %s \nTime: %s\nMessage_ts: %s\n"+
				"Permalink: [link](%s)\nText: \n%s\n\n---\n\n",
				c.Name, id, s.who(m.User), clock(m.TS), c.TS(i), link(id, c.TS(i)), s.quote(m.Text)))
		}
	}
	var b strings.Builder
	for i, h := range hits {
		fmt.Fprintf(&b, "### Result %d of %d\n%s", i+1, len(hits), h)
	}
	return found(query, "Messages", len(hits), b.String())
}

// found is a search result: n hits under heading, or the connector's no-hits text.
func found(query, heading string, n int, hits string) map[string]any {
	body := "# Search Results for: " + query + "\n\n"
	if n == 0 {
		return text(output{Results: body + "No results found.\n", PaginationInfo: _endOfResults})
	}
	return text(output{
		Results:        body + fmt.Sprintf("## %s (%d results)\n", heading, n) + hits,
		PaginationInfo: _endOfResults,
	})
}

func (s *Server) readChannel(ref, oldest, cursor string, limit int) map[string]any {
	var from time.Time
	if oldest != "" {
		sec, _, _ := strings.Cut(oldest, ".")
		n, err := strconv.ParseInt(sec, 10, 64)
		if err != nil {
			return fail(`invalid oldest "` + oldest + `": want a ts like 1764000000.000100`)
		}
		from = time.Unix(n, 0)
	}
	id, c, errResult := s.channel(ref)
	if errResult != nil {
		return errResult
	}
	var order []int // newest first
	for i, m := range c.Messages {
		if t, _ := parseTS(m.TS); !t.Before(from) {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		ta, _ := parseTS(c.Messages[a].TS)
		tb, _ := parseTS(c.Messages[b].TS)
		return cmp.Or(tb.Compare(ta), b-a)
	})
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 || n > len(order) {
			return fail(`invalid_cursor: "` + cursor + `"`)
		}
		start = n
	}
	if limit < 1 || limit > _pageSize {
		limit = _pageSize
	}
	end := min(len(order), start+limit)
	var b strings.Builder
	fmt.Fprintf(&b, "Channel: #%s (%s)\n\n", c.Name, id)
	for _, i := range order[start:end] {
		m := c.Messages[i]
		fmt.Fprintf(&b, "=== Message from %s at %s === \nMessage TS: %s\n%s\n\n",
			s.who(m.User), clock(m.TS), c.TS(i), s.quote(m.Text))
	}
	more := "There are no more messages available.\n"
	if end < len(order) {
		more = fmt.Sprintf("There are more messages available. To view the next page, use cursor: `%d`\n", end)
	}
	return text(output{Messages: b.String(), PaginationInfo: more})
}

func (s *Server) readThread(ref, ts string) map[string]any {
	_, c, errResult := s.channel(ref)
	if errResult != nil {
		return errResult
	}
	at := -1
	for i := range c.Messages {
		if c.TS(i) == ts {
			at = i
		}
	}
	root := -1
	if at >= 0 {
		root = c.root(at)
	}
	if root < 0 {
		return fail("execution_failed: thread_not_found: " + ts)
	}
	var replies []int
	for i, m := range c.Messages {
		if i != root && m.Thread == c.Messages[root].TS {
			replies = append(replies, i)
		}
	}
	var b strings.Builder
	p := c.Messages[root]
	fmt.Fprintf(&b, "=== THREAD PARENT MESSAGE ===\nFrom: %s\nTime: %s\nMessage TS: %s\n%s\n\n"+
		"=== THREAD REPLIES (%d total) ===\n\n", s.who(p.User), clock(p.TS), c.TS(root), s.quote(p.Text), len(replies))
	for k, i := range replies {
		m := c.Messages[i]
		fmt.Fprintf(&b, "--- Reply %d of %d ---\nFrom: %s\nTime: %s\nMessage TS: %s\n%s\n\n",
			k+1, len(replies), s.who(m.User), clock(m.TS), c.TS(i), s.quote(m.Text))
	}
	return text(output{Messages: b.String(), PaginationInfo: "There are no more messages in this thread.\n"})
}

// post is the connector's own send: the message lands in the channel as the owner's. A thread_ts
// that is the ts of a message here puts the message in that message's thread; any other is kept. A
// channel_id that is a user's id sends a DM to that user, as the connector does.
func (s *Server) post(channel, body, thread string) map[string]any {
	if _, ok := s.slack.Users[channel]; ok && channel != s.slack.Owner {
		channel = s.dm(channel)
	}
	id, c, errResult := s.channel(channel)
	if errResult != nil {
		return errResult
	}
	for i := range c.Messages {
		if root := c.root(i); c.TS(i) == thread && root >= 0 {
			thread = c.Messages[root].TS
		}
	}
	// To the second: two messages in one minute must not share a ts.
	ts := time.Now().UTC().Format("2006-01-02T15:04:05")
	c.Messages = append(slices.Clone(c.Messages), Message{TS: ts, User: s.slack.Owner, Text: body, Thread: thread})
	s.slack.Channels[id] = c
	served := c.TS(len(c.Messages) - 1)
	return text(sent{Link: link(id, served), Context: sentContext{TS: served, ChannelID: id}})
}

// dm is the id of the DM channel with user: the fixture's, or a new one when it has none.
func (s *Server) dm(user string) string {
	for id, c := range s.slack.Channels {
		if strings.HasPrefix(id, "D") && slices.ContainsFunc(c.Messages, func(m Message) bool { return m.User == user }) {
			return id
		}
	}
	id := "D" + strings.TrimPrefix(user, "U")
	s.slack.Channels[id] = Channel{Name: "dm-" + strings.ReplaceAll(strings.ToLower(s.name(user)), " ", "-")}
	return id
}

func (s *Server) name(user string) string {
	if n, ok := s.slack.Users[user]; ok {
		return n
	}
	return user
}

// who is a user as the connector writes one: "Sam Lee <sam.lee@example.com> (U_SAM)".
func (s *Server) who(user string) string {
	n := s.name(user)
	return fmt.Sprintf("%s <%s@example.com> (%s)", n, strings.ToLower(strings.ReplaceAll(n, " ", ".")), user)
}

// quote is a message's text as a read shows it: mentions by name, every line after "> ".
func (s *Server) quote(body string) string {
	body = _mention.ReplaceAllStringFunc(body, func(mention string) string {
		return "@" + s.name(_mention.FindStringSubmatch(mention)[1])
	})
	return "> " + strings.ReplaceAll(body, "\n", "\n> ")
}

func clock(ts string) string {
	t, _ := parseTS(ts)
	return t.Format("2006-01-02 15:04:05") + " UTC"
}

// link is shaped like real Slack links: the ts without its dot.
func link(channel, ts string) string {
	return "https://example.slack.com/archives/" + channel + "/p" + strings.Replace(ts, ".", "", 1)
}

func parseTS(ts string) (time.Time, error) {
	for _, layout := range _tsLayouts {
		if t, err := time.Parse(layout, ts); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("timestamp %q: want 2026-11-24T09:12", ts)
}

// text is a tool result: a string as it is, anything else as JSON.
func text(v any) map[string]any {
	body, ok := v.(string)
	if !ok {
		body = strings.TrimSuffix(encode(v), "\n")
	}
	return map[string]any{"content": []map[string]string{{"type": "text", "text": body}}}
}

func fail(message string) map[string]any {
	r := text(message)
	r["isError"] = true
	return r
}

// encode writes v as JSON the way JavaScript does: no escaped <, > or &.
func encode(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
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

// Writes are the names of the connector's write tools, without the "slack_" the connector gives each.
var Writes = strings.Fields("send_message send_message_draft schedule_message add_reaction add_list_comment " +
	"add_list_record create_canvas create_conversation create_list update_canvas update_list " +
	"update_list_comment update_list_record get_file_upload_url complete_file_upload")

// writeTools is a tool for each write that _tools doesn't have.
func writeTools() []tool {
	var tools []tool
	for _, w := range Writes {
		if !slices.ContainsFunc(_tools, func(t tool) bool { return t.Name == "slack_"+w }) {
			tools = append(tools, tool{"slack_" + w, "A write.", json.RawMessage(`{"type":"object"}`)})
		}
	}
	return tools
}

var _tools = []tool{
	{"slack_search_channels", "Find channels and DMs by name.",
		json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`)},
	{"slack_read_channel", "Read messages in a channel or DM, newest first, 100 to a page.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"oldest":{"type":"string","description":"ts; only messages from then on"},` +
			`"limit":{"type":"integer","description":"1-100, default 100"},` +
			`"cursor":{"type":"string","description":"from the previous page's pagination_info"}},` +
			`"required":["channel_id"]}`)},
	{"slack_read_thread", "Read a thread: its first message and the replies, oldest first.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"message_ts":{"type":"string","description":"ts of a message in the thread"}},` +
			`"required":["channel_id","message_ts"]}`)},
	{"slack_search_public", "Search all readable messages for a word or phrase. Keyword search: no boolean operators.",
		json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},` +
			`"after":{"type":"string","description":"Unix time; only messages after it"}},"required":["query"]}`)},
	{"slack_send_message", "Post a message to a channel, or a DM to a user.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"message":{"type":"string"},"thread_ts":{"type":"string",` +
			`"description":"ts of the message to reply to in a thread"}},"required":["channel_id","message"]}`)},
	{"slack_pin_message", "Pin a message to its channel.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"timestamp":{"type":"string"}},"required":["channel_id","timestamp"]}`)},
	{"slack_add_reaction", "Add an emoji reaction to a message.",
		json.RawMessage(`{"type":"object","properties":{"channel_id":{"type":"string"},` +
			`"message_ts":{"type":"string"},"emoji":{"type":"string"}},` +
			`"required":["channel_id","message_ts","emoji"]}`)},
}
