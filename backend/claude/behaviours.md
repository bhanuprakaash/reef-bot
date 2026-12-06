# Claude behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `claude.1` Settings › Claude shows one card: the sign-in state from `claude auth status`, then the Version and Path of the `claude` on PATH. There are no model or effort pickers and no path field.
- `claude.2` Check again, in the card's three-dots menu, runs the check again and shows the new state with no reload.
- `claude.3` When `claude` is missing, signed out, below the minimum or couldn't be checked, Settings › Claude says which, with the command that fixes it; "Couldn't check" shows the error and not "Ready".
- `claude.4` Below the minimum, nothing starts `claude`. A message gets a designed error that names the version needed, for example "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`." A routine or follow-up that comes due ends with the same line. A job `start` is refused with it. The nightly tidy is skipped. No engine starts.
- `claude.5` After `claude` is updated, the next message runs with no Check again: a run that finds the block looks at `claude` again first (one `--version`), and a look that can't check keeps the block. Check again in Settings lifts it too.
- `claude.6` reefd's minimum version equals the engine's Agent SDK `claudeCodeVersion`. A test fails when they differ.
- `claude.7` A `claude` whose `--version` fails, or whose sign-in status isn't JSON, is "unchecked" with the error and `claude --version` as its fix, not "Ready" and not "signed out". The state is not kept (the next call checks again) and blocks no run.
