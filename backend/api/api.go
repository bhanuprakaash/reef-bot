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
//	POST /api/first-run            Owner -> 201 Bot: sets the owner's name and replaces the seeded
//	                               bot with the catch-up bot, Slack on; 400 Error on a blank name,
//	                               409 Error once the name is set
//	GET  /api/connections          []Connection, probed on the first call, then as last probed
//	POST /api/connections/refresh  []Connection, probed again (after a sign-in in Claude Code)
//	POST /api/bots/{bot}/cards/{card}  AnswerCard -> 200 Card as it ended; a card no longer
//	                               pending comes back unchanged and nothing is done; 404
//	POST /api/bots/{bot}/messages  SendRequest -> 202; 400 Error on bad input
//	POST /api/bots/{bot}/stop      StopRequest -> 204, also when the run already ended
//	GET  /api/bots/stream          SSE: `bots` first, then `bots` again after any change in any bot:
//	                               a message stored, a run starting or ending, a bot created,
//	                               updated or deleted; ": ping" every 15 s
//	GET  /api/bots/{bot}/stream    SSE: `snapshot` first, then `snapshot` after every change;
//	                               ": ping" every 15 s
//
// A snapshot is the whole chat state and a `bots` event is the whole list, so a client replaces its
// state on each one; reconnecting is just a new first event.
package api

// SSE event names.
const (
	EventSnapshot = "snapshot"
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
	// Connections are the connections the bot may use: "slack". A new bot has none.
	Connections []string `json:"connections"`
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
	// Connections replaces the bot's connections; each must be one Reef knows ("slack").
	Connections *[]string `json:"connections,omitempty"`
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

// Notice is one memory, progress or persona save: a quiet line after the owner message its run answered, in
// the order the saves were made. It is stored, so a reload shows it.
type Notice struct {
	ID    int64  `json:"id"`
	After string `json:"after"` // the ID of that message
	File  string `json:"file"`  // the file saved: "people.md", "progress/p1.md"
	At    int64  `json:"at"`    // unix ms
}

// Snapshot is the chat's whole state: the last 40 messages, oldest first, the notices and cards
// after them, and the run in progress.
type Snapshot struct {
	Messages []Message `json:"messages"`
	Notices  []Notice  `json:"notices"`
	Cards    []Card    `json:"cards"`
	Running  *Running  `json:"running"`
}

// Card kinds.
const (
	CardSend    = "send"    // a Slack message: Send or Discard
	CardMemory  = "memory"  // a me.md change: Approve or Discard
	CardPersona = "persona" // a new persona after setup: Set or Discard
)

// Card states. A card is pending until the owner answers it; answered while its action runs; then
// done, failed or stale. Pending also ends as discarded (the owner's Discard) or replaced (a newer
// send to the same channel and thread). Unsure is a card reefd stopped in while answered: it may
// have been sent ("May have been sent — check Slack") and is never acted on again.
const (
	CardPending   = "pending"
	CardAnswered  = "answered"
	CardDone      = "done"
	CardFailed    = "failed"
	CardStale     = "stale"
	CardDiscarded = "discarded"
	CardReplaced  = "replaced"
	CardUnsure    = "unsure"
)

// Card is an action waiting for, or done by, the owner's click. It shows after the owner message
// its run answered, like a notice.
type Card struct {
	ID      int64  `json:"id"`
	After   string `json:"after"` // the ID of that message
	Kind    string `json:"kind"`
	Channel string `json:"channel,omitempty"` // send: the channel or user id, as the bot gave it
	Label   string `json:"label,omitempty"`   // send: who or where, as the bot said it, e.g. "Sam Lee"
	ReplyTo string `json:"replyTo,omitempty"` // send: the thread's ts, when a reply
	File    string `json:"file,omitempty"`    // memory: "me.md"
	Old     string `json:"old,omitempty"`     // memory: the text an edit replaces; "" adds a line
	Text    string `json:"text"`              // as the bot proposed it
	Final   string `json:"final,omitempty"`   // what was sent or applied, when the owner edited it
	State   string `json:"state"`
	Result  string `json:"result,omitempty"` // why it failed or went stale, or what Slack answered
	At      int64  `json:"at"`               // unix ms when it was proposed
}

// AnswerCard is the owner's click. Accept sends, applies or sets the card (Text, when set, is the
// owner's edit and is what goes out); otherwise the card is discarded.
type AnswerCard struct {
	Accept bool    `json:"accept"`
	Text   *string `json:"text,omitempty"`
}

// Connection is one of the owner's connections as Reef sees it. Slack is borrowed: Claude Code's
// own Slack connector.
type Connection struct {
	Name string `json:"name"` // "slack"
	// Status is "connected"; "needs-auth" (sign in again in Claude Code, /mcp); "failed"; or
	// "missing", when Claude Code has no such connector.
	Status string `json:"status"`
}

// Connection statuses.
const (
	ConnectionConnected = "connected"
	ConnectionNeedsAuth = "needs-auth"
	ConnectionFailed    = "failed"
	ConnectionMissing   = "missing"
)

// Running is the run in progress. Its reply shows only once committed, as a Message.
// The web shows three soft dots in the bot's colour, then Status when set.
type Running struct {
	RunID  int64  `json:"runId"`
	Status string `json:"status"` // the latest tool call's sentence; live only, never stored
}
