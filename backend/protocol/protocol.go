// Package protocol is the JSON-RPC 2.0 contract between reefd and the engine, one message per
// line. engine/src/protocol.gen.ts is generated from it.
//
// reefd sends one `run` request (id 1) and, to stop, an `interrupt` notification. The engine sends
// an `sdk` notification per SDK message, asks `canUseTool`, `hook` and `callTool`, and answers `run`
// once, after its last `sdk` notification. An engine started to probe gets one `connectors` request
// instead, and answers it. Ids start at 1 on each side; a message without an id is a notification.
package protocol

import (
	"encoding/json"
	"time"
)

// Version is the jsonrpc field of every message.
const Version = "2.0"

// Methods.
const (
	MethodRun        = "run"
	MethodSDK        = "sdk"
	MethodCanUseTool = "canUseTool"
	MethodHook       = "hook"
	MethodInterrupt  = "interrupt"
	MethodCallTool   = "callTool"
	MethodConnectors = "connectors"
)

// Message is every line on the wire. A request has Method and ID, a notification Method only, a
// response ID and one of Result or Error. Params and Result hold the method's struct below.
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Error is a JSON-RPC error. The engine answers `run` with one only when query() ended without a
// result message.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// RunParams are the params of `run`.
type RunParams struct {
	Prompt  string        `json:"prompt"`
	Options RunOptions    `json:"options"`
	Hooks   []HookMatcher `json:"hooks,omitempty"`
	// Servers are in-process MCP servers the engine serves; each tool call is asked as `callTool`.
	Servers []Server `json:"servers,omitempty"`
}

// Server is one in-process MCP server: its tools are mcp__<Name>__<tool>.
type Server struct {
	Name  string `json:"name"`
	Tools []Tool `json:"tools"`
}

// Tool is an MCP tool definition. InputSchema is JSON Schema, sent to the model as given.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// CallToolParams are the params of `callTool`.
type CallToolParams struct {
	Server string          `json:"server"`
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
}

// CallToolResult is MCP's tool result.
type CallToolResult struct {
	Content []TextContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// TextContent is a text block of a tool result.
type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ConnectorsParams are the params of `connectors`: where claude is and what it runs with.
type ConnectorsParams struct {
	Cwd                        string            `json:"cwd"`
	Env                        map[string]string `json:"env"`
	PathToClaudeCodeExecutable string            `json:"pathToClaudeCodeExecutable"`
}

// Connector is an MCP server in the owner's Claude Code settings, as claude reports it.
// Status is the SDK's: "connected", "needs-auth", "failed", "pending" or "disabled". Config is the
// server's config as claude has it and can carry sign-in headers: keep it in memory, never log it.
type Connector struct {
	Name   string          `json:"name"`
	Status string          `json:"status"`
	Config json.RawMessage `json:"config,omitempty"`
}

// ConnectorsResult answers `connectors`.
type ConnectorsResult struct {
	Connectors []Connector `json:"connectors"`
}

// RunOptions is the typed subset of the SDK's query() options that Reef passes. Field names are the
// SDK's, so the engine spreads them into query() unchanged.
type RunOptions struct {
	Model        string   `json:"model"`
	Effort       string   `json:"effort,omitempty"`
	Thinking     Thinking `json:"thinking"`
	SystemPrompt string   `json:"systemPrompt"`
	// Title set stops the SDK's own title-generation call.
	Title string `json:"title"`
	// Tools and SettingSources are sent as [] (never null) for no built-in tools, no settings files.
	Tools          []string `json:"tools"`
	SettingSources []string `json:"settingSources"`
	// PermissionMode empty is the SDK's default. PermissionPrompts "none" denies whatever would ask
	// canUseTool, so an unattended session never waits on one.
	PermissionMode    string `json:"permissionMode,omitempty"`
	PermissionPrompts string `json:"permissionPrompts,omitempty"`
	// Sandbox and Settings are the SDK's SandboxSettings and Settings objects.
	Sandbox                    json.RawMessage            `json:"sandbox,omitempty"`
	Settings                   json.RawMessage            `json:"settings,omitempty"`
	MaxBudgetUSD               float64                    `json:"maxBudgetUsd,omitempty"`
	StrictMCPConfig            bool                       `json:"strictMcpConfig"`
	MCPServers                 map[string]json.RawMessage `json:"mcpServers,omitempty"`
	DisallowedTools            []string                   `json:"disallowedTools,omitempty"`
	Cwd                        string                     `json:"cwd"`
	Env                        map[string]string          `json:"env"`
	Resume                     string                     `json:"resume,omitempty"`
	PathToClaudeCodeExecutable string                     `json:"pathToClaudeCodeExecutable"`
}

// Thinking is the SDK's thinking option; Reef sends {"type":"adaptive"}.
type Thinking struct {
	Type string `json:"type"`
}

// HookMatcher asks the engine to wire one hook that asks reefd through `hook`.
type HookMatcher struct {
	Event   string `json:"event"`
	Matcher string `json:"matcher"`
}

// SDKParams are the params of `sdk`: one SDK message, as the SDK yielded it.
type SDKParams struct {
	Message json.RawMessage `json:"message"`
}

// CanUseToolParams are the params of `canUseTool`.
type CanUseToolParams struct {
	ToolName  string          `json:"toolName"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"toolUseID"`
}

// CanUseToolResult is the SDK's PermissionResult. Behavior is "allow" or "deny".
type CanUseToolResult struct {
	Behavior     string          `json:"behavior"`
	Message      string          `json:"message,omitempty"`
	UpdatedInput json.RawMessage `json:"updatedInput,omitempty"`
}

// HookParams are the params of `hook`.
type HookParams struct {
	Event     string          `json:"event"`
	Matcher   string          `json:"matcher"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"toolUseID,omitempty"`
}

// HookResult is the SDK's hook output. Empty means carry on.
type HookResult struct {
	HookSpecificOutput *HookOutput `json:"hookSpecificOutput,omitempty"`
}

// HookOutput is what a hook answers for one call. A PreToolUse hook denies the call, whatever
// claude's own rules would have allowed: PermissionDecision "deny", with the reason the model reads.
// A PostToolUse hook replaces what the model reads of the call's result with UpdatedToolOutput.
type HookOutput struct {
	HookEventName            string          `json:"hookEventName"`
	PermissionDecision       string          `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string          `json:"permissionDecisionReason,omitempty"`
	UpdatedToolOutput        json.RawMessage `json:"updatedToolOutput,omitempty"`
}

// RunResult answers `run`: the fields reefd needs from the SDK's result message. Result is the
// reply to commit (the SDK's last assistant text), so reefd never decodes the result message itself.
// Error is the last assistant message's error ("rate_limit", "server_error", "overloaded"…), empty
// when it had none. RateLimitResetsAt is when a rejected `rate_limit_event` says the limit resets,
// nil without one.
type RunResult struct {
	SessionID         string          `json:"sessionId"`
	Subtype           string          `json:"subtype"`
	IsError           bool            `json:"isError"`
	Result            string          `json:"result"`
	NumTurns          int             `json:"numTurns"`
	DurationMS        int64           `json:"durationMs"`
	TotalCostUSD      float64         `json:"totalCostUsd"`
	Usage             json.RawMessage `json:"usage"`
	Error             string          `json:"error,omitempty"`
	RateLimitResetsAt *time.Time      `json:"rateLimitResetsAt,omitempty"`
	// Down are the MCP servers that were neither connected nor pending when the result came.
	Down []ServerStatus `json:"down,omitempty"`
}

// ServerStatus is an MCP server's status as the SDK reports it: "failed", "needs-auth"…
type ServerStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}
