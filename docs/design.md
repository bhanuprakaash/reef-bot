# Design

The map of Reef Bot: its parts, their boundaries, and the invariants a change must keep. Words are
defined in [GLOSSARY.md](../GLOSSARY.md); how tests and CI work is in [testing.md](testing.md).
Details live in the code and each feature's `behaviours.md`; history lives in git.

## What it is

Your own team of bots on your Mac. You make a bot for a job and chat with it. Underneath, every
message, schedule and finished job is an event that starts a short run. A run reads and writes
durable stores (memory, cards, jobs), so a chat never ends while each model session stays short.
Anything that reaches other people waits for the owner's click.

**Non-goals (for now):** a browser that acts (clicks, signs in), shopping, a skill marketplace, chat
surfaces other than the app, notifications, a secrets vault (so bots never save secrets), a
cross-bot "Now" view, Intel Macs, users other than the owner.

## Architecture

### Processes

```
Tauri shell ── one reefd (Go) ── one engine (Bun) per run or job ── claude
                  │
                  └── React UI over HTTP + SSE, served by reefd
```

- **reefd owns all logic and state:** bots, sessions, timers, cards, jobs, SQLite, memory files and
  the HTTP + SSE API. The UI and the engine hold no state of their own.
- **The engine only runs the Agent SDK's `query()`.** It streams every SDK message to Go and asks Go
  for every `canUseTool`, hook and tool call (JSON-RPC 2.0, one message per line on stdin/stdout).
  One engine serves one run, so Go always knows which bot is calling.
- **Reef's own tools are in-process MCP servers in the engine,** defined by Go in `run` and answered
  by Go (`callTool`). They use the MCP SDK's low-level handlers: `tool()` would rewrite our schemas.
- **A run's outcome is the `run` request's answer,** sent even when the SDK throws after a result.
  Go never decodes the SDK's result message, and fails the run on `is_error`.
- **reefd passes the engine an allowlisted environment,** so tests reach the fakes without product
  code knowing about them. reefd never sets `CLAUDE_CODE_OAUTH_TOKEN` itself.
- **`claude` is the owner's installed CLI,** found by one lookup (`claude.Find`) at each use and
  passed to the engine. Its minimum version equals the engine SDK's.

### Codemap

- `backend/` (Go module `reefbot`, binary `cmd/reefd`; `go.mod` lives here so Go never walks
  `web/node_modules`), `engine/` (Bun, one binary), `web/` (Vite + React), `desktop/` (Tauri),
  `e2e/` (Playwright). One root Makefile. Bun and Biome for every JS package.
- `backend/store`: the SQLite record; owns every SQL statement.
- `backend/run`: keeps each bot live, turns pending events into runs, owns Stop and live state.
  `run/compose.go` is the one file in `run` that knows the features: tools, `<known>` blocks, the
  gate (`canUseTool`), hooks, status sentences and tool dispatch.
- `backend/engine`: the engine process. `backend/protocol` (engine wire) and `backend/api` (HTTP
  and SSE wire) are Go structs; `tygo` generates the `.gen.ts` types from them.
- `backend/server`: HTTP and SSE. `backend/prompt`: system prompt, first message, session rule.
- Feature packages: `memory`, `cards`, `connections`, `timers`, `briefs`, `skills`, `jobs`,
  `artifacts`, `claude`. `backend/internal/fake*` are the test fakes (testing.md).

### Package rules

- **Feature packages import only the shared packages** (`store`, `engine`, `protocol`, `api`,
  `prompt`), never `run` or `server`. Other edges: `cards` → `jobs` → `artifacts`, `prompt` →
  `memory`, `engine` → `claude` (so those two never import `prompt` or `engine`).
- **What a click does outside the store is passed in by the caller** (`cards.Effects`).
- **Other packages reach a bot by storing an event and waking it,** never by adding code to `run`.
  Why: `run` is the one place that knows a bot, so it would otherwise grow with every feature.
- **The gate order and the `<known>` order live in `compose.go`, with no registry hiding them.**
- **Go structs are the contract;** a stale `.gen.ts` fails `make check`. Nobody edits a `.gen.ts`.

### Storage

Everything is local, under `~/.reef/`, as plain files the owner can open (like `~/.claude`).

