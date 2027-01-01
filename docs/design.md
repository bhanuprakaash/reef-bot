# Design

The boundaries and invariants a change must keep. Words: [GLOSSARY.md](../GLOSSARY.md); tests and
CI: [testing.md](testing.md). Details live in the code and each feature's `behaviours.md`.

## What it is

Your own team of bots on your Mac. Every message, schedule and finished job, and the click that sets
a bot's first job, is an event that starts a short run; durable stores (memory, cards, jobs) carry
the chat, so each model session stays short. Anything that reaches other people waits for the owner's click,
with two exceptions: the draft PR of a code job the owner asked for with nothing read from outside, and the
bot's own web searches, whose words go to the search provider, also after an outside read.

**Non-goals (for now):** a browser that acts, a skill marketplace, chat surfaces other than the app,
notifications, a secrets vault (so bots never save secrets), users other than the owner.

## Boundaries

```
Tauri shell ── one reefd (Go) ── one engine (Bun) per run or job ── claude
                  └── React UI over HTTP + SSE, served by reefd
```

- **reefd owns all logic and state.** The UI and the engine hold none; the engine only runs the
  Agent SDK's `query()` and asks Go for every `canUseTool`, hook and tool call. One engine serves
  one run, so Go always knows which bot is calling.
- **A run's outcome is the `run` request's answer;** Go never decodes the SDK's result message.
- **reefd passes the engine an allowlisted environment** and never sets `CLAUDE_CODE_OAUTH_TOKEN`.
  It turns off `claude`'s reminder to update the user, for every engine: a chat run that ended on
  such an update lost its answer.
- **`backend/store` owns every SQL statement.** `run/compose.go` is the one file in `run` that knows
  the features (tools, `<known>`, the gate, hooks); gate and `<known>` order live there, with no registry hiding them.
- **Other packages reach a bot by storing an event and waking it,** never by adding code to `run`,
  which would otherwise grow with every feature. Import rules live in `scripts/rules`.
- **Go structs in `backend/protocol` and `backend/api` are the wire contract;** `tygo` generates the `.gen.ts` types.

## Storage

- **Everything is local under `~/.reef/`** (`reef.db`, `memory/`, `bots/<id>/`, `work/`, `jobs/`,
  `exports/<id>/`, `logs/`). `work/` is every bot run's shared working folder, so untrusted; auto-memory is off in
  every engine spec reefd builds (bot run, tidy, Send, job), or `claude`'s own memory would leak
  between bots and skip the checks on `me.md`. Code-job folders and verifier checkouts sit outside it,
  because the job sandbox makes the home unreadable.
- **`logs/reefd.log` rotates by size, checked on every write:** at 10 MB it becomes `reefd.log.1`, `.1`
  becomes `.2`, and so on; 3 old files are kept (about 40 MB in all). Engine stderr goes through the
  same writer, so one file stays in time order. A size check at start-up alone would never rotate a
  reefd that runs for weeks.
- **reefd is the only writer:** it locks the home at start. Memory writes run under one Go mutex,
  then a temp file and a rename. Migrations are embedded, forward-only, one transaction each.
- **The chat's and sidebar's reads use their own connection pool,** deferred and `query_only`, opened
  after the migrations. The write pool's transactions are immediate and take the write lock, so a
  read in one makes a save wait and can fail it with `SQLITE_BUSY`, and a failed store write in the
  run loop ends reefd. WAL lets readers run beside the one writer; `query_only` stops any write here.
- **A password or key the bot adds is refused,** in code, before a file or a card is written: memory,
  skills, follow-ups, routines, personas, artifacts. Not checked: a Zoom link's own passcode, the owner's edits.
- **The owner's shared-memory save never overwrites a bot's newer write:** it is refused.
- **A tidy's claim on a shared memory file lives in reefd's memory:** an error, Stop, the time limit or
  a rate limit gives it back, a crash ends it, and the file's mark is written only when the tidy
  saves, or, when a model pass fails, for the files of the passes before it.
