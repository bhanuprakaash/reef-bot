// Package api is the HTTP and SSE contract between reefd and the web app. web/src/api.gen.ts is
// generated from it.
//
//	GET  /?token=…                 swaps the launch token for the session cookie, 302 to /
//	GET  /api/bots                 []Bot: pinned bots first in pin order, then the rest by latest
//	                               activity, newest first
//	POST /api/bots                 CreateBot -> 201 Bot; 400 Error on a blank name or a model or
//	                               effort not in the lists
//	PATCH /api/bots/{bot}          UpdateBot -> 200 Bot; 400 as above, also for a time zone Go
//	                               can't load, a coding choice that is not one of the three or a
//	                               pin past MostPinned; 404 for no such bot
//	DELETE /api/bots/{bot}         stops its run, removes it and its messages -> 204; 404
//	GET  /api/owner                Owner, with an empty name until it is set; its avatar is picked
//	                               at random when reefd starts with none, and served as stored
//	PUT  /api/owner/avatar         OwnerAvatar -> 204; 400 Error for one that is not in Avatars,
//	                               which changes nothing
//	PUT  /api/owner/sidebar        SidebarWidth -> 204; 400 Error for one outside its limits
//	PUT  /api/owner                OwnerEdit -> 204; saves the trimmed name, and with From set
//	                               renames From to it in every persona, as a whole word, in the
//	                               same transaction; 400 Error on a blank name
//	GET  /api/home                 Home: the data folder
//	POST /api/home/show            opens the data folder in Finder -> 204
//	GET  /api/claude               Claude, checked on the first call, then as last checked
//	POST /api/claude/refresh       Claude, checked again
//	GET  /api/shared-memory        SharedMemory: me.md, people.md and the nightly tidy
//	GET  /api/shared-memory/{name}  SharedFile of me.md or people.md; 404 for any other name
//	PUT  /api/shared-memory/{name}  SharedFile -> 204: writes the file, with no card; 404 as above;
//	                               409 Error, nothing written, when the file isn't the one whose
//	                               Hash came with the text
//	GET  /api/usage                Usage: API-equivalent cost of runs and jobs, by day and by bot
//	GET  /api/busy                 Busy: the runs and jobs working now, across all bots
//	POST /api/first-run            Owner -> 201 Bot: sets the owner's name and answers with the
//	                               bot a fresh home starts with, Reef; 400 Error on a blank name,
//	                               404 Error, with no name set, when the home has no bot; 409 Error
//	                               once the name is set
//	GET  /api/backups              Backups: the copies of the data folder that can be restored
//	POST /api/backups/{name}/restore  stages that copy and stops reefd, whose next start puts it in
//	                               place -> 202; 404 Error for a name not in the list; 409 Error,
//	                               with nothing changed, when it can't be staged
//	GET  /api/connections          []Connection, Slack then GitHub, as they stand
//	POST /api/connections/slack/sign-in  SlackSignIn, or no body: starts Slack's browser sign-in ->
//	                               200 Connection, signing-in with its URL, which on a Mac opens in
//	                               the owner's browser; a sign-in already open is replaced; 400 Error
//	                               on what is no Client ID, or when none is given or stored
//	DELETE /api/connections/slack  deletes Slack's token; bots keep their switch -> 204, also when
//	                               signed out
//	GET  /oauth/slack              where Slack sends the browser back with code and state: a plain
//	                               page, 200 once Slack is connected, else 400; no cookie
//	POST /api/connections/github/sign-in  starts GitHub's device sign-in -> 200 Connection, signing-in
//	                               with its Code and URL, and on a Mac opens the URL in the owner's
//	                               browser (the desktop webview can't); reefd polls until the owner
//	                               approves, and a sign-in already running is replaced
//	DELETE /api/connections/github  deletes GitHub's token; bots keep their switch -> 204, also
//	                               when signed out
//	GET  /api/coding               CodingSettings: the models and the default cost limits
//	PUT  /api/coding               CodingSettings -> 200 CodingSettings; 400 Error for a model not
//	                               in the lists or the same model for both; a zero cost limit
//	                               keeps the stored one
//	GET  /api/repos                []Repo: the repos a job may work in
//	DELETE /api/repos/{repo}       forgets a repo; its jobs keep their paths -> 204; 404
//	GET  /api/bots/{bot}/jobs      JobPage of the bot's jobs before the query's before id, the
//	                               newest without one; 404 for no such bot
//	GET  /api/bots/{bot}/jobs/{job}  JobDetail of one of the bot's jobs; 404
//	POST /api/bots/{bot}/jobs/{job}/stop  stops a queued or running job -> 204, also when it
//	                               already ended; 404
//	POST /api/bots/{bot}/jobs/{job}/not-saved/{run}/show  opens in Finder the folder of what that run of
//	                               the job left that is no artifact -> 204; 404 for no such job or a run
//	                               with no such folder
//	POST /api/bots/{bot}/cards/{card}  AnswerCard -> 200 Card as it ended; a card no longer
//	                               pending comes back unchanged and nothing is done; 404
//	POST /api/bots/{bot}/cards/{card}/undo  -> 200 Undone: puts back what a card that applied at
//	                               once changed, or says why not and writes nothing; a second Undo
//	                               changes nothing; 400 Error for a card with nothing to undo; 404
//	POST /api/bots/{bot}/timers    NewRoutine -> 201 Timer; 400 Error on a blank name or prompt, a
//	                               schedule that is none of the three, or a name the bot has
//	PATCH /api/bots/{bot}/timers/{timer}  UpdateRoutine -> 200 Timer; 400 as above; 404
//	DELETE /api/bots/{bot}/timers/{timer} deletes a routine with its bookmarks, or cancels a
//	                               follow-up -> 204; 404; 409 for a follow-up that already ran or was
//	                               cancelled
//	POST /api/bots/{bot}/timers/{timer}/run  Run now: one run of the routine at once, its next slot
//	                               unchanged -> 202; 404
//	GET  /api/bots/{bot}/memory?file=<name>  MemoryText of one of the bot's own files the snapshot
//	                               lists (loops.md, done.md, progress/<id>.md, done/YYYY-MM.md); 400
//	                               for any other name; 404
//	POST /api/bots/{bot}/skills    SkillRequest -> 201 Skill; 400 Error whose text is the rule it
//	                               breaks (name, description or text), or the name is the bot's
//	PUT  /api/bots/{bot}/skills/{name}  SkillRequest -> 200 Skill; a different name renames the
//	                               skill and the timers naming it; 400 as above; 404
//	DELETE /api/bots/{bot}/skills/{name}  removes the skill, or a folder that is no skill, and its
//	                               name from every timer -> 204; 404
//	GET  /api/bots/{bot}/artifacts[?offset=<n>][&q=<text>]  ArtifactPage: 50 of the bot's artifacts, newest change
//	                               first, from the offset (0 by default) with the total; with q, only of
//	                               those whose name has it, in any case; 400 for an offset that is not a
//	                               number of 0 or more; 404 for no such bot
//	GET  /api/bots/{bot}/artifacts/{name}  ArtifactDetail: the artifact with its path and its
//	                               changes, newest first; 404
//	GET  /api/bots/{bot}/artifacts/{name}/content[?version=<sha>]  the file's bytes with the
//	                               Content-Type of its kind, nosniff, and for html and svg a sealing
//	                               Content-Security-Policy; an older version is one of its changes by
//	                               sha, else 404
//	GET  /api/bots/{bot}/artifacts/{name}/view[?version=<sha>]  View: a .view.json artifact read for
//	                               the page to draw; 404, also for any other kind
//	POST /api/bots/{bot}/artifacts/{name}/export  a drawn view as an HTML page -> 204: kept as
//	                               <name>.html in the home's exports/<bot>/ and shown in Finder; an
//	                               empty body 400, one over 5 MB 413; 404
//	DELETE /api/bots/{bot}/artifacts/{name}  removes the artifact with a commit -> 204; 404
//	POST /api/bots/{bot}/artifacts/{name}/show  opens the file in Finder (open -R) -> 204; 404
//	POST /api/bots/{bot}/messages  SendRequest -> 202; 400 Error on bad input
//	GET  /api/bots/{bot}/messages?before=<id>  History: up to 40 messages before that one; empty
//	                               when it is the first or no message of the bot has the id; 400
//	                               Error with no before; 404 for no such bot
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