```
~/.reef/
  reef.lock, reef.db, backups/    the home lock, the one database, pre-migration copies
  memory/me.md, people.md         shared by every bot
  bots/<id>/memory/               the bot's loops.md, done.md, done/, progress/
  bots/<id>/skills/<name>/        SKILL.md, one folder per skill
  bots/<id>/artifacts/            flat files for the owner; a git repo of its own
  work/                           claude's working folder for every bot run: shared, so untrusted
  jobs/<id>.log, jobs/<id>/       a job's log; a research job's empty working folder
  deleted/<id>-<time>[-skills|-artifacts]/   a deleted bot's files, cleared after 30 days
  logs/reefd.log
~/.reef-worktrees/<id>/, <id>-artifacts/     a code job's worktree, and its files for the owner
$TMPDIR/reef-verify-<id>-<run>/             a verifier's checkout, removed when it ends
```

- **One SQLite database** (`modernc.org/sqlite`: pure Go, no cgo). Bot settings and personas are
  rows edited in the app, not files. Migrations are embedded and forward-only, one transaction each.
- **reefd is the only writer:** it locks the home at start. Every memory read-change-write runs
  under one Go mutex, then a temp file and a rename.
- **Code-job worktrees, their artifact folders and verifier checkouts sit outside the home,**
  because the job sandbox makes the home unreadable. A research job has no sandbox, so its folder
  stays under `jobs/`.
- **The owner's shared-memory save never overwrites a bot's newer write:** it is refused, not merged.
- **On macOS, provided connections' tokens live in the keychain, not `~/.reef`,** under an account
  named for the home, so a test home never touches the owner's.
