# Backup behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours).

- `backup.1` A day's copy holds the database, which opens and reads back, and the home's other files: memory, skills, artifacts and a folder added later; files keep their mode, folders are 0700, links stay links, and a pipe is left out.
- `backup.2` `logs`, `backups`, `deleted`, `work`, the lock and the live database's files are left out, at the top of the home only.
- `backup.3` There is one copy a date: a later try that date changes nothing, and the first after midnight makes the next.
- `backup.4` Only the newest 7 daily copies are kept; the copies from before an update, and a folder not named for a date, stay.
- `backup.5` A copy a crash cut short is replaced, of the same date or an earlier one.
- `backup.6` A copy that fails removes no older one and leaves nothing half made.
- `backup.7` A quit in the middle of a copy ends it there and leaves no copy.
- `backup.8` A message sent while a big database is copied is saved without waiting for the copy.
- `backup.9` A started `reefd` makes the day's copy, and a `reefd` started on the copy shows the chat and the memory.
- `backup.10` A copy that would leave less than 1 GB free, counting the database and the files, is not made, and says how much must be free.
- `backup.11` A commit a bot makes while its artifacts are copied leaves the copied repo whole: nothing in it names a missing object.
- `backup.21` A file or folder that can't be read is left out and its path logged, and the rest is copied; a copy that can't be written fails.
- `backup.22` A file that goes while the copy is made is left out.
- `backup.23` A removal of an old copy cut off leaves no part of it under its date, and the next day's copy finishes it.