- **The tidy's model is boxed in:** its own system prompt, without the core prompt or persona; only
  `read_memory` and `edit_memory`, and each file it reads arrives inside `<memory_content>` as data.
  In code, an edit of `loops.md`, `done.md` or `people.md` that drops a link or a `[stale…]` mark is
  refused, as is one that takes out a dated line of `loops.md` or `done.md` or a person of
  `people.md` with no trace. Before an edit, the file as it was before the night's first one is kept
  in `before-tidy/` beside it. Each pass has a cost limit and a file over 32 KB is a pass of its own,
  so one big file can't starve the rest.
- **Provided connections' tokens live in the keychain,** under an account named for the home, so a
  test home never touches the owner's.
- **Bot ids are never reused;** a bot's folders move to `deleted/` after its database delete, and
  each start moves the folders of a bot that is gone. The pages the owner exported stay.

## Runs and sessions

- **An event's status is derived from its run, never stored.** At most one open run per bot and
  kind (`chat`, `timer`), a unique index.
- **A run reads the bot's settings in the transaction that claims it.**
- **The model session is a cache, never the record.** Go decides resume or new before each chat run;
  a run that didn't commit is never resumed. A timer run always starts a new session.
- **A chat run resumes the last session only when it ended under 60 minutes ago** (the prompt cache
  lasts an hour), on the same local date, with the same system hash, **and the session hasn't grown:**
  its last model call is at most 35,000 input tokens past the session's first call (the weight of
  its prompt, kept from its first run) and at most 80,000 in all. Otherwise a new session.
- **A new session reads the chat's last 5 exchanges; a new chat session reads 10 when the last chat
  run ended under 15 minutes ago:** code builds the handoff; no model summarises it. A timer run always gets 5.
- **A resumed run is told the briefs it missed (`<since_last_turn>`).** A run stores, as
  `runs.brief_mark`, the highest `outbox.id` its prompt was built from, never the highest at commit,
  so a brief committed while its engine worked reaches the next run.
- **A run's token counts are per run, while claude's cost is per session.** A resumed run that made
  a model call and read nothing from the prompt cache writes a warning to `reefd.log`.
- **The system hash covers the system prompt, Reef's tool definitions and the connector names:**
  `claude` keeps a resumed session's first prompt and tool list, so a change must start a new one.
- **Memory goes in the first message (`<known>`), not the cached system prompt,** so a memory change
  never re-bills the prompt. Skills never change the system prompt or tools either.
- **`<skills>` is capped at 12 KB:** past it the bot gets names only and reads a skill with
  `read_skill`, so many skills never push the first message toward the 80,000-token ceiling.
- **A save never loses a skill's old text:** the `SKILL.md` it replaces is kept byte for byte in
  `.old/` in the skill's folder, and a save that can't keep it fails.
- **A resumed session gets `<known>` again when anything in it after memory's changed since the
  session saw it** (skills, routines, cards, Slack links and what the bot can't use), in the same
  session. Jobs and artifacts are left out: their changes reach the bot through the tool result or the wake line.
- **The reply lands whole, once, when its run commits;** nothing streams.
- **When wording can't stop a model behaviour, code stops reading that text** (a run that called
  `ask` replies with its `answer`; a timer run's own words reach the owner only through
  `notify_owner`). A run that ends on `remember` or `edit_memory` can reply with the text it wrote beside that call
  (`chat.84`). A run that started a code job gets a line on where the work goes when its reply has none (`jobs.92`).
- **A failing tool tells the model the file name only;** the full error goes to the log.
- **The core prompt is product text tuned by evals;** changing it runs the full eval set.

## Routines and briefs

- **A brief reaches the owner only at commit,** with its bookmarks and ledger in one transaction.
  A routine deleted, or paused and not run with Run now, or a follow-up cancelled, while its run
  worked posts no brief and writes no bookmark or ledger; however that run ends, it gets no outcome
  and its fire is not put back.
- **A run never closes an open item unseen:** each is a line, `Closed: <what and why>`, in the chat or in
  a brief, even a quiet run's. Of a brief's status lines, the bot's next message is told only those.
- **A source's bookmark moves when the run read it and no read of it failed or was left half read.**
  Each routine has one per source and one per Slack channel (`slack:<channel>`). A channel's own
  bookmark moves when that channel was read back to its `oldest` and paged to the end, even when its
  source is half read. Nothing moves per page.
- **No run reads from more than 11 days back,** after a pause, a sleep or an outage; the brief of
  a run that read the source says that older messages were skipped. A fixed bound beats a backlog that never clears.
