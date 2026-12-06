# Claude behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `claude.1` Settings › Claude shows one card: the sign-in state from `claude auth status`, then the Version and Path of the `claude` Reef found. There are no model or effort pickers and no path field.
- `claude.2` Check again, in the card's three-dots menu, runs the check again and shows the new state with no reload.
- `claude.3` When `claude` is missing, signed out, below the minimum or couldn't be checked, Settings › Claude says which, with the command that fixes it; "Couldn't check" shows the error and not "Ready".
- `claude.4` With `claude` missing or below the minimum, nothing starts it and no model is called: a message fails with one line (missing: "Reef can't find Claude Code on this Mac. Install it with `curl -fsSL https://claude.ai/install.sh | bash`."; below the minimum, for example "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`."); a routine or follow-up that comes due ends with the same line in its error box; a job card's click and a Send card's click fail with it, and no job is made; a queued job, or one a restart would resume, ends `failed` with it as its report; the connections probe answers it as its error; the nightly tidy is skipped. No engine starts.
- `claude.5` After `claude` is updated, the next message runs with no Check again: a run that finds the block looks at `claude` again first (one `--version`), and a look that can't check keeps the block. Check again in Settings lifts it too.
- `claude.6` reefd's minimum version equals the engine's Agent SDK `claudeCodeVersion`. A test fails when they differ.
- `claude.7` A `claude` whose `--version` fails, or whose sign-in status isn't JSON, is "unchecked" with the error and `claude --version` as its fix, not "Ready" and not "signed out". The state is not kept (the next call checks again) and blocks no run.
- `claude.8` Reef finds `claude` on PATH, else at `~/.local/bin/claude`, where the installer puts it. The check and every run start the same binary, the one found now: a `claude` that appears earlier on PATH after reefd started is the one Check again names and the next run starts.
- `claude.9` While runs are blocked (no `claude`, or one below the minimum) a thin banner above the chat says why, with Check again, and the composer says "Bots are paused until Claude Code works"; once `claude` works the banner goes with no reload.
- `claude.10` Settings › Claude shows Ready or Needs you beside its title, Check again in the header's menu, and the rows Sign-in, Version (with "Needs 2.1.332 or newer") and Path; a problem shows its fix command.
