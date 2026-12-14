// Package engine runs one Claude turn in an engine process and gives back the reply. The JSON-RPC
// wire, the SDK's message shapes, the process group and the Stop ladder stay inside it.
package engine

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"reefbot/claude"
	"reefbot/protocol"
)

// StartLimit is how long a caller lets a run go without its first message before it ends the run.
// A run's own time limits count from that message, so a cold start of the engine and claude, which
// a loaded machine stretches, doesn't use them up.
const StartLimit = 2 * time.Minute

// Stop ladder: after interrupt, stdin is closed _closeAfter later, then the group is killed
// _killAfter after that.
const (
	_closeAfter = 5 * time.Second
	_killAfter  = 2 * time.Second
	_reapAfter  = 2 * time.Second
	_tailBytes  = 2048
	_runID      = 1
)

// Config says how to start engines. reefd builds it once at start-up.
type Config struct {
	Path   string // the reef-engine binary
	Claude string // the claude binary; "" is the one claude.Find finds at each run
	// Dir is claude's working directory: outside any repo, and the same for every run so a
	// session can be resumed later.
	Dir string
	// Env goes to the engine process and, through the env option, to claude. reefd decides what
	// is in it.
	Env    []string
	Stderr io.Writer // reefd's log
}

// claude is the claude binary: Claude, else the one claude.Find finds now, so one installed after
// reefd started is found. "" when there is none; the SDK then says so.
func (c Config) claude() string {
	return cmp.Or(c.Claude, claude.Find())
}

// Spec is what changes from one run to the next.
type Spec struct {
	Prompt       string
	SystemPrompt string
	Model        string
	Effort       string
	// Resume is the session to continue; empty starts a new one.
	Resume string
	// Servers are the in-process MCP servers the engine serves. CallTool answers each tool call of
	// theirs, on the goroutine that called Run, so it must not block for long.
	Servers  []protocol.Server
	CallTool func(protocol.CallToolParams) protocol.CallToolResult
	// MCPServers are servers claude connects to itself, by the name their tools carry
	// (mcp__<name>__<tool>); each config is the SDK's, and may carry sign-in headers.
	MCPServers map[string]json.RawMessage
	// DisallowedTools are removed from the model's tool list.
	DisallowedTools []string
	// Gate answers each canUseTool, on the goroutine that called Run. Nil allows the tools of
	// Servers and denies the rest.
	Gate func(protocol.CanUseToolParams) protocol.CanUseToolResult
	// Hooks are the SDK hooks the engine wires; Hook answers each, on the goroutine that called
	// Run. Nil answers every hook with {}.
	Hooks []protocol.HookMatcher
	Hook  func(protocol.HookParams) protocol.HookResult
	// Dir, when set, is claude's working directory in place of Config.Dir.
	Dir string
	// Tools are the built-in tools the model gets and SettingSources the settings files claude
	// loads; nil is none.
	Tools          []string
	SettingSources []string
	// Message, when set, gets each SDK message as the SDK yielded it, on the goroutine that called
	// Run.
	Message func(json.RawMessage)
	// PermissionMode, PermissionPrompts, Sandbox, Settings and MaxBudgetUSD go to the SDK as given.
	PermissionMode    string
	PermissionPrompts string
	Sandbox           json.RawMessage
	Settings          json.RawMessage
	MaxBudgetUSD      float64
}

// Result is a run that ended with a reply.
type Result struct {
	Reply    string
	CostUSD  float64
	Duration time.Duration
	Turns    int
	// SessionID is the model session the run ended in.
	SessionID string
	// LastTool is the last tool the model called, named as Update.Tool is, and LastText the text
	// the model wrote in the message of that call; both are empty when it called none.
	LastTool, LastText string
	// Tokens is the input of the run's last model call, cache reads and writes included;
	// FirstTokens is the first call's.
	Tokens, FirstTokens int
	// Input, CacheRead, CacheCreation and Output are what all the run's model calls used. claude
	// reports them for the run alone, unlike the cost, which a resumed session keeps adding to.
	Input, CacheRead, CacheCreation, Output int
	// NeedsAuth names the MCP servers whose sign-in has expired, as the status at the run's end said.
	NeedsAuth []string
	// Down names the MCP servers that had not connected, and were not still connecting, when the
	// run ended: a server still pending is not down.
	Down []string
}

