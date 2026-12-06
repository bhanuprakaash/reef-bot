# Settings behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

## Settings

- `settings.1` The sidebar's gear opens Settings with General, Claude, Connections, Coding agent, Shared memory and Usage, in that order. Each opens its page.
- `settings.2` General has "Your name" at the top, then the data folder as read-only text with Show in Finder, then the app version. There is no import, open-at-login or updates row.
- `settings.3` The name saves 500 ms after typing stops, and at once on blur; no save goes out while the typing goes on. The sidebar shows the new name with no reload, and it survives a reload and a restart.
- `settings.4` When editing ends (blur), the name the field had when editing began is replaced by the final name, as a whole word, in every bot's persona, in the same transaction as the name. "Sam" → "Alex" changes "Sam" and "Sam's" but not "Samantha" or "SamSam". Memory files are unchanged.
- `settings.5` After a rename, the next run's prompt has the new name, both in `{owner}` and in the persona.
- `settings.6` A blank name is a 400 and changes nothing: not the name and not the personas.
- `settings.7` Show in Finder opens the home folder (reefd runs `open <home>`).
- `settings.8` Connections shows Slack as one tile in a grid, with its connected state. Check again in the tile's three-dots menu checks again and shows the new state. There is no workspace name, last read, Used by or Manage.
- `settings.9` Shared memory lists `me.md` and `people.md`, each with what it holds. Each opens in the Memory tab's file dialog, its text editable. Save writes the file directly, with no card and no notice, and a bot's next run reads the new text.
- `settings.10` Shared memory's Daily tidy row shows 03:00 and when a tidy last ran (the latest across bots), or "Not run yet" before the first one.
- `settings.13` An edit of `me.md` or `people.md` is saved against the text it was opened from. When a bot wrote the file since, Save is a 409, writes nothing, and the dialog says the file changed, keeping the owner's text and offering Reload, which shows the file's new text. A refetch while the dialog is open doesn't change the text in the box.
- `settings.11` A save while typing stores only the name, trimmed, and leaves the personas as they are. Typing "I" and then "Ian" leaves "I mean it" in a persona as it was.
- `settings.12` Typing "I", a pause, then "an" in the name, and then leaving the field, turns "You help Sam. I mean it." into "You help Ian. I mean it."; closing Settings with the field focused renames the personas too.

## First run

- `firstrun.1` First run has three steps: your name, Claude, your first bot. It has no Connect Slack step.
- `firstrun.2` The Claude step shows `claude`'s state. When `claude` is missing, signed out, too old or couldn't be checked, the step says which, gives the command that fixes it, and offers Check again. Next stays off until `claude` works.
- `firstrun.3` Check again, after the fix, turns Next on with no reload.
- `firstrun.4` The first bot is Catch-up with Slack on, even when Slack isn't connected. Its Profile's Slack line then points to Settings › Connections.

## Usage

- `usage.1` Usage is labelled "API-equivalent cost, from Claude's own numbers. On a subscription, this isn't what you pay."
- `usage.2` A test seeds runs and jobs (a job costs its session plus its verifiers) and sees the literal totals in the Today, Last 7 days and Coding jobs tiles. Days are this Mac's local days. Last 7 days is today and the 6 days before it.
- `usage.3` Every run counts its cost, kept in a new `usd` column on its `runs` row when it ends: chat, routine, follow-up, tidy and Send runs, failed ones too. A job's `jobs.usd` counts in Coding jobs and under the bot that started it. A deleted bot's cost leaves Usage with it.
- `usage.4` There is a bar for each of the last 7 days, oldest first and today last. A day with nothing has an empty bar.
- `usage.5` Each bot gets a bar and its 7-day total, most first.
