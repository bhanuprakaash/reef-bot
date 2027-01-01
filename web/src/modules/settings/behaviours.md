# Settings behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## Settings

- `settings.1` ~~The sidebar's gear opens Settings with General, Claude, Connections, Coding agent, Shared memory and Usage, in that order. Each opens its page.~~ Retired: the coding agent page is "Reef agent" and the dialog is larger, with icons; replaced by `settings.14`.
- `settings.2` ~~General has "Your name" at the top, then the data folder as read-only text with Show in Finder, then the app version. There is no import, open-at-login or updates row.~~ Retired: General shows the name as text with Edit, and the avatar; replaced by `settings.15`.
- `settings.3` The name saves 500 ms after typing stops, and at once on blur; no save goes out while the typing goes on. The sidebar shows the new name with no reload, and it survives a reload and a restart.
- `settings.4` When editing ends (blur), the name the field had when editing began is replaced by the final name, as a whole word, in every bot's persona, in the same transaction as the name. "Sam" → "Alex" changes "Sam" and "Sam's" but not "Samantha" or "SamSam". Memory files are unchanged.
- `settings.5` After a rename, the next run's prompt has the new name, both in `{owner}` and in the persona.
- `settings.6` A blank name is a 400 and changes nothing: not the name and not the personas.
- `settings.7` Show in Finder opens the home folder (reefd runs `open <home>`).
- `settings.8` ~~Connections shows Slack as one tile in a grid, with its connected state. Check again in the tile's three-dots menu checks again and shows the new state. There is no workspace name, last read, Used by or Manage.~~ Retired: connections are cards with Check again on them; replaced by `settings.17`.
- `settings.9` Shared memory lists `me.md` and `people.md`, each with what it holds. Each opens in the Memory tab's file dialog, its text editable. Save writes the file directly, with no card and no notice, and a bot's next run reads the new text.
- `settings.10` Shared memory's Daily tidy row shows 3:00 and, among bots whose latest tidy didn't fail, when the latest one ended; "Not run yet" before any bot's first tidy.
- `settings.13` An edit of `me.md` or `people.md` is saved against the text it was opened from. When a bot wrote the file since, Save is a 409, writes nothing, and the dialog says the file changed, keeping the owner's text and offering Reload, which shows the file's new text. A refetch while the dialog is open doesn't change the text in the box.
- `settings.11` A save while typing stores only the name, trimmed, and leaves the personas as they are. Typing "I" and then "Ian" leaves "I mean it" in a persona as it was.
- `settings.12` Typing "I", a pause, then "an" in the name, and then leaving the field, turns "You help Sam. I mean it." into "You help Ian. I mean it."; closing Settings with the field focused renames the personas too.
- `settings.14` ~~Settings is a 1040×760 dialog in a 1440×900 window, with a nav of icon and label: General, Claude, Connections, Reef agent, Shared memory and Usage, in that order. Each opens its page, whose title has no text under it and stays in place while the page scrolls; "Coding agent" alone appears nowhere.~~ Retired: Backups is a page too; replaced by `settings.39`.
- `settings.15` General shows Your name as text beside your avatar, with Edit; then Avatar with its picker; then the data folder in mono with Show in Finder; then the app version. There is no import, open-at-login or updates row.
- `settings.16` Edit turns the name into a focused field whose saves follow `settings.3`, `settings.4`, `settings.11` and `settings.12`; Enter or leaving the field shows the name as text again.
- `settings.17` ~~Connections lists each connection as a row, every one 64 px high in every state: Slack with its logo, "Channels, DMs, threads" and its state ("Connected", "Sign in again in Claude Code (/mcp)", "Not set up in Claude Code", "Couldn't reach Slack" or "Checking…"); Check again checks again and shows the new state. There is no workspace name, last read, Used by or Manage.~~ Retired: Reef signs in to Slack itself, so there is no Check again; replaced by `settings.37`.
- `settings.37` Connections lists each connection as a row, every one 64 px high in every state: Slack with its logo, "Channels, DMs, threads" and its state ("Not signed in", "Finish in your browser", "Signed in to <team>", "The sign-in expired" or "Couldn't check Slack"). A sign-in opens Slack's page in the browser (the first from the form under the row, `settings.38`), with a "Page didn't open?" link while it waits; signed in, its menu has Sign in again and Sign out, and while it signs in again, Sign out. There is no workspace switcher, last read, Used by or Manage.
- `settings.39` Settings is a 1040×760 dialog in a 1440×900 window, with a nav of icon and label: General, Claude, Connections, Reef agent, Shared memory, Usage and Backups, in that order. Each opens its page, whose title has no text under it and stays in place while the page scrolls; "Coding agent" alone appears nowhere.
- `settings.40` Backups lists the copies newest first, each with its day and time, "Before restoring" for those, and Restore. Restore asks first, saying what goes back and what will stop; Cancel changes nothing. Restore in the dialog says Reef is restarting, and once it has, the chat shows the restored state and what it replaced is listed.
- `settings.41` Backups shows why the daily copy failed, says in the dialog why a restore couldn't be made, and says so, with Try again, when the list can't be loaded.
- `settings.38` Signed out, Connect Slack opens a form under the row and starts no sign-in: a link that creates the owner's Slack app, a Client ID field, and Connect, disabled while the field is empty. A wrong id shows Reef's sentence and can be corrected, also while Slack's page is open. The form stays while the first sign-in waits, also after leaving the page; signed in, the form and the sentence go.
- `settings.18` Reef agent shows the crab and sets Does the work and Checks the work, refusing the same model for both; it lists the repos one line each (name and path), and Remove, in red with a bin, in a row's menu removes one and the list updates; with none it says "No repos yet" and how one gets there. There are no limits and no safety line.
- `settings.19` In the app, General shows Open at login after the data folder, with "Routines only run while Reef is running." and a switch showing whether the login item is on; flipping it turns the login item on or off, and the switch shows the new state after a reload.
- `settings.20` In the app, the Version row shows "Reef <version>" and "Up to date · checked <time>" with Check now. A check runs when the app starts and every 24 h; Check now checks again and shows the new time.
- `settings.21` When a newer version is found, the row shows "Reef <x.y.z> is ready" with Install. Install shows "Downloading…" until the download ends, then the app relaunches.
- `settings.22` A check that fails shows "Couldn't check: <error>" with Check now, which checks again.
- `settings.23` Install while a run or job is running asks first, naming what will stop ("1 job and 1 run will stop"); Cancel installs nothing and leaves them running. With nothing running, Install asks nothing.
- `settings.24` Shared memory's Daily tidy row names each bot whose latest tidy failed, with its error; a bot whose tidy waits out a rate limit is not named.
- `settings.25` A job's cost limits are $5 for a code job, $2 for an explore job, $1 for a research job and $2 for the verifier until set; `GET /api/coding` gives them as `codeUSD`, `exploreUSD`, `researchUSD` and `verifierUSD`, and a PUT of the four shows in the next GET.
- `settings.26` A PUT with a zero cost limit keeps the stored one, so a PUT of the two models alone changes no limit.
- `settings.27` Reef agent has a Default budgets section: a dollar field each for Code job, Explore job, Research job and Verifier, showing the saved limit ($5, $2, $1 and $2 at first).
- `settings.28` Leaving a budget field, or Enter in it, saves it and a reload shows it; a field left empty or at zero shows the saved value again.
- `settings.29` Reef agent and Shared memory each say what they couldn't load and why, with a Try again that loads it, not empty headings.
- `settings.30` A repo's menu in Reef agent closes on a click elsewhere, on Escape (Settings stays open) when another repo's menu opens and when the focus leaves it.
- `settings.31` A menu that would run past the end of its page or the window opens upwards.
- `settings.32` Every Settings page sits in the same place, also where scrollbars take space and only one page scrolls; a long repo name is cut and leaves its path room.
- `settings.33` Connections lists Slack and GitHub from the start, each "Checking…" until the first check ends, so the list doesn't grow.
- `settings.34` A shared file that is gone says so at once, with no retries, and one still loading shows its shape.
- `settings.35` A blank name for the owner is never sent: the field stays open and says to enter one, and the name typed next replaces the old one in every persona.
- `settings.36` When Slack and GitHub both have an error, Connections shows both.

