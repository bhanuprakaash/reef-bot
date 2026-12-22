// Package fakeapi is a scripted Anthropic API for tests. The real engine and claude talk to it, so
// a test drives everything but the model.
//
//	api := fakeapi.New(t)
//	api.Queue(fakeapi.Reply{Text: "Hi."})   // the next model call streams "Hi."
//	api.Queue(fakeapi.Reply{Status: 429, ResetIn: 2 * time.Second}) // a limit that resets 2 s after the call arrives
//	cmd.Env = append(cmd.Env, api.Env()...) // point reefd (and so claude) at it
//	…
//	api.Prompts()                           // []string{"hello"}: what each model call was asked
//	api.Requests()                          // the body of each model call
//	api.RequestTimes()                      // when each model call arrived
//	<-api.Answering(1)                      // the first model call's reply has begun
//
// Each run of claude makes one request, `POST /v1/messages`: a model call. It takes the first
// queued reply whose Match, when set, is in the request's body. Every request is recorded. Any other request (Env also proxies claude's off-host calls
// here), or a model call with nothing queued, fails the test and gets a 403 with an Anthropic error
// body. The 403 is deliberate: claude retries 400, 422, 5xx and 401, which would drain the queue,
// but not 403, and its message reaches the error text. Env names the Sonnet model because claude
// answers a 403 to the "sonnet" alias with a call to each older Sonnet ("opus", not named, does the
// same). A reply still queued when the test ends fails it too. Each reply has its own message id:
// claude merges the assistant messages of a resumed session that share one.
package fakeapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const _firstDelta = 2 // index of the first content_block_delta among a reply's events

// Reply is what one model call gets.
type Reply struct {
	// Match, when set, limits the reply to model calls whose request body contains it. It keeps the
	// replies of runs that go on at once (a bot's and its jobs') from being taken by one another.
	Match string
	// Text is streamed back as several text deltas, then the message ends.
	Text string
	// Pause, when set, holds the stream after the first delta until it is closed or the client goes
	// away. Close it to let the reply finish; leave it open for a reply the test stops or cuts off.
	Pause <-chan struct{}
	// Fail, when set, ends the stream with an API error event after the first delta (and after
	// Pause), so a run fails with part of its reply streamed. claude retries such a request once
	// more: queue the reply that retry gets.
	Fail bool
	// Status, when set, answers with this HTTP status and an Anthropic error body instead. Mind
	// claude's retries: 400, 422, 5xx and 401 are retried and would find the queue empty; 403 is not.
	Status int
	// Header is added to a Status answer, e.g. retry-after on a 429.
	Header map[string]string
	// ResetIn, when set on a Status answer, sets anthropic-ratelimit-unified-reset to the request's
	// arrival (RequestTimes) plus this, up to a whole second. It is written when the fake answers, so
	// claude's start before the call doesn't use it up, as a reset fixed at queue time would.
	ResetIn time.Duration
	// Tool, when set, answers with one tool_use block, after Text's block when Text is set too.
	Tool *ToolUse
	// Usage adds token counts to the reply's usage, e.g. {"cache_read_input_tokens": 41000}. The
	// default is 1 input token.
	Usage map[string]int
}

// ToolUse is a tool call the model makes.
type ToolUse struct {
	ID    string
	Name  string
	Input string // JSON
}

// Server is a running fake API.
type Server struct {
	t     testing.TB
	srv   *httptest.Server
	dir   string // CLAUDE_CONFIG_DIR
	done  chan struct{}
	pages *pages

	mu        sync.Mutex
	queue     []Reply
	log       []request
	calls     int                   // model calls so far
	answering map[int]chan struct{} // by model call, from 1: closed once its reply has begun
}

type request struct {
	method string
	path   string
	body   []byte
	at     time.Time
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// New starts a fake API that lives until the test ends.
func New(t testing.TB) *Server {
	s := &Server{t: t, dir: t.TempDir(), done: make(chan struct{}), pages: newPages(t)}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(func() {
		close(s.done)
		s.srv.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.queue) > 0 {
			t.Errorf("fakeapi: %d replies never requested", len(s.queue))
		}
	})
	return s
}