// APIError is a run that ended on an API error. Kind is the SDK's name for it ("rate_limit",
// "server_error", "overloaded", "authentication_failed"…); ResetsAt is when a rate limit ends,
// zero when claude gave no time.
type APIError struct {
	Kind     string
	ResetsAt time.Time
	Message  string
}

func (e *APIError) Error() string { return e.Message }

// Update is one live thing from a run: a tool call starting.
type Update struct {
	Tool string // the tool's name without mcp__, as "server.tool"; its input is in ToolInput
	// ToolInput is the tool call's input, for the status sentence.
	ToolInput json.RawMessage
}

// Run starts an engine, runs spec in it and returns the reply. on gets each Update as the run
// streams, on the caller's goroutine.
//
// Cancelling ctx stops the run: `interrupt`, then stdin closed after 5 s, then the process group
// killed after 2 s more. Run then returns context.Cause(ctx), whatever the engine answered.
// A run that ends any other way than a successful result (error subtype, is_error, a crash, a
// JSON-RPC error) returns an error that says why, an *APIError when it ended on an API error.
//
// Run returns only after the engine's process group is gone, so no claude outlives it.
// Without spec.Gate and spec.Hook, Run allows the tools of spec.Servers, denies every other
// canUseTool and answers hooks with {}.
func Run(ctx context.Context, cfg Config, spec Spec, on func(Update)) (Result, error) {
	params, err := json.Marshal(protocol.RunParams{
		Prompt: spec.Prompt, Options: options(cfg, spec), Hooks: spec.Hooks, Servers: spec.Servers,
	})
	if err != nil {
		return Result{}, fmt.Errorf("encode run: %w", err)
	}
	p, err := spawn(cfg)
	if err != nil {
		return Result{}, err
	}
	send, pid := p.send, p.cmd.Process.Pid
	send(protocol.Message{ID: _runID, Method: protocol.MethodRun, Params: params})

	var closeT, killT <-chan time.Time
	done := ctx.Done()
	var answer *protocol.Message
	var tokens, firstTokens int
	var last lastCall
	for lines := p.lines; lines != nil; {
		select {
		case m, ok := <-lines:
			switch {
			case !ok:
				lines = nil
			case m.Method == protocol.MethodSDK:
				if spec.Message != nil {
					var p protocol.SDKParams
					if json.Unmarshal(m.Params, &p) == nil {
						spec.Message(p.Message)
					}
				}
				for _, u := range updates(m.Params) {
					on(u)
				}
				last.see(m.Params)
				if n := callTokens(m.Params); n > 0 {
					tokens = n
					if firstTokens == 0 {
						firstTokens = n
					}
				}
			case m.Method == protocol.MethodCanUseTool:
				res, _ := json.Marshal(gate(m, spec))
				send(protocol.Message{ID: m.ID, Result: res})
			case m.Method == protocol.MethodHook:
				res, _ := json.Marshal(hook(m, spec.Hook))
				send(protocol.Message{ID: m.ID, Result: res})
			case m.Method == protocol.MethodCallTool:
				res := callTool(m, spec.CallTool)
				// A call the stop cut short has no true answer, and claude would act on it before the interrupt.
				if done != nil && ctx.Err() != nil {
					continue
				}
				send(res)
			case m.ID == _runID && m.Method == "":
				answer = &m
				done = nil
				// The engine exits after answering; the ladder covers one that doesn't.
				if closeT == nil && killT == nil {
					closeT = time.After(_closeAfter)
				}
			}
		case <-done:
			send(protocol.Message{Method: protocol.MethodInterrupt})
			done = nil
			closeT = time.After(_closeAfter)
		case <-closeT:
			_ = p.stdin.Close()
			closeT = nil
			killT = time.After(_killAfter)
		case <-killT:
			killT = nil
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	}
	readErr, waitErr := p.reap()

	switch {
	case ctx.Err() != nil:
		return Result{}, context.Cause(ctx)
	case answer == nil:
		err := fmt.Errorf("engine exited without answering: %w", errors.Join(waitErr, readErr))
		if s := p.tail.String(); s != "" {
			err = fmt.Errorf("%w: %s", err, s)
		}
		return Result{}, err
	case answer.Error != nil:
		return Result{}, errors.New(answer.Error.Message)
	}
	var r protocol.RunResult
	if err := json.Unmarshal(answer.Result, &r); err != nil {
		return Result{}, fmt.Errorf("decode run result: %w", err)
	}
	res, err := outcome(r)
	res.SessionID, res.Tokens, res.FirstTokens = r.SessionID, tokens, firstTokens
	res.LastTool, res.LastText = last.tool, strings.Join(last.toolText, "\n\n")
	for _, s := range r.Down {
		res.Down = append(res.Down, s.Name)
		if s.Status == "needs-auth" {
			res.NeedsAuth = append(res.NeedsAuth, s.Name)
		}
	}
	return res, err
}

// Connectors starts an engine that asks claude which MCP servers the owner's Claude Code settings
// have and how each is doing, and returns them. No model call is made. Their configs can carry
// sign-in headers: don't log them. Cancelling ctx kills the engine's process group; like Run,
// Connectors returns only after it is gone.
func Connectors(ctx context.Context, cfg Config) ([]protocol.Connector, error) {
	params, err := json.Marshal(protocol.ConnectorsParams{
		Cwd: cfg.Dir, Env: envMap(cfg.Env), PathToClaudeCodeExecutable: cfg.claude(),
	})
	if err != nil {
		return nil, fmt.Errorf("encode connectors: %w", err)
	}
	p, err := spawn(cfg)
	if err != nil {
		return nil, err
	}
	p.send(protocol.Message{ID: _runID, Method: protocol.MethodConnectors, Params: params})
	var answer *protocol.Message
wait:
	for {
		select {
		case m, ok := <-p.lines:
			if !ok {
				break wait
			}
			if m.ID == _runID && m.Method == "" {
				answer = &m
				break wait
			}
		case <-ctx.Done():
			break wait
		}
	}
	readErr, waitErr := p.reap()
	switch {
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case answer == nil:
		err := fmt.Errorf("engine exited without answering: %w", errors.Join(waitErr, readErr))
		if s := p.tail.String(); s != "" {
			err = fmt.Errorf("%w: %s", err, s)
		}
		return nil, err
	case answer.Error != nil:
		return nil, errors.New(answer.Error.Message)
	}
	var r protocol.ConnectorsResult
	if err := json.Unmarshal(answer.Result, &r); err != nil {
		return nil, fmt.Errorf("decode connectors: %w", err)
	}
	return r.Connectors, nil
}

// proc is an engine process in its own group, with its stdout read into lines.
type proc struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	lines    chan protocol.Message
	readDone chan error
	tail     *tailWriter
}

