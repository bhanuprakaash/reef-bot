# Side panel and profile behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## Side panel

- `panel.1` The panel button opens the side panel, 320 px with no tabs: the open bot's creature and name over "View profile", as one link; then Now, Routines and Up next. There is no status line under the name, also while the bot runs.
- `panel.2` The side panel's header opens the profile page; the + beside Routines, there with or without routines, opens the routine dialog for a new routine.
- `panel.3` Now shows a running job: a turning ring in the running blue, its title, its current step, its repo and kind, how long its run has gone on, and Stop, which stops it. "View all jobs (n) →" under it lists every job, newest first, and a row opens that job. With no running job there is no Now.
- `panel.4` Routines lists each routine by its name, on a line of its own, over its schedule ("Weekdays 8:30") or "Paused" and its last outcome and when (told, quiet, skipped, failed or waiting, with its time: "Told 9:02", "Failed Nov 3 9:01") once it has fired; a row opens the routine dialog. With none it says "No routines yet", with + New routine.
- `panel.5` Up next lists queued jobs ("Queued") and active follow-ups (when each fires; `panel.7` once due); a job row opens the job, and a follow-up's menu has Cancel follow-up, which cancels it. With none it says "Nothing scheduled. Ask <bot> in the chat to remind you of something."
- `panel.6` The side panel's top (the bot and Close, or Back and Close over a job and the job list) stays in place while what is under it scrolls.
- `panel.7` Up next keeps a follow-up that is due until its run starts, marked "Due", and its menu still cancels it.

## Profile

- `profile.1` The island, the side panel's header and Open profile in a row's menu open the bot's profile, a page beside the sidebar (`/bots/<id>/profile`); a reload stays on it, and Back or Escape returns to the bot's chat.
- `profile.2` ~~The cover is drawn from the bot's colour by the cover formula (`utils/cover.ts`), for each of the nine colours; nothing about it is stored.~~ Retired: the profile has no cover; replaced by `profile.12`.
- `profile.3` The tabs are General, Connections, Memory, Skills and Artifacts, each 40 px high, with one underline under the active tab; there is no Lately, thinking status or Open chat.
- `profile.4` ~~The creature sits on the cover's edge with its own silhouette behind it; its body, the name, the first tab and each section start at the same left edge.~~ Retired: the profile has no cover; replaced by `profile.12`.
- `profile.5` General shows Job and voice with Edit, then Model, Effort, Time zone, Coding and Web search in one label column, with no text under them but, for Code and explore, that finished work is pushed as a draft PR without asking, then Delete; each saves as before (`bots.6`, `bots.20`, `jobs.45`, `setup.6`).
- `profile.6` Skills lists the bot's skills with the routines that use each; + New skill opens an empty dialog that writes nothing until Create. With none it says "No skills yet".
- `profile.7` Memory lists the bot's files with neutral icons, each opening read-only; with none it says "No memory files yet. <bot> writes them as it learns.", and there is no New file.
- `profile.8` Connections starts with its search, with no text above it, and shows the Settings row of each connection with this bot's switch (`slack.8`); one that isn't connected shows its state, at the same height, and its switch is disabled; one not signed in or that can't be checked has Open Settings, which opens Settings › Connections.
- `profile.9` Change look opens the creature picker on the bot's look and colour; Save changes them, and Cancel or Escape changes nothing.
- `profile.10` A job and voice longer than four lines shows its first four with Show more, which shows it whole, and Show less folds it again; its hard-wrapped lines read as one paragraph, and the stored text is unchanged.
- `profile.11` Rename beside the name turns it into a field that saves 500 ms after typing stops and on blur, and the sidebar and island show the new name with no reload; Enter or Escape ends it, staying on the profile; a blank name is never sent and keeps the field open, saying the bot needs a name.
- `profile.12` The header is one row: the creature at 40 px, the name with Rename, and Change look. There is no cover.
- `profile.13` Left, Right, Home and End move between the profile's tabs and open the one they reach; Tab stops only at the open one.
- `profile.15` On every tab, Back, the name row and the tab bar stay in place and only the tab under them scrolls, with its scrollbar beside it alone; a tab opens at its own top. 300 artifacts load 50 at a time, and those off screen load no page or picture.
- `profile.14` When the connections can't be checked, or Reef's connection is lost before the bot's lists arrive, the profile's tab says it couldn't load, why, and has Try again.
