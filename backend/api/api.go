// Package api is the HTTP and SSE contract between reefd and the web app. web/src/api.gen.ts is
// generated from it.
//
//	GET  /?token=…                 swaps the launch token for the session cookie, 302 to /
//	GET  /api/bots                 []Bot: pinned bots first in pin order, then the rest by latest
//	                               activity, newest first
//	POST /api/bots                 CreateBot -> 201 Bot; 400 Error on a blank name or a model or
//	                               effort not in the lists
//	PATCH /api/bots/{bot}          UpdateBot -> 200 Bot; 400 as above, also for a time zone Go
//	                               can't load; 404 for no such bot
//	DELETE /api/bots/{bot}         stops its run, removes it and its messages -> 204; 404
//	GET  /api/owner                Owner, with an empty name until it is set
//	PUT  /api/owner                Owner -> 204; 400 Error on a blank name
//	POST /api/bots/{bot}/messages  SendRequest -> 202; 400 Error on bad input
//	POST /api/bots/{bot}/stop      StopRequest -> 204, also when the run already ended
//	GET  /api/bots/stream          SSE: `bots` first, then `bots` again after any change in any bot:
//	                               a message stored, a run starting or ending, a bot created,
//	                               updated or deleted; ": ping" every 15 s
//	GET  /api/bots/{bot}/stream    SSE: `snapshot` first, then `snapshot` after every change and
//	                               `text` while a reply streams; ": ping" every 15 s
//
// A snapshot is the whole chat state and a `bots` event is the whole list, so a client replaces its
// state on each one; reconnecting is just a new first event.
package api

// SSE event names.
const (
	EventSnapshot = "snapshot"
	EventText     = "text"
	EventBots     = "bots"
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
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Persona      string `json:"persona"`
	Model        string `json:"model"`  // sonnet, opus or haiku
	Effort       string `json:"effort"` // low, medium or high
	Look         string `json:"look"`
	Colour       string `json:"colour"`
	Timezone     string `json:"timezone"` // an IANA name; a new bot starts with this Mac's
	PinnedAt     *int64 `json:"pinnedAt"` // unix ms, null when not pinned
	Preview      string `json:"preview"`  // the text of the latest chat line, "" when none
	Running      bool   `json:"running"`
	LastActivity int64  `json:"lastActivity"` // unix ms of the latest chat line, else of creation
}

// CreateBot makes a bot. An empty Model or Effort takes the default, sonnet and medium.
type CreateBot struct {
	Name    string `json:"name"`
	Persona string `json:"persona"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Look    string `json:"look"`
	Colour  string `json:"colour"`
}

// UpdateBot changes the fields that are set. Pinned true pins the bot if it is not pinned; false
// unpins it.
type UpdateBot struct {
	Name     *string `json:"name,omitempty"`
	Persona  *string `json:"persona,omitempty"`
	Model    *string `json:"model,omitempty"`
	Effort   *string `json:"effort,omitempty"`
	Look     *string `json:"look,omitempty"`
	Colour   *string `json:"colour,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
	Pinned   *bool   `json:"pinned,omitempty"`
}

// Owner is the owner's name.
type Owner struct {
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
	// RetryAt is set on a pending owner message that waits to run again after a rate limit or a
	// server error: unix ms when it is tried.
	RetryAt int64 `json:"retryAt,omitempty"`
}

// Notice is one memory or progress save: a quiet line after the owner message its run answered, in
// the order the saves were made. It is stored, so a reload shows it.
type Notice struct {
	ID    int64  `json:"id"`
	After string `json:"after"` // the ID of that message
	File  string `json:"file"`  // the file saved: "people.md", "progress/p1.md"
	At    int64  `json:"at"`    // unix ms
}

// Snapshot is the chat's whole state: the last 40 messages, oldest first, the notices after them,
// and the run in progress.
type Snapshot struct {
	Messages []Message `json:"messages"`
	Notices  []Notice  `json:"notices"`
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