// spawn starts the engine in its own process group.
func spawn(cfg Config) (*proc, error) {
	p := &proc{tail: &tailWriter{}, lines: make(chan protocol.Message), readDone: make(chan error, 1)}
	p.cmd = exec.Command(cfg.Path)
	p.cmd.Env = cfg.Env
	p.cmd.Stderr = io.MultiWriter(cfg.Stderr, p.tail)
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.cmd.WaitDelay = _killAfter
	var err error
	if p.stdin, err = p.cmd.StdinPipe(); err != nil {
		return nil, fmt.Errorf("engine stdin: %w", err)
	}
	stdout, err := p.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("engine stdout: %w", err)
	}
	if err := p.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start engine: %w", err)
	}
	go func() { p.readDone <- read(stdout, p.lines) }()
	return p, nil
}

// send writes one message. Its caller is the only writer to stdin, so there is no lock. A failed
// write means the engine is gone, which the read side sees as EOF.
func (p *proc) send(m protocol.Message) {
	m.JSONRPC = protocol.Version
	b, _ := json.Marshal(m)
	_, _ = p.stdin.Write(append(b, '\n'))
}

// reap kills the group, always, even after a clean exit: claude may linger in it. It kills before
// Wait, while the unreaped leader still holds the group id. A SIGKILLed claude can outlive its
// reaped parent, so it then kills again until the group is empty, for at most _reapAfter.
func (p *proc) reap() (readErr, waitErr error) {
	pid := p.cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	for range p.lines { // the reader may be blocked on a line nobody wants any more
	}
	readErr = <-p.readDone
	waitErr = p.cmd.Wait()
	end := time.Now().Add(_reapAfter)
	for !errors.Is(syscall.Kill(-pid, syscall.SIGKILL), syscall.ESRCH) {
		if time.Now().After(end) {
			err := fmt.Errorf("process group %d alive %s after kill", pid, _reapAfter)
			return readErr, errors.Join(waitErr, err)
		}
		time.Sleep(time.Millisecond)
	}
	return readErr, waitErr
}

