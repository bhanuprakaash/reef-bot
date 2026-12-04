// Package engine runs one Claude turn in an engine process and gives back the reply. The JSON-RPC
// wire, the SDK's message shapes, the process group and the Stop ladder stay inside it.
package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"reefbot/protocol"
)

// Stop ladder: after interrupt, stdin is closed _closeAfter later, then the group is killed
// _killAfter after that.
const (
	_closeAfter = 5 * time.Second
	_killAfter  = 2 * time.Second
	_tailBytes  = 2048
	_runID      = 1
)

// Config says how to start engines. reefd builds it once at start-up.
type Config struct {
	Path   string // the reef-engine binary
	Claude string // the claude binary
	// Dir is claude's working directory: outside any repo, and the same for every run so a
	// session can be resumed later.
	Dir string
	// Env goes to the engine process and, through the env option, to claude. reefd decides what
	// is in it.
	Env    []string
	Stderr io.Writer // reefd's log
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
}

// Result is a run that ended with a reply.
type Result struct {
	Reply    string
	CostUSD  float64
	Duration time.Duration
	Turns    int
	// SessionID is the model session the run ended in.
	SessionID string
	// Tokens is the input of the run's last model call, cache reads and writes included.
	Tokens int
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

// Update is one live thing from a run: a piece of the reply's text, or a tool call starting.
// Exactly one of Text and Tool is set.
type Update struct {
	Text string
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
// Run allows the memory and progress tools, denies every other canUseTool and answers hooks with {}.
func Run(ctx context.Context, cfg Config, spec Spec, on func(Update)) (Result, error) {
	params, err := json.Marshal(protocol.RunParams{
		Prompt: spec.Prompt, Options: options(cfg, spec), Servers: spec.Servers,
	})
	if err != nil {
		return Result{}, fmt.Errorf("encode run: %w", err)
	}
	tail := &tailWriter{}
	cmd := exec.Command(cfg.Path)
	cmd.Env = cfg.Env
	cmd.Stderr = io.MultiWriter(cfg.Stderr, tail)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = _killAfter
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Result{}, fmt.Errorf("engine stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, fmt.Errorf("engine stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start engine: %w", err)
	}
	pid := cmd.Process.Pid

	lines := make(chan protocol.Message)
	readDone := make(chan error, 1)
	go func() { readDone <- read(stdout, lines) }()

	// This goroutine is the only writer to stdin, so there is no lock. A failed write means the
	// engine is gone, which the read side sees as EOF.
	send := func(m protocol.Message) {
		m.JSONRPC = protocol.Version
		b, _ := json.Marshal(m)
		_, _ = stdin.Write(append(b, '\n'))
	}
	send(protocol.Message{ID: _runID, Method: protocol.MethodRun, Params: params})

	var closeT, killT <-chan time.Time
	done := ctx.Done()
	var answer *protocol.Message
	var tokens int
	for lines != nil {
		select {
		case m, ok := <-lines:
			switch {
			case !ok:
				lines = nil
			case m.Method == protocol.MethodSDK:
				for _, u := range updates(m.Params) {
					on(u)
				}
				if n := callTokens(m.Params); n > 0 {
					tokens = n
				}
			case m.Method == protocol.MethodCanUseTool || m.Method == protocol.MethodHook:
				res, _ := json.Marshal(decide(m))
				send(protocol.Message{ID: m.ID, Result: res})
			case m.Method == protocol.MethodCallTool:
				send(callTool(m, spec.CallTool))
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
			_ = stdin.Close()
			closeT = nil
			killT = time.After(_killAfter)
		case <-killT:
			killT = nil
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	}
	// Always, even after a clean exit: claude may linger in the group. Before Wait, while the
	// unreaped leader still holds the group id.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	readErr := <-readDone
	waitErr := cmd.Wait()

	switch {
	case ctx.Err() != nil:
		return Result{}, context.Cause(ctx)
	case answer == nil:
		err := fmt.Errorf("engine exited without answering: %w", errors.Join(waitErr, readErr))
		if s := tail.String(); s != "" {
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
	res.SessionID, res.Tokens = r.SessionID, tokens
	return res, err
}

// options holds what is the same for every run.
func options(cfg Config, spec Spec) protocol.RunOptions {
	env := make(map[string]string, len(cfg.Env))
	for _, kv := range cfg.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	return protocol.RunOptions{
		Model:        spec.Model,
		Effort:       spec.Effort,
		Resume:       spec.Resume,
		Thinking:     protocol.Thinking{Type: "adaptive"},
		SystemPrompt: spec.SystemPrompt,
		Title:        "chat",
		// [] not null: no built-in tools, no settings files.
		Tools:                      []string{},
		SettingSources:             []string{},
		StrictMCPConfig:            true,
		Cwd:                        cfg.Dir,
		Env:                        env,
		IncludePartialMessages:     true,
		PathToClaudeCodeExecutable: cfg.Claude,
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
	Type  string `json:"type"` // "stream_event" or "assistant"
	Event struct {
		Type  string `json:"type"` // "content_block_delta"
		Delta struct {
			Type string `json:"type"` // "text_delta"
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	Message struct {
		Usage struct {
			Input         int `json:"input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
		Content []struct {
			Type  string          `json:"type"` // "tool_use"
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	} `json:"message"`
}

// updates returns what an SDK message carries for the live chat: a stream_event text delta, or the
// tool_use blocks of an assistant message.
func updates(params json.RawMessage) []Update {
	var p protocol.SDKParams
	var m sdkMessage
	if json.Unmarshal(params, &p) != nil || json.Unmarshal(p.Message, &m) != nil {
		return nil
	}
	switch m.Type {
	case "stream_event":
		if m.Event.Type == "content_block_delta" && m.Event.Delta.Type == "text_delta" &&
			m.Event.Delta.Text != "" {
			return []Update{{Text: m.Event.Delta.Text}}
		}
	case "assistant":
		var us []Update
		for _, c := range m.Message.Content {
			if c.Type == "tool_use" {
				name := strings.Replace(strings.TrimPrefix(c.Name, "mcp__"), "__", ".", 1)
				us = append(us, Update{Tool: name, ToolInput: c.Input})
			}
		}
		return us
	}
	return nil
}

// callTokens is the input of the model call an assistant SDK message came from, cache reads and
// writes included; 0 for any other message.
func callTokens(params json.RawMessage) int {
	var p protocol.SDKParams
	var m sdkMessage
	if json.Unmarshal(params, &p) != nil || json.Unmarshal(p.Message, &m) != nil || m.Type != "assistant" {
		return 0
	}
	u := m.Message.Usage
	return u.Input + u.CacheRead + u.CacheCreation
}

// decide answers an engine request: canUseTool is allowed for reefd's own tools and denied for
// the rest, a hook gets {}.
func decide(m protocol.Message) any {
	if m.Method != protocol.MethodCanUseTool {
		return protocol.HookResult{}
	}
	var p protocol.CanUseToolParams
	if json.Unmarshal(m.Params, &p) == nil &&
		(strings.HasPrefix(p.ToolName, "mcp__memory__") || strings.HasPrefix(p.ToolName, "mcp__progress__")) {
		return protocol.CanUseToolResult{Behavior: "allow"}
	}
	return protocol.CanUseToolResult{Behavior: "deny", Message: "No tools in this run."}
}

// callTool answers the engine's request to run one of reefd's tools.
func callTool(m protocol.Message, call func(protocol.CallToolParams) protocol.CallToolResult) protocol.Message {
	var p protocol.CallToolParams
	_ = json.Unmarshal(m.Params, &p) // a call that doesn't decode names no tool, which call refuses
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
		if r.Error == "" {
			return Result{}, errors.New(msg)
		}
		e := &APIError{Kind: r.Error, Message: msg}
		if r.RateLimitResetsAt != nil {
			e.ResetsAt = *r.RateLimitResetsAt
		}
		return Result{}, e
	}
	return Result{
		Reply:    r.Result,
		CostUSD:  r.TotalCostUSD,
		Duration: time.Duration(r.DurationMS) * time.Millisecond,
		Turns:    r.NumTurns,
	}, nil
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
