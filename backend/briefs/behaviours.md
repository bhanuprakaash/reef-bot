# Brief behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## What reaches the owner

- `briefs.1` In a timer run only `notify_owner`'s text and Reef's brief status lines reach the owner, the text word for word; the run's own text is never shown.
- `briefs.2` ~~`notify_owner` exists only in timer runs; a chat run has no `owner` server.~~ Retired: a chat run can close an item; replaced by `briefs.41`.
- `briefs.3` A quiet day: a run that calls no `notify_owner` and closes no open item leaves no message and no outbox row, marks the fire done and moves bookmarks.
- `briefs.4` ~~A brief shows under a centred badge in the bot's colour with the routine's name and time; the badge opens that routine in Work.~~ Retired: the routine opens in its dialog, there is no Work tab; replaced by `briefs.26`.
- `briefs.5` A routine has no Slack check before it runs: a bot with Slack off runs without it and its brief has no brief status line; one with Slack signed out or never signed in runs, and its brief gets the failed-read brief status line (the line alone if the model says nothing), no bookmark moved.
- `briefs.6` A brief or a failed routine run in a bot whose chat isn't open marks that bot unread in the sidebar, with a white dot whatever the bot's colour, until its chat is opened.
- `briefs.7` `<recent_chat>` includes briefs, so the chat knows what a routine reported.

## Bookmarks

- `briefs.8` ~~A routine run's `<bookmarks>` gives each source's time to read from: that routine's bookmark, or 24 hours before the run's start when the routine has none; Slack's line says how to search from it (`after` with its Unix time, or `after:` the day before in the query; no Unix time in the query, no OR). A late run reads from the routine's last brief, so nothing is skipped.~~ Retired: replaced by `briefs.29`.
- `briefs.29` A routine run's `<bookmarks>` gives each source's time to read from: that routine's bookmark, or 24 hours before the run's start when the routine has none, never earlier than 11 days before the run's start. Slack's line says how to search from it (`after` with its Unix time, or `after:` the day before in the query; no Unix time in the query, no OR) and to read a channel with `slack_read_channel` `oldest` at that time and page to the end; a channel with its own newer bookmark gets a line of its own with its own `oldest`. A late run within 11 days reads from the routine's last brief, so nothing is skipped.
- `briefs.9` A source read with no failed call moves that routine's bookmark to the run's start, in the transaction that commits the brief; other routines' bookmarks, in this bot or another, don't move.
- `briefs.10` A source the run didn't read keeps its bookmark. Reads are `slack_read_channel`, `slack_read_thread`, `slack_search_public` and `slack_search_public_and_private`; `slack_search_channels` alone isn't one.
- `briefs.11` A follow-up's reads never move a bookmark.
- `briefs.12` A failed, stopped or killed run moves no bookmark and writes no ledger.
- `briefs.24` A routine run the owner stops ends like any failed run: its chat shows "Couldn't run: stopped".
- `briefs.25` A routine run still working after the time limit is ended, its engine and claude gone; its chat shows "Couldn't run: took too long".
- `briefs.26` A brief shows under a centred badge in the bot's colour with the routine's name and time; the badge opens that routine's dialog.
- `briefs.23` A routine reads only the sources among its bot's connections: a source the bot has off gets no `<bookmarks>` line and no bookmark; turned on later, its first window is 24 hours before that run.
- `briefs.13` On a first run, a source that failed or wasn't read keeps the window `<bookmarks>` showed, not a fresh 24 hours next time.
- `briefs.21` Deleting a routine deletes its bookmarks.
- `briefs.22` Two routines reading the same source keep their own bookmarks: a clean read by one leaves the other reading from its own last brief.
- `briefs.30` A channel read back to its `oldest` and paged to the end moves that routine's `slack:<channel>` bookmark to the run's start; a channel left half read keeps its own; other routines' bookmarks don't move; a failed source moves none.
- `briefs.31` A bookmark older than 11 days reads from 11 days before the run's start, and the brief has the status line "Slack had messages from more than 11 days ago; I skipped those." after the half-read line; a run that read Slack and tells nothing still leaves a brief with just that line. A run that didn't read Slack has no such line. A weekly routine that ran last week and starts at most 3.5 days after this week's slot skips nothing since that run.
- `briefs.36` A routine's brief posts at commit only if the routine still exists and is not paused, or the fire was a Run now; otherwise the run leaves no brief, no outcome, no bookmark move and no ledger write. A deleted routine never posts, also when a new routine has its id; a run still going posts if an Undo first puts its routine back under its old id. A failed run of such a routine posts nothing either. A follow-up is not guarded.

## Failed and half reads