// options holds what is the same for every run.
func options(cfg Config, spec Spec) protocol.RunOptions {
	return protocol.RunOptions{
		Model:        spec.Model,
		Effort:       spec.Effort,
		Resume:       spec.Resume,
		Thinking:     protocol.Thinking{Type: "adaptive"},
		SystemPrompt: spec.SystemPrompt,
		Title:        "chat",
		// [] not null: none.
		Tools:                      append([]string{}, spec.Tools...),
		SettingSources:             append([]string{}, spec.SettingSources...),
		PermissionMode:             spec.PermissionMode,
		PermissionPrompts:          spec.PermissionPrompts,
		Sandbox:                    spec.Sandbox,
		Settings:                   spec.Settings,
		MaxBudgetUSD:               spec.MaxBudgetUSD,
		StrictMCPConfig:            true,
		MCPServers:                 spec.MCPServers,
		DisallowedTools:            spec.DisallowedTools,
		Cwd:                        cmp.Or(spec.Dir, cfg.Dir),
		Env:                        envMap(cfg.Env),
		PathToClaudeCodeExecutable: cfg.claude(),
	}
}

// read sends each line of the engine's stdout to lines and closes it at EOF.
func read(r io.Reader, lines chan<- protocol.Message) error {
	defer close(lines)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for sc.Scan() {
		var m protocol.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			return fmt.Errorf("engine sent a line that isn't JSON-RPC: %w", err)
		}
		lines <- m
	}
	return sc.Err()
}

