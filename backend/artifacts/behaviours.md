# Artifacts behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

- `art.1` A bot's `Read`, `Edit`, `Write` and `Glob` are allowed only inside its own `artifacts/` folder; any other path is denied.
- `art.2` A `Write` or `Edit` over 8 KB is denied with "Too big for chat: start a job to make it."
- `art.3` Each change to an artifact is a commit in the folder's git repo and leaves a notice in chat that opens the artifact.
- `art.4` Files a job leaves in its `artifacts/` folder become new artifacts of its bot when it ends; one over 25 MB is skipped and the job-end reply says so; a job never changes an existing artifact.
- `art.5` A research job's report, done or partial, is saved as an artifact named for its question, and the job-end reply links it.
- `art.6` Reading an artifact a job made sets the outside-read flag; reading one the bot made does not.
- `art.7` Profile › Artifacts lists the bot's artifacts newest first; the side panel shows the newest three with View all.
- `art.8` An artifact opens as its own page with its kind, times and History; an older version opens read-only.
- `art.9` An HTML artifact runs in a sealed frame with no network and no access to Reef; the page is the app's height and scrolls inside.
- `art.10` Deleting a bot moves its artifacts to `~/.reef/deleted/`.
- `art.11` A bot's `Write` or `Edit` of an `.html`, `.htm` or `.svg` file is denied: "Pages and drawings come from a job: start a job to make it."
- `art.12` A bot's `Write` or `Edit` of a file whose name has anything but letters, digits, `-`, `_`, `.` and spaces, starts with `.`, `:` or `-`, or is over 100 bytes is denied with the rule.
- `art.13` A run goes on when the bot's artifacts folder can't be made: its `<known>` leaves out the `<artifacts>` block.
- `art.14` A bot that can start a research job (Web on, Coding off) is told in `<artifacts>` to hand big or visual files to a job, not that it can't start one.
- `art.15` A job's file whose name holds a newline or a control character becomes an artifact under a safe name: each such character becomes `-`.
- `art.16` The artifact routes answer the list, one artifact's detail with History, its content (an older one with `?version=`, sent `nosniff`), and Show in Finder (`open -R` on its file); an unknown name or version is a 404.