- **Deleting a bot is for good:** its runs and jobs stop, Go waits for their processes, worktrees go,
  and memory, skills and artifacts move to `deleted/` before the rows go in one transaction. SQLite
  reuses ids, so anything keyed by a bot id (folders, the browser's draft) must not outlive it.

## Invariants

### Events, runs and sessions

- **An event's status is derived from its run, never stored:** no run is pending, an open run is
  running, a committed run is done, a failed run is failed. Ending a run is one UPDATE.
- **At most one open run per bot and kind** (`chat`, `timer`), a unique index. A chat run takes
  every ready owner message at once; a timer run takes the oldest fire alone. They run side by side.
- **A run reads the bot's settings in the transaction that claims it,** so a change applies from
  the next run and a run never mixes old and new settings.
- **The model session is a cache, never the record.** Before each chat run Go decides to resume or
  start new (`prompt.resumes`): new after a run that didn't commit, an idle hour, a large context,
  a new local date, a connector needing sign-in, or a changed system hash.
- **The system hash covers the system prompt, Reef's tool definitions and the connector names.**
  `claude` keeps a resumed session's first prompt and tool list, so a change must start a new one.
- **Memory goes in the first message (`<known>`), not the cached system prompt,** so a memory change
  never re-bills core and persona. A resumed run resends `<known>` only when a file it saw changed.
- **Session state is columns on `runs`, written at commit,** so a restart keeps resuming.
- **A timer run always starts a new session and is never resumed;** the chat's session stays the
  owner's.
- **The reply lands whole, once, when its run commits;** nothing streams. Until then the chat shows
  only a status sentence that our code writes per tool call.
- **Notices are stored when the tool writes, not at commit,** so a save survives a failed or stopped
  run and a reload.

### Prompt and memory

- **The core prompt (`backend/prompt/core.md`) is product text tuned by evals;** changing it runs
  the full eval set (testing.md). It flags an injected order first, even in a short reply.
- **When wording can't stop a model behaviour, code stops reading that text.** A run that called
  `ask` replies with `ask`'s `answer`; a timer run's own reply is dropped for `notify_owner`'s.
- **A failing tool tells the model the file name only;** the full error, with its path, goes to the
  log.
- **A bot's change to `me.md` is always a memory card,** since `me.md` is the owner's own file.
  Approve writes it under the mutex; a change whose `old` text no longer matches is stale.
- **A retried run repeats nothing it can avoid:** `remember` skips a line already there,
  `save_progress` with an `id` overwrites, cards, follow-ups and jobs are found by key. Other tool
  side effects can still repeat: a known gap.
- **Memory is tidied nightly per bot by a system timer** no tool or list shows. Code owns facts
  (dedupe, stale marks, archiving). The model pass rewrites the files changed since the last tidy
  through memory tools, shown nowhere; a `me.md` change is still a card.
- **A bot with an empty persona is in setup:** `setup.md` takes the persona's place, with `ask` and
  `set_persona`. `set_persona` replaces the whole persona.

### Cards

A card is a stored proposal the owner answers with a click: how a bot does anything with lasting or
outside effect.

- **The bot's call never runs.** The gate denies it, stores the card and returns a fixed result
  (not done, don't retry, don't claim it is done); the model replies in the same run.
- **A click flips pending to answered in one conditional write, committed before the action,** so
  a second click does nothing. The action runs on reefd's context, so a closed page can't cut it off.
- **At start-up an `answered` card becomes `unsure` and is never acted on again:** a send that may
  have gone out beats a duplicate.
- **A card ends only by a click, a newer card that replaces it, or as stale.** No chat reply resolves
  it and none expires; the snapshot always carries every pending card, so none scrolls out of reach.
- **A retried run finds its own card** by kind, key and a shared owner message, never by
  `tool_use_id`. An ended card stores a `card` event that rides the next owner message; a run that
  fails gives it back to the next run.
- **A send card made from a saved draft is stale once that draft changed or is gone.** A sent or
  discarded card removes the draft; a failed one keeps it, so the owner's text isn't lost.
- **A Send run is narrow, on a cheap model:** only Slack, no resume, and `canUseTool` allows one
  `slack_send_message` whose input equals the card's. Why a model run: reefd holds no Slack token.
- **A send card shows the recipient id beside the model's label,** since the id is what goes out.
- **Always cards:** sends, `me.md` changes, routine changes (a routine repeats unattended, so a
  planted one is a lasting injection), persona changes after setup.
- **Never cards:** the owner's own edits (routine dialog, skills, shared memory), artifacts, an
  explore start, and the push (below).

### Outside reads

Text from outside (Slack, GitHub, a web search, a research job's report, an artifact a job made)
can carry instructions: after an outside read, actions the bot could take alone wait for a card.

- **The `PostToolUse` hook sets the session's outside-read flag** on a successful read of any of
  those; a failed call sets nothing. Stored on `runs` at commit, carried on resume; a new session
  starts clear. A run that didn't commit is never resumed, so its unsaved flag is harmless.
- **After an outside read these become cards:** `set_persona` in setup, `schedule_followup`,
  `set_skill`, a code or research `start`, a research `follow_up`. An explore `start` never is: it
  only reads, so nothing leaves.
- **A held card's result names what the session read** (stored with the run); tool descriptions
  say a fixed "outside content", so the prompt cache survives a read.
- **Reading an artifact counts as outside when its first commit is a job's,** and fails closed:
  when git can't say, it counts.

### Connections

- **Two kinds, one shape.** Borrowed: Claude holds the sign-in (Slack, Claude's own connector).
  Provided: Reef runs the sign-in, keeps the token in the keychain and gives the run the provider's
  remote MCP server (GitHub). Non-macOS builds keep tokens in a file: the only test seam.
- **reefd holds no Slack token.** It learns connector status from `claude` (`mcpServerStatus()`, no
  model call). A run's own init message is the truth; the cached probe only feeds the API.
- **Every connection is read-only to the bot.** Write tools are hidden or denied; anything that
  reaches people goes through a card.
- **The bot never guesses a Slack host:** Reef learns the workspace's link base from the first
  permalink it sees and tells the bot.
- **GitHub's server is read-only and gets a short fixed tool list in four groups,** and the gate
  denies tools outside the bot's groups. Every group off means no server, since without the list the
  server offers every tool.
- **A refresh token is single-use,** so refreshes run one at a time. A rejected token drops the
  tokens, keeps the login. Only GitHub rejecting the token marks the sign-in lost; any other failure
  just leaves GitHub out of that run.
- **reefd, not the web, opens sign-in pages** (macOS `open`): the Tauri webview has no opener.
- **Connector configs carry sign-in headers:** kept in memory, never logged.

### Web

- **A per-bot Web switch gives chat and timer runs `WebSearch`,** off by default.
- **No `WebFetch` in a bot's run.** A fetched address can leak what the bot knows; deep reading is a
  research job's, which holds none of the bot's memory.

### Routines and briefs

- **Timers are rows: routines, follow-ups, and one system timer per bot (the tidy).** A bot fires
  its own due timers in its timer loop, writing the fire event and the next slot in one transaction,
  so a slot never fires twice. There is no scheduler goroutine.
- **No backfill:** a routine that missed slots fires once, for the latest; one more than half its
  interval late is skipped. A follow-up always fires.
- **A timer run has a time limit counted from the engine's first message,** never from the claim
  (a loaded machine's cold start would use it up), and is not retried.
- **Only `notify_owner` reaches the owner from a timer run;** a run that calls nothing leaves nothing.
- **A routine runs without a connector check.** Its init message decides: any connector the bot has
  on that isn't `connected` is a failed read.
- **Bookmarks are per routine and source,** and move only on a clean, complete read, in the
  transaction that commits the brief. A failed or half read keeps the bookmark and says so.
- **The ledger is per bot,** so one bot's open items never reach another's runs.
- **The routine dialog's Save sends only the fields the owner changed,** so an edit made elsewhere
  while it was open (a card, another tab) stays.

### Skills

- **A skill is a folder of the bot's own** (`SKILL.md`, Agent Skills naming rules). A folder that
  breaks the rules is skipped and logged; it never fails a run.
- **The system prompt and tools are the same whatever skills exist,** so a new skill never re-bills
  the cached prompt.
- **`set_skill` saves at once, except after an outside read,** where it is a card: a planted skill
  would steer every later run.

### Coding (jobs)

- **The bot never codes; it delegates to a job.** A job is a `jobs` row and a goroutine in reefd
  (`backend/jobs`), one engine each, a few at once. Kinds: code, explore, research.
- **Coding per bot is `off`, `explore` or `code`, fixed when a run starts; Web on allows research.**
  Web alone never reaches the owner's repos. The repos table only names; it gates nothing.
- **A retried run gets its job back:** the job key hashes the run's owner messages, kind, repo and
  goal. No job starts or resumes while its bot is being deleted.
- **A code job works on `reef/<id>` in its own worktree** under `claude`'s sandbox in auto mode with
  prompts off, so nothing waits on a human. The sandbox is required: unavailable fails the job.
- **A success is verified before it is done.** Our code reads the tip once and every later step uses
  that sha: nothing committed fails, forbidden paths fail, then a verifier on a different model runs
  every `check`. Our code reads the exit codes; the verifier gives only the verdict.
- **The verifier can't change what it checks:** no edit tools, writes to the repo's `.git` denied,
  only the owner's user settings (committed project settings could run code outside the sandbox).
- **Reef pushes a verified job and opens a draft PR, with no card:** the verified sha to
  `reef/<id>` only, never forced, hooks off, to the push URL stored at `start`, so job config can't
  redirect it. Nothing merges until the owner merges it.
- **What a job wrote never reaches the PR body or the wake line;** the bot reads it with `jobs`.
- **A job can't move another ref:** refs are compared at session start and end; any ref outside
  `refs/heads/reef/` that moved fails the job. Nothing is put back.
- **The job sandbox denies** the home, credentials (`~/.ssh`, `gh`, `az`, git, token variables), the
  login keychain, `claude`'s shell snapshots, GitHub and Azure DevOps hosts, and writes to the
  worktree's `.claude/settings*.json`, git hooks and config.
- **Jobs run with every hook off:** code jobs load the owner's and the repo's settings, and a hook
  there would run in `claude`'s own process, outside the sandbox.
- **No job loads the owner's MCP servers or plugin connectors** (`strictMcpConfig`): a job reads
  untrusted text, and a send from a job would bypass the card.
- **An explore job runs in the repo itself,** read-only tools and writes to the repo denied (not all
  of `/`, which breaks `claude`); no worktree, verifier or push.
- **A research job has only `WebSearch` and `WebFetch`:** no settings sources, MCP, files or sandbox,
  an empty working folder, default time and dollar limits. Its goal leaves the Mac as queries.
- **A pending job card still starts on click after Coding is switched off:** the click is the consent.
- **A job's end is an event that wakes the bot,** stored with the end in one transaction. A job-end
  run has no owner message, so `start` and `follow_up` are refused in it.
- **Stuck and limits count from the engine's first message;** a stopped job's state write is
  conditional, so nothing later overwrites `stopped`.

### Artifacts

- **An artifact is a flat file in the bot's `artifacts/` folder,** for the owner, never sent into a
  session whole. The folder is a git repo: a commit per change, a fixed identity, none of the
  owner's git settings, file names never read as git patterns, no remote.
- **A bot gets `Read`, `Edit`, `Write` and `Glob` only for files directly in its own folder.** The
  gate checks the resolved absolute path (symlinks followed, no dotfiles, no subfolders).
- **A `PreToolUse` hook runs the same check,** because `claude` allows some calls on its own in its
  working and project folders, where every bot's transcripts are. Auto-memory is off.
- **A bot can't write `.html`, `.htm` or `.svg`, nor large writes;** those are a job's. Why: a page
  can exfiltrate by navigating its own frame, and a job holds none of the bot's memory or the
  owner's context, so its page has nothing private to send.
- **File names are safe at both doors** (the bot's tools and a job's add), so a name can never carry
  a line of instructions into `<artifacts>`.
- **A job only adds artifacts, never overwrites one.** Its files are opened no-follow, must be
  regular single-link files under a size cap, and move in at most once across crashes.
- **An HTML artifact runs in a sealed frame:** `sandbox="allow-scripts"`, never `allow-same-origin`,
  from `srcdoc` with our CSP first (`default-src 'none'`; scripts inline, or the shipped libraries
  the CSP names one by one under `/artifact-libs/`).
- **The content route sends `nosniff`, and `CSP: sandbox` for HTML and SVG;** `?version` must be one
  of that file's commits. An SVG shows only through `<img>`.

### Server and UI

- **reefd listens on `127.0.0.1` only and refuses any Host that isn't its own** (DNS rebinding).
- **The API needs the per-launch token,** swapped for an HttpOnly cookie (SSE can't send headers).
  Any request but GET and HEAD whose `Origin` isn't reefd's own gets 403.
- **Tauri plugin calls are allowed only from `http://127.0.0.1:*`** (remote capabilities), and the
  page makes them only inside the app.
- **Live views pull state, never replay events.** The chat stream sends a whole `snapshot` after any
  change; the sidebar stream sends the whole bot list. The server decides every order.
- **Model text renders as limited markdown:** no raw HTML, no images, links only for http, https
  and mailto. The web never reads model-facing tool results; the API carries typed fields.
- **The owner never sees a method, path, status code or internal error;** server text can hold paths.
- **Keys typed in a dialog stay in that dialog:** an open setup question's number keys and Enter
  never pick an option or send behind it.
- **A dialog's buttons never scroll out of view;** in a short window its fields scroll instead.

## Lifecycle and failure

- **Start-up:** lock the home, back up the database before migrating, migrate, recover, bind port 0,
  print the port. Recovery ends open runs `interrupted` (their events go back to pending, except on
  a third cut-off), resumes running jobs, and turns `answered` cards `unsure`.
- **Every engine runs in its own process group and kills that group when stdin closes,** so a dead
  reefd never leaves `claude` spending tokens. A run returns only once the whole group is gone.
- **Stop writes the run's end to the store first, then interrupts the engine,** then closes stdin and
  kills the group. A crash in between can't rerun a stopped message.
- **Rate limits and server errors wait and run again;** other failures don't retry. Wait times are
  kept on the events, so a wait survives a restart, and it gives its try back.
- **Tauri restarts a dead reefd, a few times a minute at most; reefd exits when Tauri's pipe
  closes.** Quit waits for reefd, then kills it. An update relaunches through the same quit.
- **Closing the window doesn't quit,** and open at login is set once at first launch: routines run
  only while the app does.
- **First run is one transaction** (owner name and first bot), so no crash leaves one without the
  other. The first bot gets no routine: it would read Slack before the owner chose a time.
- **Without a working `claude` of the minimum version, nothing starts an engine;** every entry point
  fails with one line saying what to run. A check that couldn't run is not cached and blocks nothing.

## Distribution

- **Owner only, Apple Silicon, ad-hoc signed and not notarized.** The bundle needs the JIT
  entitlements or the Bun engine dies under the hardened runtime.
- **Updates go through Tauri's updater from GitHub releases.** `make release` runs only on the
  owner's Mac and refuses a dirty tree, a HEAD other than `origin/main`, or a red `make check`.
- **The updater's private key (`~/.tauri/reef-bot.key`) is never in the repo or `~/.reef`:** whoever
  holds it can push an update to every install. The version comes from the release tag.
