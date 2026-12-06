# Claude behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `claude.1` Settings › Claude shows one card: the sign-in state from `claude auth status`, then the Version and Path of the `claude` on PATH. There are no model or effort pickers and no path field.
- `claude.2` Check again, in the card's three-dots menu, runs the check again and shows the new state with no reload.
- `claude.3` When `claude` is missing, signed out or below the minimum, Settings › Claude says which, with the command that fixes it.
- `claude.4` Below the minimum, nothing starts `claude`. A message gets a designed error that names the version needed, for example "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`." A routine or follow-up that comes due ends with the same line. A job `start` is refused with it. The nightly tidy is skipped. No engine starts.
- `claude.5` After `claude` is updated, Check again (or a restart) lifts the block, and the next message runs.
- `claude.6` reefd's minimum version equals the engine's Agent SDK `claudeCodeVersion`. A test fails when they differ.