// Env is what to add to reefd's environment so its engines' claude uses this fake.
func (s *Server) Env() []string {
	return []string{
		"ANTHROPIC_BASE_URL=" + s.srv.URL,
		"ANTHROPIC_DEFAULT_SONNET_MODEL=claude-sonnet-5-6",
		"CLAUDE_CONFIG_DIR=" + s.dir,
		"ANTHROPIC_API_KEY=sk-ant-fake",
		"HTTPS_PROXY=" + s.srv.URL,
		"HTTP_PROXY=" + s.srv.URL,
		"NO_PROXY=127.0.0.1",
		"NODE_EXTRA_CA_CERTS=" + s.pages.ca,
	}
}

// ConfigDir is the CLAUDE_CONFIG_DIR that Env gives claude. A test may seed it, as fakeslack does with
// the connector claude finds there.
func (s *Server) ConfigDir() string { return s.dir }

// Queue adds replies for the next model calls, in order.
func (s *Server) Queue(r ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = append(s.queue, r...)
}

// Answering returns a channel closed once the nth model call (from 1) has streamed its reply's first
// delta: the run is in that call, and a reply with Pause is held there. A Status reply never closes
// it.
func (s *Server) Answering(n int) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answer(n)
}

// answer is model call n's channel; mu is held.
func (s *Server) answer(n int) chan struct{} {
	if s.answering == nil {
		s.answering = map[int]chan struct{}{}
	}
	if s.answering[n] == nil {
		s.answering[n] = make(chan struct{})
	}
	return s.answering[n]
}

// Requests returns the body of each model call so far, in order.
func (s *Server) Requests() []json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	var bodies []json.RawMessage
	for _, r := range s.log {
		if isModelCall(r.method, r.path) {
			bodies = append(bodies, r.body)
		}
	}
	return bodies
}

// RequestTimes returns when each model call arrived, in order.
func (s *Server) RequestTimes() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var times []time.Time
	for _, r := range s.log {
		if isModelCall(r.method, r.path) {
			times = append(times, r.at)
		}
	}
	return times
}

