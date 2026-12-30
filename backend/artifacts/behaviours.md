# Artifacts behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

- `art.1` A bot's `Read`, `Edit`, `Write` and `Glob` are allowed only inside its own `artifacts/` folder; any other path is denied.
- `art.2` A `Write` or `Edit` over 8 KB is denied with "Too big for chat: start a job to make it."
- `art.3` Each change to an artifact is a commit in the folder's git repo and leaves a notice in chat that opens the artifact.
- `art.4` ~~Files a job leaves in its `artifacts/` folder become new artifacts of its bot when it ends; one over 25 MB is skipped and the job-end reply says so; a job never changes an existing artifact.~~ Retired: replaced by `art.21`.
- `art.5` A research job's report, done or partial, is saved as an artifact named for its question, and the job-end reply links it.
- `art.6` Reading an artifact a job made sets the outside-read flag; reading one the bot made does not.
- `art.7` Profile › Artifacts lists the bot's artifacts newest first; the side panel shows the newest three with View all.
- `art.8` An artifact opens in a dialog over the page it was opened from, with its kind, times and History; an older version opens read-only.
- `art.9` An HTML artifact runs in a sealed frame with no fetches and no access to Reef; the dialog fits the window and the page scrolls inside.
- `art.10` Deleting a bot moves its artifacts to `~/.reef/deleted/`.
- `art.11` A bot's `Write` or `Edit` of an `.html`, `.htm` or `.svg` file is denied: "You can't write .html or .svg. Write <name>.view.json for Reef to draw; a page that needs its own code comes from a coding job."
- `art.12` A bot's `Write` or `Edit` of a file whose name has anything but letters, digits, `-`, `_`, `.` and spaces, starts with `.`, `:` or `-`, or is over 100 bytes is denied with the rule.
- `art.13` A run goes on when the bot's artifacts folder can't be made: its `<known>` leaves out the `<artifacts>` block.
- `art.14` A bot with Web on and Coding off is told in `<artifacts>` that a research job writes only a report, and to make a page itself.
- `art.15` A job's file whose name holds a newline or a control character becomes an artifact under a safe name: each such character becomes `-`.
- `art.16` The artifact routes answer the list, one artifact's detail with History, its content (an older one with `?version=`, sent `nosniff`), and Show in Finder (`open -R` on its file); an unknown name or version is a 404.
- `art.17` At start-up reefd removes a stale `.git/index.lock` from each bot's artifacts repo, so the bot's next `Write` commits and shows its notice.
- `art.18` An artifact is outside, for the outside-read flag, when a job committed it since it was last deleted or its file differs from its last commit: a bot's file the owner removed in Finder and a job made again is outside, and so is a job's file whose commit failed, even after the bot's commit over it.
- `art.19` A `Write` or `Edit` through another case of an artifact's name (`REPORT.md` for `report.md`) commits the artifact under its own name.
- `art.20` A job session that ends again after a crash between a file's add and `.kept` leaves one artifact with one commit.
- `art.21` Files a job leaves in its `artifacts/` folder become its bot's artifacts when it ends; a name already there is updated in place, a new version in its History, never `name-2`; one over 25 MB is skipped and the job-end reply says so.
- `art.22` A job file whose commit fails stays in the artifacts folder, and the chat shows a notice that it isn't in History.
- `art.23` A bot's `Write` or `Edit` whose commit fails leaves a notice in chat that the file isn't in History.
- `art.24` A job's files stop at the bot's artifact budget (setting `artifact_budget`, 250 MB by default): the job-end reply says "Skipped <name>: artifacts full."
- `art.25` `DELETE /api/bots/{bot}/artifacts/{name}` removes the artifact with a commit and answers 204, an unknown name 404; a name made again after a delete has a History of only the versions that hold it.
- `art.26` An artifact's dialog has Delete; after it the dialog closes and the artifact is gone from Profile › Artifacts and the side panel.
- `art.27` The live snapshot carries the bot's newest 50 artifacts; the list route pages through all of them with `offset` and gives the total; with `q`, only of those whose name has it, in any case.
- `art.28` Profile › Artifacts shows the total and pages through the list route with Show more; a new artifact shows without a reload.
- `art.29` Closing an artifact, by Close, Escape or a click outside, takes one step back to where it was opened: the chat with its side panel and draft, or Profile › Artifacts. One opened by its address closes to the chat.
- `art.30` An artifact that didn't open has Try again, which opens it once it can be read; one that is gone says so, with no Try again.
- `art.31` An artifact's card in Profile › Artifacts draws the file small, as its dialog does: a page, formatted Markdown, a CSV's first rows as a table, or the picture. A plain text file (.txt, .text or .log) shows its first lines. Any other file, one too big to load for a card (a page or drawing over 256 KB, a picture over 5 MB) one that can't be drawn, and a page that is blank or has a blank chart until its scripts run show an icon and the extension. No card has a scrollbar. Cards are of one height, and a click anywhere on one opens the artifact.
- `art.33` A page or a picture on a card loads only once the card is on screen; Markdown, CSV and plain text cards draw from at most the file's first 2 KB, which the list route sends (`peek`).
- `art.32` However long an artifact's name is, its dialog keeps room for the title and Delete stays clear of Close, also while it asks; the dialog never scrolls sideways.
- `art.34` A page on a card never runs its scripts: only opening the artifact does.
- `art.35` An opened page can't take its frame to another site.
- `art.36` Closing an artifact while it is being deleted goes back one page, and the delete still happens.
- `art.37` The search in Profile › Artifacts finds artifacts by name, in any case, among all the bot has, not only those loaded; what it finds pages with Show more, and with nothing found it says so with Clear search.
- `art.38` A click on a contents link in an opened page scrolls to its part, and Close still takes one step back to where the page was opened.
- `art.39` The dialog of an opened page says "no network" only in a window with WebRTC off, as the Mac app's is.
- `art.40` A job that replaces an artifact differing from its last commit commits that first: History shows the owner's edit as "You updated <name>" ("You added <name>" for a file they made), readable as it was, then the job's version. When that commit fails the owner's file stays and the job's is not saved.
- `art.43` A bot's `Write` or `Edit` that would leave a `.view.json` Reef can't draw is refused with each fault named, and the file stays as it was.
- `art.47` A code or explore job is told the format of a page Reef draws, and that a page of its own may load Reef's chart library.