// Job states. A job is queued until a slot is free, running while its session works, then ends as
// one of the others (interrupted is the moment after reefd restarted, before it resumes).
const (
	JobQueued      = "queued"
	JobRunning     = "running"
	JobNeedsInput  = "needs_input"
	JobDone        = "done"
	JobFailed      = "failed"
	JobStuck       = "stuck"
	JobLimited     = "limited"
	JobInterrupted = "interrupted"
	JobStopped     = "stopped"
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
	// Connections are the connections the bot may use: "slack", "github" and GitHub's groups
	// "github:code", "github:pulls", "github:issues", "github:ci". A new bot has none.
	Connections []string `json:"connections"`
	// Coding is what the bot may do with jobs: CodingOff (no code or explore jobs), CodingExplore or
	// CodingCode (explore and code jobs). A new bot has CodingOff.
	Coding string `json:"coding"`
	// Web is whether the bot may search the web in its runs and start research jobs. A new bot has
	// it off.
	Web bool `json:"web"`
	// LastBrief is unix ms of the bot's latest brief or routine run that couldn't run, 0 when none:
	// the sidebar marks the bot unread when it is newer than the owner last opened its chat.
	LastBrief int64 `json:"lastBrief"`
	// NeedsYou is whether the bot waits for the owner: a pending card, or a setup question or a job's
	// question the owner has sent no message since.
	NeedsYou bool `json:"needsYou"`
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

// MostPinned is how many bots the owner may pin.
const MostPinned = 15

// CodeJobSlots is how many code jobs run at once; the rest are queued.
const CodeJobSlots = 3

// OtherJobSlots is how many explore and research jobs run at once, beside the code jobs, which are
// heavy; the rest are queued.
const OtherJobSlots = 2

// UpdateBot changes the fields that are set. Pinned true pins the bot if it is not pinned; false
// unpins it. With MostPinned bots pinned, or more from before there was a limit, a new pin is refused.
type UpdateBot struct {
	Name     *string `json:"name,omitempty"`
	Persona  *string `json:"persona,omitempty"`
	Model    *string `json:"model,omitempty"`
	Effort   *string `json:"effort,omitempty"`
	Look     *string `json:"look,omitempty"`
	Colour   *string `json:"colour,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
	Pinned   *bool   `json:"pinned,omitempty"`
	// Connections replaces the bot's connections; each must be one Reef knows (as above).
	Connections *[]string `json:"connections,omitempty"`
	// Coding is CodingOff, CodingExplore or CodingCode; it applies from the bot's next run.
	Coding *string `json:"coding,omitempty"`
	// Web turns web search on or off; it applies from the bot's next run.
	Web *bool `json:"web,omitempty"`
}

// Coding choices of a bot.
const (
	CodingOff     = "off"     // no code or explore jobs
	CodingExplore = "explore" // may start explore jobs only
	CodingCode    = "code"    // may start code and explore jobs
)

// Owner is the owner's name and avatar. The avatar is one of Avatars, or whatever unknown value is
// stored. SidebarWidth is in px, 0 until the owner first resizes the sidebar: it is kept here because
// the app opens on a new port each launch, and the browser's own storage goes by port. A request
// that carries an Owner leaves both empty.
type Owner struct {
	Name         string `json:"name"`
	Avatar       string `json:"avatar"`
	SidebarWidth int    `json:"sidebarWidth"`
}

// SidebarWidth is the sidebar's new width in px, from SidebarLeast to SidebarMost.
type SidebarWidth struct {
	Width int `json:"width"`
}

// The limits of the sidebar's width.
const (
	SidebarLeast = 220
	SidebarMost  = 420
)

// OwnerAvatar is the owner's new avatar, one of Avatars.
type OwnerAvatar struct {
	Avatar string `json:"avatar"`
}

// Avatars are the owner's 12 avatars, in the order Settings shows them.
var Avatars = []string{"shell", "drop", "anchor", "lighthouse", "sailboat", "waves", "sun", "moon",
	"buoy", "compass", "gem", "island"}

// OwnerEdit is the owner's new name. From is the name the personas hold: set when a rename ends,
// it becomes Name in every persona; empty saves only the name.
type OwnerEdit struct {
	Name string `json:"name"`
	From string `json:"from"`
}

// SendRequest is a chat message from the owner. ID is made by the client; sending the same ID twice
// stores one message. Question is the id of the setup question it answers, which may be an earlier one
// the owner went back to; 0 when none was open.
type SendRequest struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Question int64  `json:"question,omitempty"`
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
	// Queued is set on a pending owner message that is due and waits for a free engine.
	Queued bool `json:"queued,omitempty"`
	// Brief is set on a bot message a routine or follow-up run left: its badge, brief status lines or
	// error box. Text is "" when it couldn't run.
	Brief *Brief `json:"brief,omitempty"`
	// Jobs are the jobs a bot message took when they ended: its badges, "<Kind> N · <state>", each
	// opening the job. The bot's reply to a job end has them; an owner message has none.
	Jobs []JobBadge `json:"jobs,omitempty"`
	// Question is the id of the setup question an owner message answers, which may be an earlier one
	// they went back to.
	Question int64 `json:"question,omitempty"`
}

// JobBadge is a job a bot message took and the state it ended in (a job state: "done", "failed",
// "needs_input", "stuck" or "limited").
type JobBadge struct {
	ID    string `json:"id"` // the job's id, "j" and six hex digits
	State string `json:"state"`
	Kind  string `json:"kind"`           // "code", "explore" or "research"
	Goal  string `json:"goal,omitempty"` // what it was asked to do; "" on a reply stored before badges had it
}

// Brief is what the chat shows with a timer run's message: a badge with the timer's name and the
// time it ran, the brief status lines Reef adds at the top of the bubble (empty for an on-time, full
// brief), or the error box of a run that couldn't run.
type Brief struct {
	Timer int64  `json:"timer"` // the routine or follow-up; the badge opens a routine in Work
	Kind  string `json:"kind"`  // TimerRoutine or TimerFollowup
	Name  string `json:"name"`
	Ran   int64  `json:"ran"` // unix ms when it fired, which the badge shows
	// Lines are "Late: ran at 9:02, due at 8:30; Reef wasn't running or the Mac was asleep", the failed
	// and half-read lines, and "Closed: …" for each open item the run closed.
	Lines []string `json:"lines"`
	Error string   `json:"error,omitempty"` // "Couldn't run: …", the whole text of the error box
}

// Timer kinds.
const (
	TimerRoutine  = "routine"  // the owner's schedule
	TimerFollowup = "followup" // a one-off run the bot set for itself
)

// Timer is a routine, or a follow-up whose run hasn't ended, as Work lists it.
type Timer struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Schedule is a routine's "daily HH:MM", "weekdays HH:MM", "fridays HH:MM" (or another
	// weekday) or "every Nm", in the bot's time zone; "" for a follow-up.
	Schedule string `json:"schedule"`
	Prompt   string `json:"prompt"`
	Paused   bool   `json:"paused"`
	// Next is its next run, in unix ms; null when paused, and for a follow-up that is due and waits to
	// run.
	Next *int64 `json:"next"`
	// Skills are the names of the bot's skills its run gets in its first message.
	Skills []string `json:"skills"`
	// LastOutcome is how its latest fire ended: told, quiet, skipped, failed or waiting; "" before
	// it first fires. LastOutcomeAt is when, in unix ms, null with it.
	LastOutcome   string `json:"last_outcome"`
	LastOutcomeAt *int64 `json:"last_outcome_at"`
	// Running is whether a fire of it is about to run or running, from its slot or Run now.
	Running bool `json:"running"`
	// RetryAt is when a fire that a rate limit, a Claude server error or no internet put back runs
	// again, in unix ms; null with none waiting.
	RetryAt *int64 `json:"retry_at"`
}

// NewRoutine makes a routine in Work. Schedule is as Timer's; each of Skills must be one of the
// bot's skills.
type NewRoutine struct {
	Name     string   `json:"name"`
	Schedule string   `json:"schedule"`
	Prompt   string   `json:"prompt"`
	Paused   bool     `json:"paused"`
	Skills   []string `json:"skills"`
}

// UpdateRoutine changes the fields that are set, at once, with no card.
type UpdateRoutine struct {
	Name     *string   `json:"name,omitempty"`
	Schedule *string   `json:"schedule,omitempty"`
	Prompt   *string   `json:"prompt,omitempty"`
	Paused   *bool     `json:"paused,omitempty"`
	Skills   *[]string `json:"skills,omitempty"`
}

// Notice is one memory, progress, persona or artifact save, a follow-up the bot cancelled, an item the
// owner said is done, or a routine's skill that is gone or broken: a quiet line after the owner message
// its run answered (a job's file: after the message that tells the bot the job ended), in the order the
// saves were made. It is stored, so a reload shows it.
type Notice struct {
	ID    int64  `json:"id"`
	After string `json:"after"` // the ID of that message; "" or an id of no message shows at the end
	File  string `json:"file"`  // the file saved: "people.md", "progress/p1.md", "artifacts/job-hunt.md"
	// Tool is the tool that saved it: "remember", "save_progress", "set_skill", …; for an artifact
	// "Write" when the bot added the file, "Edit" when it changed it and "job" when a job added or updated it;
	// "not_committed" when the file is saved but its change is not in History.
	// "skill_gone" is a routine whose skill is gone or broken, and File is the line itself.
	// "cancel_followup" is a follow-up the bot cancelled, and File is its name.
	// "resolve_item" is an open item the bot closed when the owner said it's done, and File is its line.
	Tool string `json:"tool"`
	At   int64  `json:"at"` // unix ms
}

// Question is a setup question the bot asked with its ask tool: shown after the bot message that
// asked, with its options. The owner's answer goes back as an ordinary message.
type Question struct {
	ID       int64    `json:"id"`
	After    string   `json:"after"` // the ID of the bot message that asked
	Question string   `json:"question"`
	Options  []string `json:"options"`
	N        int      `json:"n"`  // which question this is
	Of       int      `json:"of"` // how many the bot plans
}

// Skill is one of the bot's skills: the owner's own way of doing a task, which the bot reads before
// doing it. Text is what follows SKILL.md's frontmatter; UsedBy are the names of the routines and
// follow-ups that name it.
type Skill struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Text        string   `json:"text"`
	UsedBy      []string `json:"usedBy"`
}

// BrokenSkill is a folder in the bot's skills folder that is no skill, and why. The bot never sees it;
// the owner can delete it. UsedBy are the names of the timers that name it.
type BrokenSkill struct {
	Name   string   `json:"name"`
	Reason string   `json:"reason"`
	UsedBy []string `json:"usedBy"`
}

// SkillRequest is the owner's own save of a skill, at once, with no card.
type SkillRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Text        string `json:"text"`
}

// MemoryFile is one of the bot's own memory files for the Memory tab: its first line without the
// heading mark, and how many lines it has.
type MemoryFile struct {
	Name  string `json:"name"` // "loops.md", "done.md", "progress/p1.md", "done/2026-10.md"
	About string `json:"about"`
	Lines int    `json:"lines"`
}

// MemoryText is the whole text of one of the bot's memory files.
type MemoryText struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// SharedFile is me.md or people.md for the owner to edit. Hash is the hash of Text as it was read:
// a PUT carrying it writes only if the file still has that text.
type SharedFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
	Hash string `json:"hash"`
}

// Snapshot is the chat's whole state: the last 40 messages, oldest first, the notices and cards
// after them, the run in progress, the bot's routines, follow-ups and jobs for Work, and its
// skills and own memory files for the Memory tab.
type Snapshot struct {
	Messages []Message `json:"messages"`
	// More says a message older than the first here exists.
	More    bool     `json:"more"`
	Notices []Notice `json:"notices"`
	// Questions are the setup questions the bot asked with its ask tool, each after its reply.
	Questions []Question `json:"questions"`
	Cards     []Card     `json:"cards"`
	Running   *Running   `json:"running"`
	// Timers are the bot's routines, by name, then its follow-ups whose run hasn't ended, soonest first.
	Timers []Timer `json:"timers"`
	// Jobs are the bot's queued and running jobs and its 25 newest, newest first. JobCount is how
	// many jobs it has in all; View all jobs pages through GET /api/bots/{bot}/jobs.
	Jobs         []Job         `json:"jobs"`
	JobCount     int           `json:"jobCount"`
	Skills       []Skill       `json:"skills"`
	BrokenSkills []BrokenSkill `json:"brokenSkills"`
	Files        []MemoryFile  `json:"files"`
	// Artifacts are the bot's newest 50 artifacts, newest change first; GET /api/bots/{bot}/artifacts
	// has the rest.
	Artifacts []Artifact `json:"artifacts"`
}

// ArtifactPage is a page of the bot's artifacts, newest change first, and how many it has: of those a
// search found, when there was one.
type ArtifactPage struct {
	Artifacts []Artifact `json:"artifacts"`
	Total     int        `json:"total"`
}

// Artifact is one file a bot made for the owner.
type Artifact struct {
	Name    string `json:"name"`    // the file name, the artifact's id in URLs
	Kind    string `json:"kind"`    // "markdown", "image", "svg", "csv", "pdf", "html", "view" or "file"
	Size    int64  `json:"size"`    // bytes
	Created int64  `json:"created"` // unix ms of its first change
	Updated int64  `json:"updated"` // unix ms of its last change
	Job     string `json:"job"`     // the id of the job that made it, "" when the bot did
	// Peek is how a markdown, CSV or plain text file begins, up to 2 KB, for its card in the profile: only the
	// list route reads it, and it is "" for any other kind or one that is no text.
	Peek string `json:"peek"`
}

// ArtifactVersion is one change of an artifact.
type ArtifactVersion struct {
	Version string `json:"version"` // the change's id
	At      int64  `json:"at"`      // unix ms
	Change  string `json:"change"`  // "Updated job-hunt.md", "Added job-hunt.md"
}

// ArtifactDetail is an Artifact's fields, with where the file is and how it changed.
type ArtifactDetail struct {
	Name    string            `json:"name"`
	Kind    string            `json:"kind"`
	Size    int64             `json:"size"`
	Created int64             `json:"created"`
	Updated int64             `json:"updated"`
	Job     string            `json:"job"`
	Path    string            `json:"path"`    // the file's full path on disk
	History []ArtifactVersion `json:"history"` // newest first
}

// View is a .view.json artifact as the page draws it. A file that is no view at all has only Why.
type View struct {
	Title  string      `json:"title"`
	Sub    string      `json:"sub"`
	Blocks []ViewBlock `json:"blocks"`
	Why    string      `json:"why"` // why nothing can be drawn, "" for a view
}

// ViewBlock is one part of a View. Type says which fields it has; "bad" is a block that can't be
// drawn, with Why in words that name it.
type ViewBlock struct {
	Type    string       `json:"type"` // "text", "stats", "chart", "table", "timeline", "callout", "steps", "flow", "row", "page" or "bad"
	Title   string       `json:"title,omitempty"`
	Text    string       `json:"text,omitempty"`    // text and callout: Markdown
	Tone    string       `json:"tone,omitempty"`    // callout: "good", "warn", "bad", "info" or ""
	Items   []ViewItem   `json:"items,omitempty"`   // stats, timeline and steps
	Kind    string       `json:"kind,omitempty"`    // chart: "line", "bar", "stacked" or "donut"
	Unit    string       `json:"unit,omitempty"`    // chart
	Labels  []string     `json:"labels,omitempty"`  // chart
	Series  []ViewSeries `json:"series,omitempty"`  // chart: each has a value a label
	Columns []string     `json:"columns,omitempty"` // table
	Rows    [][]ViewCell `json:"rows,omitempty"`    // table: each has a cell a column
	Nodes   []ViewNode   `json:"nodes,omitempty"`   // flow
	Edges   []ViewEdge   `json:"edges,omitempty"`   // flow: each joins two of the nodes
	Blocks  []ViewBlock  `json:"blocks,omitempty"`  // row: none is a row
	File    string       `json:"file,omitempty"`    // page: the name of an .html artifact
	Height  int          `json:"height,omitempty"`  // page: in pixels, 0 when the file gives none
	Why     string       `json:"why,omitempty"`     // bad
}

// ViewItem is a figure of stats, an entry of a timeline or one of the steps.
type ViewItem struct {
	Title string    `json:"title"`           // a figure's label
	Value *ViewCell `json:"value,omitempty"` // stats
	Note  string    `json:"note,omitempty"`  // stats
	Tone  string    `json:"tone,omitempty"`  // stats, as ViewBlock's
	When  string    `json:"when,omitempty"`  // timeline
	State string    `json:"state,omitempty"` // timeline: "done", "now" or "next"
	Text  string    `json:"text,omitempty"`  // timeline, and steps: Markdown
}

// ViewCell is a text, a number when Number is set, or a coloured tag.
type ViewCell struct {
	Text   string   `json:"text,omitempty"`
	Number *float64 `json:"number,omitempty"`
	Tag    bool     `json:"tag,omitempty"`
	Tone   string   `json:"tone,omitempty"` // a tag's, as ViewBlock's
}

// ViewSeries is one named line, set of bars or ring of a chart.
type ViewSeries struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

// ViewNode is one box of a flow.
type ViewNode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Note  string `json:"note,omitempty"`
	Tone  string `json:"tone,omitempty"` // as ViewBlock's
}

// ViewEdge is one arrow of a flow, between the ids of two nodes.
type ViewEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label,omitempty"`
}

// History is a page of older chat: up to 40 messages before the one asked for, oldest first, with
// the notices, setup questions and ended cards of those messages. Pending and answered cards are
// always in the Snapshot.
type History struct {
	Messages  []Message  `json:"messages"`
	Notices   []Notice   `json:"notices"`
	Questions []Question `json:"questions"`
	Cards     []Card     `json:"cards"`
	// More says a message older than this page's first exists.
	More bool `json:"more"`
}

// Job is a job as Work lists it.
type Job struct {
	ID      string `json:"id"` // "j" and six hex digits
	Goal    string `json:"goal"`
	Kind    string `json:"kind"`    // "code", "explore" or "research"
	Repo    string `json:"repo"`    // the repo's folder name; "" for a research job
	State   string `json:"state"`   // one of the Job states
	Created int64  `json:"created"` // unix ms
	// Started is unix ms when its current run, the first or a follow-up's, left the queue; Created
	// until its first does.
	Started int64 `json:"started"`
	// Ended is unix ms when the job last stopped working; 0 while it works or waits.
	Ended int64 `json:"ended"`
	// Step is a running job's latest tool call; a research job's is `Searching the web for "x"…` or
	// `Reading <url>`. "" before its first.
	Step string `json:"step"`
	// Ahead is how many queued jobs, of any bot, in its pool (code, or explore and research) start
	// before this one; 0 unless it is queued.
	Ahead int `json:"ahead"`
}

// JobPage is a page of a bot's jobs, newest first.
type JobPage struct {
	Jobs []Job `json:"jobs"`
	// More says a job older than this page's last exists.
	More bool `json:"more"`
}

// JobDetail is one job as its dialog shows it.
type JobDetail struct {
	Job    Job    `json:"job"`
	Branch string `json:"branch"`
	// Report is the job's report, or the words our code gave a job that was cut off before or in its
	// session; "" until its session ends, so a code job's is there while its verifier runs.
	Report string `json:"report"`
	// Error is why the job failed, such as a check that exited non-zero after a report that says
	// success, or what cut off its check or push; "" otherwise.
	Error string `json:"error"`
	// Verdict is the verifier's: "pass", "fail" or "blocked"; "" until it has run.
	Verdict string `json:"verdict"`
	// Checks are the commands the brief named or, when it named none, the tests the verifier found, and
	// the exit code each gave; in the order given.
	Checks []JobCheck `json:"checks"`
	// Push is the outcome of the push as stored, "" until there is one: the PR's URL, "pushed, no
	// PR (…)", "pushed, PR not opened: …", "pushed, PR not checked: …" or "not pushed: …". PR is the
	// job's latest PR's URL, "" when none.
	Push string  `json:"push"`
	PR   string  `json:"pr"`
	USD  float64 `json:"usd"`
	Runs int     `json:"runs"` // 1, and one more for each follow-up
	// Model is what the job's latest run works on, sonnet, opus or haiku; for a queued job, what it
	// will start on as the settings are now. "" for a job from before it was kept.
	Model string `json:"model"`
	// NotSaved is what the job's runs left that is no artifact and is still kept, newest run first.
	NotSaved []NotSaved `json:"not_saved"`
}

// NotSaved is what one run of a job left that is no artifact: the names in its folder.
type NotSaved struct {
	Run   int      `json:"run"`
	Files []string `json:"files"`
}

// JobCheck is one check of a job and its exit code; Exit is null when it never ran.
type JobCheck struct {
	Command string `json:"command"`
	Exit    *int   `json:"exit"`
}

// Card kinds.
const (
	CardSend    = "send"    // a Slack message: Send or Discard
	CardMemory  = "memory"  // a me.md or people.md change: Approve or Discard
	CardPersona = "persona" // a new persona: Set or Discard
	// CardRoutine is a routine the bot proposed with set_routine: Set it, Edit first or Discard.
	CardRoutine = "routine"
	// CardFollowup is a follow-up the bot set: Set or Discard.
	CardFollowup = "followup"
	// CardSkill is a skill the bot saved: Save it, Edit first or Discard.
	CardSkill = "skill"
	// CardJob is a code job the bot started after an outside read: Start or Discard.
	CardJob = "job"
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

// Card.Undo of a card that applied at once: open while it can be tried, undone after.
const (
	UndoOpen   = "open"
	UndoUndone = "undone"
)

// Card is an action waiting for, or done by, the owner's click, or one that applied at once because
// they asked for it. It shows after the owner message
// its run answered, like a notice; the chat puts it under that run's reply once there is one.
type Card struct {
	ID      int64  `json:"id"`
	After   string `json:"after"` // the ID of that message; "" or an id of no message shows at the end
	Kind    string `json:"kind"`
	Channel string `json:"channel,omitempty"` // send: the channel or user id, as the bot gave it
	Label   string `json:"label,omitempty"`   // send: who or where, as the bot said it, e.g. "Sam Lee"; "" when Name is "You" and it meant the owner
	Name    string `json:"name,omitempty"`    // send: "You" for the owner's own id, else the name Slack gives for Channel; "" when it gave none
	ReplyTo string `json:"replyTo,omitempty"` // send: the thread's ts, when a reply
	File    string `json:"file,omitempty"`    // memory: "me.md" or "people.md"
	Old     string `json:"old,omitempty"`     // memory: the text an edit replaces, "" adds a line; persona: the persona it changes
	// Needs are the sources a persona's job uses, or a routine's instruction names (none when it removes
	// or pauses the routine), on or off: a connection as Bot.Connections names it, "coding" or "web".
	Needs  []string `json:"needs,omitempty"`
	Text   string   `json:"text"`            // as the bot proposed it
	Final  string   `json:"final,omitempty"` // what was sent or applied, when the owner edited it
	State  string   `json:"state"`
	Result string   `json:"result,omitempty"` // why it failed or went stale, or what Slack answered
	At     int64    `json:"at"`               // unix ms when it was proposed
	Ended  int64    `json:"ended"`            // unix ms when it last changed state; 0 while pending
	// Routine is a routine card's change; Text is its instruction, which Edit first edits.
	Routine *RoutineChange `json:"routine,omitempty"`
	// Followup is a follow-up card's name and time; Text is its instruction.
	Followup *FollowupChange `json:"followup,omitempty"`
	// Skill is a skill card's change; Text is the skill's text, which Edit first edits.
	Skill *SkillChange `json:"skill,omitempty"`
	// Job is a job card's job; Text is the job's goal, or a follow-up's words.
	Job *JobChange `json:"job,omitempty"`
	// Undo is UndoOpen or UndoUndone for a done card that applied at once, else absent.
	Undo string `json:"undo,omitempty"`
}

// Undone answers an Undo: the card as it is now. Why is "" when it is undone. Else nothing was
// written, and Before, After and Now are what the card changed, as it was and as the bot made it, and
// what there is now.
type Undone struct {
	Card   Card   `json:"card"`
	Why    string `json:"why"`
	Before string `json:"before"`
	After  string `json:"after"`
	Now    string `json:"now"`
}

// JobChange is the job a job card starts or continues.
type JobChange struct {
	Repo string `json:"repo"` // the repo it works in, by name and path; "" for research and a follow-up
	Path string `json:"path"`
	Kind string `json:"kind"`           // code, explore or research
	Job  string `json:"job,omitempty"`  // the job a follow-up card continues
	Goal string `json:"goal,omitempty"` // that job's goal; none on a card stored before cards had it
	// Ref, Check, Minutes and USD are the ref a start card's job begins from, the commands its
	// verifier runs and its limits, each only when the brief has it.
	Ref     string   `json:"ref,omitempty"`
	Check   []string `json:"check,omitempty"`
	Minutes float64  `json:"minutes,omitempty"`
	USD     float64  `json:"usd,omitempty"`
}

// CodingSettings are the models the coding agent runs on, which must differ, and the default cost
// limit in dollars of each kind of session that has none of its own. A zero in a PUT keeps the
// stored limit.
type CodingSettings struct {
	JobModel      string  `json:"jobModel"`      // the model a job runs on; sonnet, opus or haiku
	VerifierModel string  `json:"verifierModel"` // the model a verifier runs on
	CodeUSD       float64 `json:"codeUSD"`
	ExploreUSD    float64 `json:"exploreUSD"`
	ResearchUSD   float64 `json:"researchUSD"`
	VerifierUSD   float64 `json:"verifierUSD"`
}

// Repo is a repo a job may work in. Settings lists them, each with Remove.
type Repo struct {
	ID   int64  `json:"id"`
	Name string `json:"name"` // the folder's name
	Path string `json:"path"`
}

// SkillChange is what a skill card saves: the whole skill as the bot proposed it, and Old, the
// whole SKILL.md as it was then, "" for a new skill.
type SkillChange struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Text        string `json:"text"`
	Old         string `json:"old"`
}

// RoutineChange is what a routine card sets: the whole routine as the bot proposed it, and the
// routine as it was then, null for a new one.
type RoutineChange struct {
	Name     string   `json:"name"`
	Schedule string   `json:"schedule"`
	Paused   bool     `json:"paused"`
	Remove   bool     `json:"remove"`
	RenameTo string   `json:"renameTo,omitempty"`
	Skills   []string `json:"skills"`
	Old      *Routine `json:"old"`
	Next     *int64   `json:"next"` // unix ms of its first run if it were set now; null when paused or removed
}

// Routine is a routine's settings, as a routine card shows what it changes.
type Routine struct {
	Name     string   `json:"name"`
	Schedule string   `json:"schedule"`
	Prompt   string   `json:"prompt"`
	Paused   bool     `json:"paused"`
	Skills   []string `json:"skills"`
}

// FollowupChange is the follow-up a follow-up card sets.
type FollowupChange struct {
	Name   string   `json:"name"`
	At     int64    `json:"at"` // unix ms when it runs
	Skills []string `json:"skills"`
}

// AnswerCard is the owner's click. Accept sends, applies or sets the card (Text, when set, is the
// owner's edit and is what goes out); otherwise the card is discarded.
type AnswerCard struct {
	Accept bool    `json:"accept"`
	Text   *string `json:"text,omitempty"`
}

// Connection is one of the owner's connections as Reef sees it. Reef signs the owner in and keeps
// the token.
type Connection struct {
	Name string `json:"name"` // "slack" or "github"
	// Status is "connected"; "needs-auth" (the sign-in was lost: sign in again); "failed" (the stored
	// sign-in couldn't be read); "signing-in"; or "missing" (signed out).
	Status string `json:"status"`
	Login  string `json:"login,omitempty"` // who is signed in, once they have been: GitHub's login, Slack's workspace
	Code   string `json:"code,omitempty"`  // GitHub: the code to enter while signing in
	// URL is where the owner finishes the sign-in, while signing in; for Slack while missing, where
	// they create the Slack app it needs.
	URL string `json:"url,omitempty"`
	// Error is why the latest sign-in failed, or why the token couldn't be read.
	Error string `json:"error,omitempty"`
}

// SlackSignIn is what starts Slack's sign-in.
type SlackSignIn struct {
	// ClientID is that of the owner's own Slack app; without it, the one of the last sign-in.
	ClientID string `json:"clientId,omitempty"`
}

// Connection statuses.
const (
	ConnectionConnected = "connected"
	ConnectionNeedsAuth = "needs-auth"
	ConnectionFailed    = "failed"
	ConnectionMissing   = "missing"
	ConnectionSigningIn = "signing-in"
)

// Home is where Reef keeps its data.
type Home struct {
	Path string `json:"path"` // "~/.reef": under the owner's home, written from "~"
}

// Backups are the copies of the data folder, newest first. Failed is the sentence for why the latest
// daily copy failed, "" when it did not.
type Backups struct {
	Copies []Backup `json:"copies"`
	Failed string   `json:"failed"`
}

// Backup is one copy. BeforeRestore says it holds what a restore replaced; else it is a daily copy.
type Backup struct {
	Name          string `json:"name"`
	Made          int64  `json:"made"` // unix ms
	BeforeRestore bool   `json:"beforeRestore"`
}

// Claude is the owner's Claude Code as reefd last checked it.
type Claude struct {
	Path     string `json:"path"` // "" when there is no `claude` on PATH
	Version  string `json:"version"`
	Minimum  string `json:"minimum"` // the oldest version Reef runs
	SignedIn bool   `json:"signedIn"`
	Method   string `json:"method"` // "subscription" or "API key", when signed in
	// Problem is "" when it works, else "missing", "old", "signed-out" or "unchecked" (the check
	// itself failed: Error says how, and nothing is kept). Below the minimum, or missing, no run
	// starts claude.
	Problem string `json:"problem"`
	Fix     string `json:"fix"`   // the command that fixes Problem
	Error   string `json:"error"` // why the check failed, for "unchecked"
}

// Claude problems.
const (
	ClaudeMissing   = "missing"
	ClaudeOld       = "old"
	ClaudeSignedOut = "signed-out"
	ClaudeUnchecked = "unchecked"
)

// SharedMemory is what Settings › Shared memory shows.
type SharedMemory struct {
	Files  []MemoryFile `json:"files"`  // me.md, then people.md
	TidyAt string       `json:"tidyAt"` // the nightly tidy's time in each bot's zone ("03:00")
	Tidies []BotTidy    `json:"tidies"` // each bot's latest tidy, in bot order; a bot with none is left out
}

// BotTidy is how a bot's latest nightly tidy went.
type BotTidy struct {
	Bot   string `json:"bot"`   // the bot's name
	State string `json:"state"` // TidyOK, TidyFailed or TidyRetrying
	At    int64  `json:"at"`    // unix ms: when the tidy ended, or for TidyRetrying when it runs again
	Error string `json:"error"` // why it failed, for TidyFailed
}

// Tidy states are the values BotTidy.State takes.
const (
	TidyOK       = "ok"
	TidyFailed   = "failed"
	TidyRetrying = "retrying" // waiting out a rate limit
)

// Usage is the API-equivalent cost of runs and jobs, from claude's own numbers, in USD. Days are
// this Mac's local days; the last 7 are today and the 6 before it.
type Usage struct {
	Today float64    `json:"today"`
	Week  float64    `json:"week"`
	Jobs  float64    `json:"jobs"` // the jobs' part of Week
	Days  []UsageDay `json:"days"` // 7, oldest first, today last
	Bots  []UsageBot `json:"bots"` // each bot with a cost in the last 7 days, most first
}

// Busy is the work in progress: the open runs of every kind and the running jobs. Quitting stops
// them.
type Busy struct {
	Runs int `json:"runs"`
	Jobs int `json:"jobs"`
}

// UsageDay is one day's cost.
type UsageDay struct {
	Date string  `json:"date"` // "2026-12-05"
	USD  float64 `json:"usd"`
}

// UsageBot is one bot's cost over the last 7 days, its jobs' included.
type UsageBot struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Look   string  `json:"look"`
	Colour string  `json:"colour"`
	USD    float64 `json:"usd"`
	Jobs   float64 `json:"jobs"` // the jobs' part of USD
}

// Running is the chat run in progress; a timer run is never shown. Its reply shows only once
// committed, as a Message.
// The web shows three soft dots in the bot's colour, then Status when set.
type Running struct {
	RunID  int64  `json:"runId"`
	Status string `json:"status"` // the latest tool call's sentence; live only, never stored
}
