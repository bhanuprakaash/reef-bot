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
