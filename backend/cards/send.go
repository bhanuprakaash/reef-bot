package cards

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/protocol"
)

const (
	// _slackSend is Slack's own send, which only this run may call.
	_slackSend = "mcp__slack__slack_send_message"
	_refused   = "Refused: only the one call the prompt gives is allowed."
)

// Outcome is how an action ended: a state of api.Card and why.
type Outcome struct {
	State  string
	Result string
	USD    float64 // what a send run cost
}

// Send posts text to channel, in the thread replyTo when that isn't "", through a narrow run over
// the Slack connector in slack (its mcpServers entry): the model is asked to call Slack's send once
// with exactly that input, and the gate lets through that one call and nothing else. Why a model
// run at all: Slack's server is an MCP server, and claude is the only MCP client Reef has. The
// outcome comes from the call's own hook, never from what the model says: Slack's answer, or an
// error. A run that ended after the call went through but before Slack answered is unsure; one that
// made no call, or another, sent nothing and failed. A run that errored before either failed with
// that error as its result, and the error comes back for the caller to log. first gets the run's
// first message.
func Send(ctx context.Context, eng engine.Config, slack map[string]json.RawMessage, channel,
	replyTo, text string, first func(json.RawMessage)) (Outcome, error) {
	input, _ := json.Marshal(struct {
		ChannelID string `json:"channel_id"`
		Message   string `json:"message"`
		ThreadTS  string `json:"thread_ts,omitempty"`
	}{channel, text, replyTo})
	servers := make(map[string]json.RawMessage, len(slack))
	for name, config := range slack {
		loaded, err := alwaysLoad(config)
		if err != nil {
			return Outcome{State: api.CardFailed, Result: "the send run failed: " + err.Error()}, err
		}
		servers[name] = loaded
	}
	var allowed string // the tool_use id of the one call let through
	var outcome *Outcome
	spec := engine.Spec{
		Prompt: "Call the tool " + _slackSend + " exactly once with exactly this JSON input, then stop. " +
			"Call nothing else.\n" + string(input),
		Model:      "haiku",
		MCPServers: servers,
		Message:    first,
		Settings:   json.RawMessage(`{"autoMemoryEnabled":false}`),
		Gate: func(p protocol.CanUseToolParams) protocol.CanUseToolResult {
			if allowed != "" || p.ToolName != _slackSend || !sameJSON(p.Input, input) {
				return deny(_refused)
			}
			allowed = p.ToolUseID
			return protocol.CanUseToolResult{Behavior: "allow"}
		},
		Hooks: []protocol.HookMatcher{
			{Event: "PostToolUse", Matcher: "^" + _slackSend + "$"},
			{Event: "PostToolUseFailure", Matcher: "^" + _slackSend + "$"},
		},
		Hook: func(p protocol.HookParams) protocol.HookResult {
			if p.ToolUseID == allowed && outcome == nil {
				o := answered(p)
				outcome = &o
			}
			return protocol.HookResult{}
		},
	}
	res, err := engine.Run(ctx, eng, spec, func(engine.Update) {})
	out := Outcome{State: api.CardFailed,
		Result: "the send run tried a different channel or text, or made no call; nothing was sent"}
	switch {
	case outcome != nil:
		out = *outcome
	case allowed != "":
		out = Outcome{State: api.CardUnsure,
			Result: "the send run ended before Slack answered; check Slack"}
	case err != nil:
		out = Outcome{State: api.CardFailed, Result: "the send run failed: " + err.Error()}
	}
	out.USD = res.CostUSD
	return out, err
}

// alwaysLoad adds alwaysLoad to a connector's config: the send run's one call must find Slack's send
// in the request, never behind tool search.
func alwaysLoad(config json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(config, &fields); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	fields["alwaysLoad"] = json.RawMessage("true")
	return json.Marshal(fields)
}

// answered is the outcome a hook of the one call carries: done with what Slack said, or failed
// with its error.
func answered(p protocol.HookParams) Outcome {
	var in struct {
		Response json.RawMessage `json:"tool_response"`
		Error    string          `json:"error"`
	}
	_ = json.Unmarshal(p.Input, &in)
	if p.Event == "PostToolUseFailure" {
		return Outcome{State: api.CardFailed, Result: in.Error}
	}
	// An MCP tool's response is its content blocks; anything else is kept as it came.
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(in.Response, &blocks) != nil {
		return Outcome{State: api.CardDone, Result: string(in.Response)}
	}
	var texts []string
	for _, b := range blocks {
		texts = append(texts, b.Text)
	}
	return Outcome{State: api.CardDone, Result: strings.Join(texts, "\n")}
}

// sameJSON is true when a and b are the same JSON value, whatever their key order or spacing.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
