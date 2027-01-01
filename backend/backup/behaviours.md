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
- `backup.12` Restoring a copy puts the chat and the memory back as they were then: `reefd` exits with code 0 by itself and its next start swaps the data in. What it replaced is listed, and restoring that brings it back. A name not in the list is a 404.
- `backup.13` A restored home does nothing on its own: a job, a run and a message that were unfinished are stopped, and a send that was on its way is unsure, not sent.
- `backup.14` In the staged copy alone, queued, running and interrupted jobs and open runs are stopped, a message no run took reads as stopped, a card's or job's end waits for the owner's next message, and no session from before is resumed, as it would know what was said after the copy; timers that waited still wait.
- `backup.15` A restore sets the jobs' folders beside the home aside with the data, and they come back with it; a daily copy has none.
- `backup.16` A restore cut off after any step is finished by the next start, which drops one that was only half staged; a locked home is refused.
- `backup.17` A restore that can't be made (a name not in the list, no room, no database, a newer Reef's, jobs' folders on another disk, one already waiting) changes nothing and says why in a sentence.
- `backup.18` The copies are listed newest first, daily and from before a restore, each with when it was made.
- `backup.19` Copies from before a restore aren't among the 7 daily ones and are removed 30 days after they were made.
- `backup.20` A daily copy that fails is told as a sentence until one succeeds.
- `backup.21` A file or folder that can't be read is left out and its path logged, and the rest is copied; a copy that can't be written fails.
- `backup.22` A file that goes while the copy is made is left out.
- `backup.23` A removal of an old copy cut off leaves no part of it under its date, and the next day's copy finishes it.
