# Home behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours).

- `home.1` A second `reefd` on the same home exits non-zero with a clear error; the first keeps serving.
- `home.2` Each migration runs once; starting again applies nothing new.
- `home.3` A failed migration leaves the database as it was.
- `home.4` ~~A backup is taken before each migration, and only the last 3 are kept.~~ Retired: a start with four migrations kept only their middle steps and dropped the copy from before it; replaced by `home.6`.
- `home.5` A fresh home has one seeded bot, and `GET /api/bots` lists it.
- `home.6` A start that migrates takes one backup, of the database before its first migration; only the last 3 are kept.
- `home.7` A migration that fails on every start keeps the backup from before the update; the first start that applies every migration moves it among the last 3.
- `home.8` `reefd` refuses a database newer than it knows: it exits non-zero with one plain line on stderr and in `reefd.log`, before any backup or write.
- `home.9` A deleted bot's id goes to no new bot, on a home made before bot ids were `AUTOINCREMENT` too.
- `home.11` A `reefd.log` that reaches 10 MB is rotated to `reefd.log.1` (3 old files kept, the oldest dropped) and `reefd` keeps logging to a new `reefd.log`.
- `home.12` The chat and sidebar queries find each reply's sort key through the `events_run` index, not a scan of `events`.
- `home.13` A save made during a chat or sidebar read never gets `SQLITE_BUSY`: those reads take no write lock.
- `home.14` Undoing a routine that was added, changed, renamed, paused or removed leaves its row and bookmarks as they were before, every column, also after a restart.
- `home.15` Undoing a routine change keeps its bookmarks and last outcome as they are now, and a fire that waits, which then runs with the instructions, skills and schedule the undo put back; an undo that leaves the routine paused drops that fire.
- `home.16` A routine put back by Undo whose slot passed meanwhile takes its next slot; a paused one with no slot gets none.
- `home.17` Undoing a routine change is refused, with the reason, and writes nothing when the routine was changed or deleted since, or another routine has its name now.
- `home.18` A removed routine whose id is taken comes back under a new id, with its bookmarks.
- `home.19` Undoing a pending or queued follow-up leaves no row of it and no fire; one whose run still works leaves no row, and that run posts nothing.
- `home.20` Undoing a follow-up that ran or was cancelled is refused, saying which, and writes nothing.
- `home.21` Every foreign key into the rows that deleting a bot removes, but for the bot's own row, has an index, so the delete never scans a whole table for each row it removes.
- `home.22` Deleting a bot that has notices, a job's too, removes them and leaves other bots'.
- `home.23` `reef.db` is created with mode 0600.
- `home.30` A message sent to a bot after its brief sorts after the brief, also when a bot that had newer messages than the brief's bot is deleted in between.
