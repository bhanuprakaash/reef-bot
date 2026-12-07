# Artifacts behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `art.1` A bot's `Read`, `Edit`, `Write` and `Glob` are allowed only inside its own `artifacts/` folder; any other path is denied.
- `art.2` A `Write` or `Edit` over 8 KB is denied with "Too big for chat: start a job to make it."
- `art.3` Each change to an artifact is a commit in the folder's git repo and leaves a notice in chat that opens the artifact.
- `art.4` Files a job leaves in its `artifacts/` folder become new artifacts of its bot when it ends; one over 25 MB is skipped and the job-end reply says so; a job never changes an existing artifact.
- `art.5` A research job's report is saved as an artifact named for its question, and the job-end reply links it.
- `art.6` Reading an artifact a job made sets the outside-read flag; reading one the bot made does not.
- `art.7` Profile › Artifacts lists the bot's artifacts newest first; the side panel shows the newest three with View all.
- `art.8` An artifact opens as its own page with its kind, times and History; an older version opens read-only.
- `art.9` An HTML artifact runs in a sealed frame with no network and no access to Reef; the page is the app's height and scrolls inside.
- `art.10` Deleting a bot moves its artifacts to `~/.reef/deleted/`.