// sdkMessage is the part of an SDK message reefd reads. Everything else passes through unread.
type sdkMessage struct {
	Type    string `json:"type"` // "assistant"
	Message struct {
		ID    string `json:"id"`
		Usage struct {
			Input         int `json:"input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
		Content []struct {
			Type  string          `json:"type"` // "text" or "tool_use"
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	} `json:"message"`
}

// updates returns what an SDK message carries for the live chat: the tool_use blocks of an
// assistant message.
func updates(params json.RawMessage) []Update {
	var p protocol.SDKParams
	var m sdkMessage
	if json.Unmarshal(params, &p) != nil || json.Unmarshal(p.Message, &m) != nil {
		return nil
	}
	if m.Type != "assistant" {
		return nil
	}
	var us []Update
	for _, c := range m.Message.Content {
		if c.Type == "tool_use" {
			us = append(us, Update{Tool: shortName(c.Name), ToolInput: c.Input})
		}
	}
	return us
}

// shortName is a tool's name without mcp__, as "server.tool".
func shortName(name string) string {
	return strings.Replace(strings.TrimPrefix(name, "mcp__"), "__", ".", 1)
}

// lastCall follows the assistant messages of a run for the last tool call and the text written
// beside it. The SDK yields the text and the tool_use of one model message as separate messages
// with the same message id, so the text is kept by id until the tool_use of that id shows.
type lastCall struct {
	tool     string
	toolText []string // the text blocks of the message that called tool
	toolID   string
	id       string
	text     []string // the text blocks of the message with id so far
}

func (l *lastCall) see(params json.RawMessage) {
	var p protocol.SDKParams
	var m sdkMessage
	if json.Unmarshal(params, &p) != nil || json.Unmarshal(p.Message, &m) != nil || m.Type != "assistant" {
		return
	}
	if m.Message.ID != l.id {
		l.id, l.text = m.Message.ID, nil
	}
	for _, c := range m.Message.Content {
		switch c.Type {
		case "text":
			l.text = append(l.text, c.Text)
		case "tool_use":
			l.tool, l.toolID = shortName(c.Name), l.id
		}
	}
	if l.tool != "" && l.toolID == l.id {
		l.toolText = l.text
	}
}

func callTokens(params json.RawMessage) int {
	var p protocol.SDKParams
	var m sdkMessage
	if json.Unmarshal(params, &p) != nil || json.Unmarshal(p.Message, &m) != nil ||
		m.Type != "assistant" {
		return 0
	}
	u := m.Message.Usage
	return u.Input + u.CacheRead + u.CacheCreation
}

// gate answers a canUseTool request.
func gate(m protocol.Message, spec Spec) protocol.CanUseToolResult {
	var p protocol.CanUseToolParams
	// A request that doesn't decode names no tool, which both paths deny.
	_ = json.Unmarshal(m.Params, &p)
	if spec.Gate != nil {
		return spec.Gate(p)
	}
	for _, s := range spec.Servers {
		if strings.HasPrefix(p.ToolName, "mcp__"+s.Name+"__") {
			return protocol.CanUseToolResult{Behavior: "allow"}
		}
	}
	return protocol.CanUseToolResult{Behavior: "deny", Message: "No tools in this run."}
}

// hook answers a hook request; without a callback it carries on.
func hook(m protocol.Message, call func(protocol.HookParams) protocol.HookResult) protocol.HookResult {
	var p protocol.HookParams
	if call == nil || json.Unmarshal(m.Params, &p) != nil {
		return protocol.HookResult{}
	}
	return call(p)
}

func envMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			out[k] = v
		}
	}
	return out
}

func callTool(m protocol.Message,
	call func(protocol.CallToolParams) protocol.CallToolResult) protocol.Message {
	var p protocol.CallToolParams
	// A call that doesn't decode names no tool, which call refuses.
	_ = json.Unmarshal(m.Params, &p)
	res, _ := json.Marshal(call(p))
	return protocol.Message{ID: m.ID, Result: res}
}

// outcome turns the run's answer into a Result, or an error unless Subtype is "success" and
// IsError is false. A failed result's message is Result when set, else Subtype; it is an *APIError
// when the last assistant message carried an error.
func outcome(r protocol.RunResult) (Result, error) {
	if r.Subtype != "success" || r.IsError {
		msg := r.Subtype
		if r.Result != "" {
			msg = r.Result
		}
		// A failed run cost what it spent before it failed.
		spent := withUsage(Result{CostUSD: r.TotalCostUSD}, r.Usage)
		if r.Error == "" {
			return spent, errors.New(msg)
		}
		e := &APIError{Kind: r.Error, Message: msg}
		if r.RateLimitResetsAt != nil {
			e.ResetsAt = *r.RateLimitResetsAt
		}
		return spent, e
	}
	return withUsage(Result{
		Reply:    r.Result,
		CostUSD:  r.TotalCostUSD,
		Duration: time.Duration(r.DurationMS) * time.Millisecond,
		Turns:    r.NumTurns,
	}, r.Usage), nil
}

// withUsage is res with the token counts of a run's usage; one that doesn't decode counts nothing.
func withUsage(res Result, usage json.RawMessage) Result {
	var u struct {
		Input         int `json:"input_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		CacheCreation int `json:"cache_creation_input_tokens"`
		Output        int `json:"output_tokens"`
	}
	_ = json.Unmarshal(usage, &u)
	res.Input, res.CacheRead, res.CacheCreation, res.Output = u.Input, u.CacheRead, u.CacheCreation, u.Output
	return res
}

// tailWriter keeps the last _tailBytes written, for an error that says why the engine died. It is
// read only after cmd.Wait, when nothing writes to it any more.
type tailWriter struct{ b []byte }

func (w *tailWriter) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	if len(w.b) > _tailBytes {
		w.b = w.b[len(w.b)-_tailBytes:]
	}
	return len(p), nil
}

func (w *tailWriter) String() string { return strings.TrimSpace(string(w.b)) }