// Prompts returns the prompt of each model call so far, in order: the text of its last user message.
func (s *Server) Prompts() []string {
	var prompts []string
	for _, body := range s.Requests() {
		var req struct {
			Messages []message `json:"messages"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			s.t.Errorf("fakeapi: decode request body: %v", err)
			continue
		}
		prompts = append(prompts, lastUserText(req.Messages))
	}
	return prompts
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect && r.Host == _domainCheck {
		s.tunnel(w)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.unexpected(w, "%s %s: read body: %v", r.Method, r.RequestURI, err)
		return
	}
	if isModelCall(r.Method, r.URL.Path) && strings.Contains(string(body), _monitor) {
		allow(w, body)
		return
	}
	at := time.Now()
	s.mu.Lock()
	s.log = append(s.log, request{method: r.Method, path: r.URL.Path, body: body, at: at})
	id := fmt.Sprintf("msg_fake_%d", len(s.log))
	var reply Reply
	var began chan struct{}
	next := slices.IndexFunc(s.queue, func(q Reply) bool { return strings.Contains(string(body), q.Match) })
	queued := next >= 0
	if queued && isModelCall(r.Method, r.URL.Path) {
		reply = s.queue[next]
		s.queue = slices.Delete(s.queue, next, next+1)
		s.calls++
		began = s.answer(s.calls)
	}
	s.mu.Unlock()

	switch {
	case !isModelCall(r.Method, r.URL.Path):
		s.unexpected(w, "%s %s", r.Method, r.RequestURI)
	case !queued:
		s.unexpected(w, "%s %s: nothing queued", r.Method, r.RequestURI)
	case reply.Status != 0:
		for k, v := range reply.Header {
			w.Header().Set(k, v)
		}
		if reply.ResetIn > 0 {
			w.Header().Set("anthropic-ratelimit-unified-reset", strconv.FormatInt(at.Add(reply.ResetIn+time.Second-1).Unix(), 10))
		}
		writeError(w, reply.Status, fmt.Sprintf("scripted status %d", reply.Status))
	default:
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &req) // an unreadable body only loses the echoed model
		s.stream(w, r, reply, req.Model, id, began)
	}
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request, reply Reply, model, id string, began chan struct{}) {
	usage := map[string]any{"input_tokens": 1, "output_tokens": 1}
	for k, v := range reply.Usage {
		usage[k] = v
	}
	events := []map[string]any{
		{"type": "message_start", "message": map[string]any{
			"id": id, "type": "message", "role": "assistant", "model": model,
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage,
		}},
	}
	block := 0
	if reply.Text != "" || reply.Tool == nil {
		events = append(events, map[string]any{"type": "content_block_start", "index": block,
			"content_block": map[string]any{"type": "text", "text": ""}})
		for _, c := range chunks(reply.Text) {
			events = append(events, map[string]any{"type": "content_block_delta", "index": block,
				"delta": map[string]any{"type": "text_delta", "text": c}})
		}
		events = append(events, map[string]any{"type": "content_block_stop", "index": block})
		block++
	}
	stop := "end_turn"
	if reply.Tool != nil {
		stop = "tool_use"
		events = append(events,
			map[string]any{"type": "content_block_start", "index": block, "content_block": map[string]any{
				"type": "tool_use", "id": reply.Tool.ID, "name": reply.Tool.Name, "input": map[string]any{}}},
			map[string]any{"type": "content_block_delta", "index": block,
				"delta": map[string]any{"type": "input_json_delta", "partial_json": reply.Tool.Input}},
			map[string]any{"type": "content_block_stop", "index": block})
	}
	events = append(events,
		map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
			"usage": map[string]any{"output_tokens": 1}},
		map[string]any{"type": "message_stop"},
	)

	if reply.Fail {
		events = append(events[:_firstDelta+1], map[string]any{"type": "error",
			"error": map[string]any{"type": "permission_error", "message": "fakeapi: failed mid-stream"}})
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for i, e := range events {
		if err := send(w, e); err != nil {
			return
		}
		if i != _firstDelta {
			continue
		}
		close(began)
		if reply.Pause == nil {
			continue
		}
		select {
		case <-reply.Pause:
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		}
	}
}

// _monitor opens the system prompt of auto mode's safety check, which claude sends before a tool
// call; claude refuses the call when the check can't run, so every check is answered, unqueued.
const _monitor = "You are a security monitor for autonomous AI coding agents"

// allow answers a safety check with no block. The check is not streamed, and its reply must open
// with <block>.
func allow(w http.ResponseWriter, body []byte) {
	var req struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &req) // an unreadable body only loses the echoed model
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_fake_monitor", "type": "message", "role": "assistant", "model": req.Model,
		"content":     []any{map[string]any{"type": "text", "text": "<block>no"}},
		"stop_reason": "stop_sequence", "stop_sequence": "</block>",
		"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
	})
}

// unexpected fails the test (Errorf: the handler is not on the test's goroutine) and answers 403.
func (s *Server) unexpected(w http.ResponseWriter, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	s.t.Errorf("fakeapi: unexpected %s", msg)
	writeError(w, http.StatusForbidden, "unexpected "+msg)
}

func isModelCall(method, path string) bool {
	return method == http.MethodPost && path == "/v1/messages"
}

// lastUserText is the text of the last user message; its content is a string or text blocks.
func lastUserText(msgs []message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "user" {
			continue
		}
		var text string
		if json.Unmarshal(msgs[i].Content, &text) == nil {
			return text
		}
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(msgs[i].Content, &blocks)
		var texts []string
		for _, b := range blocks {
			if b.Type == "text" {
				texts = append(texts, b.Text)
			}
		}
		return strings.Join(texts, "\n")
	}
	return ""
}

// chunks splits text into at most three pieces, so a reply arrives as several deltas.
func chunks(text string) []string {
	rs := []rune(text)
	size := max(1, (len(rs)+2)/3)
	out := make([]string, 0, 3)
	for len(rs) > size {
		out = append(out, string(rs[:size]))
		rs = rs[size:]
	}
	return append(out, string(rs))
}

func send(w http.ResponseWriter, event map[string]any) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %v\ndata: %s\n\n", event["type"], data); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}

func writeError(w http.ResponseWriter, status int, msg string) {
	kind := "permission_error"
	switch {
	case status == http.StatusTooManyRequests:
		kind = "rate_limit_error"
	case status == 529:
		kind = "overloaded_error"
	case status >= 500:
		kind = "api_error"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":  "error",
		"error": map[string]any{"type": kind, "message": "fakeapi: " + msg},
	})
}