- **`<ledger>` is bounded at read time:** open items last reported in the past 30 days, the 50 most
  recent, at most 8 KB. Nothing is deleted. A chat run with an owner message can list and close them.
- **A Slack item's id is `slack:<channel>:<ts>`.** A minute-stamp id and a `ts` id of the same
  channel and minute are one open item, whichever came first; two `ts` ids are two items, and with
  no match the id stays as given. News on an open item in a newer message is told under the item's
  `<ledger>` id: nothing on the write path links the two messages, so the run is told to.

## Cards

A card is a stored change a bot asked for, which the owner answers with a click or can undo: how a
bot does anything with lasting or outside effect, but for that draft PR and those web searches.

- **A waiting card's call never runs.** The gate denies it, stores the card and returns fixed JSON:
  `pending_approval`, its kind, what was read (not for `me.md`, a routine, a later persona) and that a send replaced an older one.
- **A click flips pending to answered in one conditional write, committed before the action,** so a second
  click does nothing. The action runs on reefd's context, so a closed page can't cut it off; a Send's
  engine runs on its bot's, so deleting the bot stops it and waits for it before the bot leaves the store,
  and the card ends as the Send did. At start-up an `answered` card becomes `unsure` and is never acted on
  again: a send that may have gone out beats a duplicate.
- **Only a click, an apply at once, a newer card or staleness ends a card;** never a chat reply.
- **An ended card starts no run, but for Set on a bot's first persona,** so the job begins unprompted: the
  persona, the card's end and that run's event are one transaction. A typed yes saves nothing.
- **A retried run finds its own card** by kind, key and owner message, not `tool_use_id`; it applies once.
  A done card found again within one try writes nothing and isn't answered as saved.
- **A discarded memory, persona, routine or skill change stays declined until the owner writes
  again,** so a tidy, a routine or a retry can't nag.
- **A send card shows Slack's name for its channel id** ("You" for the owner's own), kept from any bot's
  Slack reads, as the name on the card was only the bot's word. A name counts only at the start of a
  result's line, where a message's text never is: each of its lines starts with `> `.
- **A Send run is narrow:** only Slack, no resume, and `canUseTool` allows one `slack_send_message`
  whose input equals the card's.
- **A Send run has a chat run's time limit;** at it the card is unsure if Slack's send was called,
  else failed, and is never sent again.
- **`me.md`, a later persona, a routine, a follow-up or a skill applies at once, as a done card with
  an Undo,** if its run holds the owner's message and read nothing from outside; else it waits, as a
  send or a first persona always does. The owner's own edits are never cards.
- **Undo puts back what was there, from the before and after of the write, not the card's texts,** and
  is refused, writing nothing, when the same thing changed since or a follow-up ran.
- **A persona or `me.md` change is checked in code before it is a card:** it uses no he, she, his,
  her, him, hers, himself or herself that is in neither the owner's recent chat nor the text it
  replaces. A setup persona must also begin with "You". The
  setup prompt lists what the bot can use from its switches, so the model never infers it.
- **A routine's instructions are replaced only by a run that was shown them:** `<timers>` leaves them
  out, so a first try without `list_timers` is answered with them and makes no card.