## First run

- `firstrun.1` First run has three steps: your name, Claude, your first bot. It has no Connect Slack step.
- `firstrun.2` The Claude step shows `claude`'s state. When `claude` is missing, signed out, too old or couldn't be checked, its row says which (Not installed, Signed out, Too old or Couldn't check), the step says why, gives the command that fixes it, and offers Check again. Next stays off until `claude` works.
- `firstrun.3` Check again, after the fix, turns Next on with no reload, and the row says Ready.
- `firstrun.4` The first bot is Reef: the third step shows it, and Open Reef saves the owner's name and opens Reef's chat.
- `firstrun.5` ~~The Claude step's row says Ready, Not installed, Signed out, Too old or Couldn't check, each with its fix command, and Check again.~~ Retired: merged into `firstrun.2` and `firstrun.3`.
- `firstrun.6` A fresh home starts with Reef; first run only sets the owner's name, so no bot is deleted and nothing moves to `deleted/`.

## Usage

- `usage.1` Usage says under its totals "Priced as API use. On a subscription, this isn't what you pay."
- `usage.2` A test seeds runs and jobs (a job costs its session plus its verifiers) and sees the literal totals in the Today, Last 7 days and Jobs, last 7 days tiles. Days are this Mac's local days. Last 7 days is today and the 6 days before it.
- `usage.3` Every run counts its cost, kept in a new `usd` column on its `runs` row when it ends: chat, routine, follow-up, tidy and Send runs, failed ones too. A job's `jobs.usd` counts in Jobs and under the bot that started it. A deleted bot's cost leaves Usage with it.
- `usage.4` There is a bar for each of the last 7 days, oldest first and today last. A day with nothing has an empty bar.
- `usage.5` Each bot gets a bar and its 7-day total, most first.
- `usage.6` Each bot's row in Usage shows its jobs' cost under its name when it has any.

## Avatar

- `avatar.1` A home with no avatar gets one of the 12 (shell, drop, anchor, lighthouse, sailboat, waves, sun, moon, buoy, compass, gem, island) at random when reefd starts, and keeps it: a restart shows the same one.
- `avatar.2` Settings › General's picker shows the 12 in that order; picking one saves it at once, and the sidebar's footer and the Your name row show it with no reload.
- `avatar.3` A stored avatar that isn't one of the 12 shows as the shell; saving one that isn't is a 400 and changes nothing.
