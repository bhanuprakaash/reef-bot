// Package api is the HTTP and SSE contract between reefd and the web app. web/src/api.gen.ts is
// generated from it.
//
//	GET  /?token=…                 swaps the launch token for the session cookie, 302 to /
//	GET  /api/bots                 []Bot
//	POST /api/bots/{bot}/messages  SendRequest -> 202; 400 Error on bad input
//	POST /api/bots/{bot}/stop      StopRequest -> 204, also when the run already ended
//	GET  /api/bots/{bot}/stream    SSE: `snapshot` first, then `snapshot` after every change and
//	                               `text` while a reply streams; ": ping" every 15 s
//
// A snapshot is the whole chat state, so a client replaces its state on each one; reconnecting is
// just a new snapshot.
package api

// SSE event names.
const (
	EventSnapshot = "snapshot"
	EventText     = "text"
)

// Message statuses. Only the owner's messages have one.
const (
	StatusPending = "pending"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

// Message authors.
const (
	FromOwner = "owner"
	FromBot   = "bot"
)

// Bot is a bot as the sidebar lists it.
type Bot struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// SendRequest is a chat message from the owner. ID is made by the client; sending the same ID twice
// stores one message.
type SendRequest struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// StopRequest stops the run, if it is still the bot's current one.
type StopRequest struct {
	RunID int64 `json:"runId"`
}

// Error is the body of every 4xx and 5xx.
type Error struct {
	Error string `json:"error"`
}

// Message is one line of the chat. An owner message's ID is the SendRequest ID.
type Message struct {
	ID     string `json:"id"`
	From   string `json:"from"`
	Text   string `json:"text"`
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	At     int64  `json:"at"` // unix ms
}

// Snapshot is the chat's whole state: the last 40 messages, oldest first, and the run in progress.
type Snapshot struct {
	Messages []Message `json:"messages"`
	Running  *Running  `json:"running"`
}

// Running is the run in progress and its reply so far. The reply so far is never stored: a stopped
// or failed run discards it.
// The web shows three soft dots in the bot's colour, then Status when set.
type Running struct {
	RunID  int64  `json:"runId"`
	Text   string `json:"text"`
	Status string `json:"status"` // the latest tool call's sentence; live only, never stored
}

// Text is more of the running reply; the client appends it to Running.Text when RunID matches.
type Text struct {
	RunID int64  `json:"runId"`
	Text  string `json:"text"`
}
