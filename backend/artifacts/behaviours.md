# Artifacts behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `art.1` A bot's `Read`, `Edit`, `Write` and `Glob` are allowed only inside its own `artifacts/` folder; any other path is denied.
- `art.2` A `Write` or `Edit` over 8 KB is denied with "Too big for chat: start a job to make it."
- `art.3` Each change to an artifact is a commit in the folder's git repo and leaves a notice in chat that opens the artifact.
- `art.10` Deleting a bot moves its artifacts to `~/.reef/deleted/`.