- `briefs.14` A source whose server didn't connect, or with any tool error that isn't a known answer (matched at its start, `execution_failed: ` allowed), is failed: its bookmark stays (known answers: `execution_failed: channel_not_found`, `not_in_channel`, `thread_not_found`, as fake Slack serves them), and the brief starts with the failed-read brief status line, or the line goes alone. The fire is done, not retried.
- `briefs.15` A read whose result offers a next-page cursor (in `pagination_info`) that the run never follows is a half read: its bookmark stays, and the brief starts with the half-read brief status line (a run that tells nothing and closes nothing leaves no brief); paging to the end moves the bookmark and adds no line.
- `briefs.16` A source both failed and half read gets only the failed line.
- `briefs.27` A follow-up that tells something starts with the failed line ("Couldn't read Slack this time, so this doesn't cover it.") or the half-read line ("Slack had more than I read, so this may not cover everything."), with no late line and no next brief; one that tells nothing leaves the failed line alone when a source failed (`briefs.14`), and no message when none did and it closes nothing.
- `briefs.28` A routine whose run started over 5 minutes after it fired (the queue, a rate limit, a server error, no internet, or a Mac that slept while the run worked) shows "Late: ran at HH:MM, due at HH:MM, behind other runs, a Claude limit or outage, no internet or a sleeping Mac" (run start, then slot, in the bot's zone; another day as in `timers.41`); when Reef was closed while the fire was ready to run or running, not merely held by a limit, it ends "; Reef was closed for part of that time" instead. A routine fired over 5 minutes after its slot has one line, the `timers.41` one; when its run then started over 5 minutes after it fired, that line ends ", then waited behind other runs, a Claude limit or outage, no internet or a sleeping Mac", unless Reef was closed as above, which adds nothing.

## Ledger

- `briefs.17` `notify_owner`'s items are written to the bot's ledger at commit; a failed run writes none.
- `briefs.18` `resolve_item` closes an open item at commit; an id that isn't open is refused ("no open item <id>: use an id from <ledger>"), and so is a call that doesn't say in `closed` what it was and why it's closed; ids must match `^(slack|gmail):\S+$`.
- `briefs.19` ~~A timer run's `<ledger>` lists its bot's open items only, with the asked date: from the id's ts, else the first-reported date, labelled so.~~ Retired: replaced by `briefs.32`.
- `briefs.20` An item reported again keeps its first-reported date and updates its last-reported date.
- `briefs.32` A routine run's `<ledger>` lists its bot's open items last reported in the past 30 days, the most recently reported first, at most 50, each with the asked date: from the id's ts, else the first-reported date, labelled so; its first line says news on an item, even in a newer message, is told under its id there.
- `briefs.33` `<ledger>` stays within 8 KB; items cut end it with "N older items not shown".
- `briefs.34` An open item last reported over 30 days ago leaves `<ledger>` and `resolve_item`'s open list; its row stays.
- `briefs.35` A stamp id and a ts id of the same Slack channel and minute are one item, whichever is written first, in `notify_owner`'s items and in `resolve_item`; two different ts ids are two items, even in one minute; with no open match the id is kept as given; gmail ids are kept as given.
- `briefs.37` A follow-up run's first message has no `<ledger>` and it has no `resolve_item` tool.
- `briefs.38` Each open item a timer run closes, by `resolve_item` or by a `notify_owner` item with status `resolved`, is a brief status line `Closed: <line>` (its `closed`, or the item's summary in that call: what it was and why it's closed, never the summary it had while open), after the other status lines; a run that tells nothing else leaves a brief of just these lines, and the sidebar shows the first. An item first reported as resolved, or closed already, gives no line, one closed twice in a run gives one, and one closed and reported open again gives none. A run that closes something shows its half-read and skipped lines too, though it tells nothing. A `notify_owner` item whose status is neither `open` nor `resolved`, or whose summary is blank, is refused. A failed run closes nothing and says nothing.
- `briefs.39` The bot's next chat message and a new session's `<recent_chat>` carry a brief's `Closed: <line>` lines above its text, and they count as read from outside.
- `briefs.40` The badge over a deleted routine's brief is no button, while no newer routine has its id.
- `briefs.41` `notify_owner` exists only in timer runs; a chat run's `owner` server has only `resolve_item`.
- `briefs.42` A daily or weekly routine's run is told to say in one short line that nothing is new, unless its task is to tell the owner only if or when something happens; an `every Nm` routine's and a follow-up's are told to finish without a word.
- `briefs.43` `resolve_item` in the chat closes an open item at once, when the owner says it's done: no routine is told of it again, and the chat shows a notice "Closed: <line>" with what it was and why. Called without an id it answers with the open items, which counts as a read of `chat`; with none open it says so. An item closed already for the same message, also by a run that was put back, is named as closed already. It is refused in a run with no message of the owner. A routine run that started before the close can't open the item again, under either form of its Slack id, though its brief may still name it; a later one can.