- **Cards record intent, never authority.** One check (`run/policy.go`) says at propose, with the run's
  switches, whether an action waits, applies or is refused, and again at the click, with the bot's then:
  one it can no longer do (Slack, Coding or Web off, a follow-up's time passed) fails with why. It runs
  again as a job leaves the queue or resumes (a no fails it, with why) and before its push (a no only skips that).
- **Only the owner turns a source on.** A setup persona card keeps what its job uses, also what is off, and
  offers Turn on for each, the same update as Profile's switch; Coding turns on to explore, never code,
  as code pushes drafts without asking. A waiting or undoable routine card offers it for a source its text names. No bot tool changes a switch.
- **A bot always knows which sources it can't use, and what the owner does about each.** One list
  (`prompt/sources.go`) feeds setup's `<capabilities>`, what a job can need and the block `<known>`
  has after setup, built from the bot's switches and the sign-ins as last known. The bot brings one up
  only when a request needs it. On sources, Reef itself adds a line only for a sign-in that worked and was lost, under
  the next reply and once, whichever run lost it. A bot in setup has no such block and gets the line.
- **`<cards>` is bounded:** recent pending ones and a count of the rest, so a pile can't grow the prompt.

## Outside reads

Text from outside (Slack, GitHub, web search, an explore or research job's report, a job's artifact) can
carry instructions.

- **After an outside read, what the bot could do at once waits on a card:** the five above, a code or
  research `start` or `follow_up`, a `people.md` change. Closing an open item doesn't: the owner sees it.
- **The `PostToolUse` hook sets the session's outside-read flag** on a successful read; it is stored
  at commit and carried on resume. Tool descriptions stay fixed, so the prompt cache survives.
- **The same hook wraps what the model reads in `<external_content source="…">`,** `source` being the
  kind of read; a `</external_content` inside the text is escaped. The wrap keeps the tool's own
  result shape, the only one the SDK takes back; a result of another shape is left as it is. Two
  trades follow: a web search's link titles are not wrapped, and a wrapped file read shows line
  numbers one higher than the file's.
- **An artifact counts as outside when a job committed it since it was last deleted, or its file
  differs from its last commit,** and fails closed: content a bot edits into a job's file stays outside.
- **A later session takes the flag on through the chat:** a run sent an exchange of a run that read from outside (in a
  new session's recent chat, or a brief told to a resumed one), a `Closed:` line or the open items, words from Slack or
  email, counts as having read `chat`. `chat` alone doesn't carry further, so the flag ends when those exchanges leave
  the recent chat: one that never ends would make every action wait. The run a bot's first Set starts also takes what
  the chat before it read, since it follows from setup. Other text a read left in memory, the ledger or a card doesn't
  flag. The guard is that every outside effect but the two at the top is a card, checked again at the click.

## Connections and web

- **Every connection is read-only to the bot;** write tools are hidden or denied.
- **GitHub signs in with `repo read:org`:** GitHub has no read-only scope for private repos, so
  read-only comes from the `/readonly` MCP endpoint and the gate's tool list, not the token.
  `read:org` lets it see the owner's organisations' repos.
- **GitHub gets a short fixed tool list per group,** and the gate denies tools outside the bot's
  groups. No group on means no server: without the list it offers every tool.
- **With CI off, the gate also denies a pull request's check runs and status:** Off means the owner
  sees no CI data at all, whatever tool it comes through.
- **A refresh token is single-use,** so callers share one refresh per provider. Stop and quit don't
  cut it, and its result is written only if the stored refresh token is still the one it spent.
- **Connector tools are deferred behind `ToolSearch` in chat and timer runs:** the first request
  only names them, and the model loads a schema before it calls one. Reef's own tools and the
  Send run's Slack stay loaded, and the Send run has no `ToolSearch`.
- **`WebSearch` is deferred too** once `ToolSearch` is on: a bot with Web on loads it with a
  `ToolSearch` call first, one more model call before a search.
- **Which connectors are down is read from `mcpServerStatus` at the end of the run:** a server
  still `pending` is never down, so it adds no failed line and the next run resumes the session.
- **Slack signs in through the owner's browser** with their own Slack app (Reef ships no Client ID),
  PKCE and no secret. A run's Slack server gets the token in a header, kept in memory, never logged.
- **No `WebFetch` in a bot's run:** a fetched address can leak what the bot knows.

## Jobs

- **The bot never codes; it delegates to a job** (code, explore, research), one engine each.
- **A code job works on `reef/<id>` in its own clone of the repo, under `claude`'s sandbox;**
  sandbox unavailable fails the job. The sandbox denies the home, credentials, the login keychain,
  GitHub and Azure DevOps hosts, `claude`'s shell snapshots, and writes to the owner's git folder
  and, in the clone, to `.git/config`, `.git/commondir`, `.git/hooks` and `.claude/settings*.json`,
  with an `Edit` deny for the clone's, as the sandbox doesn't bind the Write and Edit tools. The
  clone's `commondir` names its own folder, so git takes config and hooks from no other.
- **A job's Write or Edit lands only in its folder or its files folder:** a `PreToolUse` hook checks
  the resolved path (symlinks followed), whatever the owner's own allow rules say.
- **The clone is made as the job leaves the queue,** so a queued job holds none, and afresh while the
  job has no session, which is stored at the model's first reply: every ref, no hard link into the
  owner's repo, the identity in the repo's config, and the repo's own `origin`.
- **Only the job's branch comes back,** as each session ends, however it ends short of a quit, and
  before the folder is removed. No git runs in the folder once the job has it: alternates or a link
  there would carry in what the job's sandbox may not read. Reef reads the branch's sha and copies
  the object files the owner's store lacks, through an `os.Root` that no link leaves, into a bare
  repo of its own that borrows the owner's objects, and fetches from that; the fetch hashes what it
  gets and fails on a missing object. A branch that something but Reef moved since (its reflog says)
  is never overwritten, nor one checked out: the job's commits wait in its folder, and it fails with why.
- **Jobs run with every hook off and no owner MCP servers** (`strictMcpConfig`): a hook would run
  outside the sandbox, and a send from a job would bypass the card.
- **A success is verified before it is done:** our code reads the tip once and every later step
  uses that sha; a verifier on another model, with no edit tools, runs every `check`, or, with none, the
  repo's own tests: its word says which runs were the tests, our code reads the exit codes.
- **A code job's run keeps its phase:** the report is stored as the verifier starts and the verified
  sha as the push starts, so a restart runs only the verifier or only the push, which needs no `claude`.
  Past its session a job keeps its report, verdict and checks, whatever ends it.
- **Every job and verifier session runs with a nonzero cost limit:** Settings holds one for each
  kind of job and for the verifier, and the brief's own dollars win.
- **Code jobs and explore and research jobs have their own slots (3 and 2);** the owner's answer to a
  `needs_input` job queues it when its slots are full, ahead of new jobs, and it starts by itself.
- **Reef pushes only the verified sha to `reef/<id>`,** never forced, hooks off, to the URL stored
  at `start`, then uses its open PR or opens a draft. No job starts or resumes while its bot is being deleted.
- **What a job wrote never reaches the PR body or the wake line.**
- **A job's end reaches the bot even when the run it woke fails or is stopped:** it waits for the
  owner's next message and starts no run alone, as Claude may be blocked. A `follow_up` with the
  owner messages an earlier one answered starts nothing, like a job's `start`.
- **A research job has only `WebSearch` and `WebFetch`** and holds none of the bot's memory.
- **Each start removes the job and `<id>-artifacts` folders and logs no job row names, and this home's
  jobs' verifier checkouts, one cut off in its verifier too:** they are in the temp folder, shared with
  other reefds, so one of an id this home lacks stays. Deleting a bot removes its folders and logs.
- **A bot's snapshot holds its queued and running jobs and its 25 newest,** with the count of all;
  the rest page through `GET /api/bots/{bot}/jobs`. A job's change redraws its own bot's chat only,
  and a bot with a queued job when the queue moves.
- **The nightly tidy's folder removal never holds up `Stop` or a start;** a `follow_up` refuses a
  job whose folder it is removing, and a bot delete waits for it.
- **What no artifact takes of a job's files is moved, not deleted,** to
  `bots/<id>/not-saved/<job>-run<n>/`: links as links, gone with the tidy, moved to `deleted/` with
  the bot. A bot keeps at most 250 MB there; what would pass that is deleted and named. The job's
  folder is removed only when every move succeeded.

## Artifacts

- **A bot gets file tools only for files directly in its own `artifacts/` folder;** the gate and a
  `PreToolUse` hook check the resolved path (symlinks followed, no dotfiles, no subfolders).
- **A bot can't write `.html`, `.htm` or `.svg`;** those are a job's, since a page can exfiltrate
  and a job holds none of the bot's memory or the owner's context. A bot may write a `.view.json`:
  data Go checks and Reef draws. Only an `.html` artifact it names runs, sealed as below; Export has none.
- **The artifacts folder is a git repo with none of the owner's git settings, file names never read
  as patterns, and no remote.** An SVG shows only through `<img>`, never inline or in a frame.
- **A job adds artifacts or updates one in place, a new version in its history, never deletes one;**
  files opened no-follow, regular, size-capped, up to the bot's artifact budget. An owner's edit is
  committed before a job replaces the file. Only the owner deletes one, as a commit: history stays.
- **The live snapshot carries only a bot's newest 50 artifacts;** the list route pages the rest.
- **An HTML artifact runs only once opened, sealed in a dialog's frame:** `sandbox="allow-scripts"`,
  never `allow-same-origin`, with our CSP. Its card runs no script: an endless one freezes WebKit.
  `frame-src 'self'` keeps frames off other sites. The content route sends `nosniff` and `CSP: sandbox`.
- **The app's window reaches only `127.0.0.1`, WebRTC and early connections off,** as no CSP stops
  those: private WebKit settings, skipped if macOS lacks them. "No network" shows only with WebRTC off.

## Server and UI

- **reefd listens on `127.0.0.1` only and refuses any Host that isn't its own** (DNS rebinding).
- **The API needs the per-launch token,** swapped for an HttpOnly cookie. Slack's redirect to
  `/oauth/slack` alone needs none: its single-use, 10-minute state is the check. Any request but GET
  and HEAD whose `Origin` isn't reefd's own gets 403. Tauri plugin calls are allowed only from
  `http://127.0.0.1:*` (the capability files carry no comments, so this line is the record).
- **Live views pull state, never replay events;** the server decides every order.
- **Model text renders as limited markdown:** no raw HTML, no images, links only http, https, mailto.
- **The owner never sees a method, path, status code or internal error:** a failed request shows its
  sentence beside the control that sent it, and a page that can't load the shared one with Try again.

## Lifecycle and failure

- **Start-up:** lock the home, finish a restore, refuse a newer database, back up the database, migrate, recover.
  The backup from before an update is kept until every step of it has applied. Recovery ends open
  runs `interrupted`, resumes running jobs, turns `answered` cards `unsure` and removes artifacts'
  `index.lock` files, stale under the home lock. A slot due by then replaces its routine's old fire.
- **Every engine runs in its own process group and kills it when stdin closes,** so a dead reefd
  never leaves `claude` spending tokens.
- **Stop writes the run's end to the store first, then interrupts the engine,** so a crash between
  can't rerun a stopped message.
- **A run waits for an engine slot before it is claimed,** so the wait is no part of its time limit
  or its tries; a chat run or card click gets an engine slot before a waiting timer run, and a rate
  limit keeps the timer runs of every bot on that model from starting until Claude answers on it or a
  short random spread after its reset.
- **Timers fire in one reefd-wide loop, every 10 seconds,** so a timer run that works or waits for an engine
  slot never delays a fire. A fire cut off 3 times since it last waited offline tells the owner; a tidy tells nothing.
- **Every run has a time limit,** counted from the engine's first message after a 2-minute wait
  for it: 10 minutes for a chat run, 30 for a timer run. At the limit the run fails "took too long"
  and its messages are not retried. The git calls of a tool call into reefd, and of the artifacts' hook,
  run on the run's context, so the limit and Stop cancel them; the hook's also end after 30
  seconds. A tool call's store writes finish, so none is left half done, and so does a code job's
  start once it has begun its clone (its git ends at the jobs' own 2-minute limit).
- **Rate limits and server errors wait and run again,** as does a timer run with no internet (a
  routine's for half its interval), unless paused, deleted or overtaken by its next slot; nothing else.
- **Without a working `claude` of the minimum version, nothing starts an engine.**
- **A dead reefd starts again, forever, with a backoff up to 60 s; the window shows why.**
- **The first bot gets no routine:** it would read Slack before the owner chose a time.

## Distribution

- **Owner only, Apple Silicon, ad-hoc signed.** The owner starts and approves each release on GitHub.
- **reefd copies the home each day and keeps 7,** as the backup from before an update holds only the database. It names
  what it leaves out, so a new folder is copied. It leaves 1 GB free: a full disk ends reefd, and it would copy again.
- **A restore is staged while reefd runs and swapped in by the next start,** before the database opens, by renames: a
  start finishes one cut off, and undoes one that fails early. What it replaces stays 30 days, with the jobs' folders,
  which a start removes when no job row names them. The copy's unfinished work is stopped, or it would spend and push
  again. Timers stay, as on a Mac off since the copy: a due reminder runs once more, and nothing is sent or pushed.
- **The updater's private key is only in the owner's hands and GitHub's `release` environment,** never in
  the repo or `~/.reef`: who holds it can update every install. No job that builds the app can read it,
  nor the owner's Claude token for the AI tester, which each run gets only once the owner approves it.
