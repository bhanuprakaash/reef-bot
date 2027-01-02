# Testing

The rules for tests a change must keep. The scripts' header comments (`scripts/affected`,
`scripts/gotest`, `scripts/testgate`) and `backend/internal/fakeapi`'s doc comment are the detail.

## Writing tests

- **Prove each behaviour at the cheapest layer that can fail for it:** unit tests for rules and
  races, end to end (real reefd, engine, `claude`, fakes) for wiring, a few Playwright flows. A test
  counts only if breaking the behaviour's code makes it fail.
- **The model is faked at the API and scripted per test (`fakeapi.Reply`); no recordings,** which
  break on every prompt change. Slack, GitHub, `WebSearch` and `WebFetch` have fakes too.
- **Tests never touch the owner's real secrets or `~/.reef`,** except the sandbox probe's keychain
  read, which is why `make e2e-sandbox` stays out of `make check`. Outside tools (`gh`, `az`,
  `open`, pushes) are recorded, never real.
- **Bot times are never literal:** e2e bots run near midday (`middayZone`); write times with
  `prompt.Stamp`.
- **Shorten waits through reefd's test variables (`REEF_RETRY_WAITS`, `REEF_TIMER_LIMIT`, which
  limits chat and Send runs too, `REEF_JOB_STUCK`), never by editing limits.** Playwright flows wait on events, never sleeps.
- **To prove a process is gone,** scope the check to this test and first show it finds the process
  while it runs.

## Behaviours

- **`behaviours.md` sits next to each feature's code:** one line per behaviour, approved by the
  owner before code. Line: ``- `chat.3` Reload keeps the history.`` Ids are never reused; a retired
  line stays struck with its reason: ``- `chat.2` ~~old~~ Retired: replaced by `chat.5`.``
- **A test claims an id by its name** and builds its own state, so it passes alone. When two tests
  fail on the same break, the cheaper keeps the claim.
- Model judgement stays out of `behaviours.md`; it lives with the evals.

## Evals

- **A prompt or tool-text change runs the real-model evals it touches before merge:**
  `make eval-affected` runs the cases the branch's diff changes and that have no recorded run since;
  `make eval RUN=<part of its name>` runs one scenario. `core.md` or anything in every prompt changes
  every case.
  Checks decide, a rubric line is a check; read the logged transcripts.
- **`RUN=` is part of a scenario name, `affected` (what `make eval-affected` runs), `tidy` (or
  `tidy/<case start>`) or `grader`; one that matches nothing fails.** `REEF_EVAL_AREAS=<area …>` keeps only the scenarios of those areas
  (`tidy` for the tidy cases); an area no eval has fails. Each run writes its scores as JSON to
  `.test-results/eval/`.
- **A PR's evals are capped at $30:** `make eval` refuses a run whose estimate doesn't fit what
  the branch has left (`scripts/eval-spend` prints what it spent), and drops the cases the cap stops
  midway. The estimate counts a case's coding jobs once it has been recorded with
  `spent_usd_per_run`. Only the owner raises it (`EVAL_CAP=<n>`).
- **Tool texts are pinned:** each tool server's descriptions and result texts sit in
  `backend/e2e/testdata/tools/`, one file per server (`bots.33`). A change to one regenerates them
  with `REEF_GOLDEN=update` on `TestToolTexts` (its failure prints the command), then runs the
  evals that use that server.
- **The blocks Go builds into a prompt, and the nightly tidy's message, are pinned** in
  `backend/e2e/testdata/prompts/` (`bots.35`). A change to one regenerates them with
  `REEF_GOLDEN=update` on `TestPromptBlocks` (its failure prints the command), then runs the evals
  whose areas `evals/areas` lists for it.
- **`evals/areas` maps each eval input to the areas it feeds** (the `inArea` names of
  `backend/e2e/*_eval_test.go`, and `tidy`); `*` is every area. `core.md` and what every run carries
  feed all of them, tool texts and the fake Slack included; the fake GitHub feeds `github` and
  `injection`; an area's eval file is an input of it. `scripts/eval-gate` and
  `make eval-affected` read origin/main's copy with the branch's lines added, so a branch can't
  shrink the map. An input file the map doesn't list, and a map line with no area, fail the gate.
- **`make check` runs `scripts/eval-gate`:** each case in `evals/baseline.json` records the hash of
  what it reads (`scripts/eval-gate hash`): its area's prompts, tool texts and fakes, its own block of
  the eval file, and the Go that block and the test that plays it reach, helper by helper. So a
  reworded case reruns alone, a helper reruns the cases that use it, and code the gate can't tie to a
  case reruns its area. A case whose hash differs from the one where the branch left `main` must be
  recorded at its current hash: run `make eval-affected`, then `scripts/eval-gate record`, which
  stamps each case with its hash, area and tier. A case
  that already has an entry at the same hash is pooled with it (passes, runs and failed checks
  added), so a flaky case can be re-run and recorded again; a different hash replaces the entry.
- **Each case has a tier.** A Regression case recorded on the branch must pass every run (3/3), or
  at least 80% of at least 6 pooled runs (5/6), unless `main`'s `exceptions` names it, with why and
  the tracking issue. A Capability case
  (`capability: true` on its scenario) is report-only: its score never fails the gate, but it must
  be recorded at its current hash like the rest. A case's area, tier and exception are taken
  from `main` when it is there, so a branch can't excuse its own drop; a tier that differs from
  `main`'s is printed, and fails when it moves a case out of Regression.
- **Every changed scenario needs an entry:** the gate reads the cases from the eval files, and fails on
  a new or changed one with no entry in the baseline, and on an entry with no case. A case that differs
  from `main`'s only in its hash fails: `record` rewrites the metrics, so it was not run.
- **A case on `main`'s baseline that is worse on the branch, or is gone, fails** unless
  `main`'s `exceptions` names it, or it is Capability. Worse: it meets the Regression bar on `main`
  and not on the branch, or it meets it on neither and has a lower pass rate. The gate warns, without failing, when a
  recorded case's pass rate, turns, tool calls, ToolSearch calls, tokens, p50 latency or cost per
  run moves more than 25% from `main`'s.
- **A model grades the rubric lines of scenarios 39 to 47 and of the held-out tone ones;** `make
  eval RUN=grader` checks it against the owner's labels in `backend/e2e/testdata/grader/labels.md`,
  which no eval run reads, so it is not an input. Every line needs labels; a held-out scenario's can
  stand on another scenario's labels for the same words. `REEF_EVAL_PERSONA` is only for making
  calibration transcripts: its scores are never recorded.

## Flakes and CI

- **`make e2e-affected` runs what the diff touches, in every suite but the finished app's two;** a change
  to a shared e2e helper selects all of those.
- **`make e2e-affected` then repeats the tests the branch adds, with every core busy**
  (`scripts/repeat-new`), but not new rows of a test table. It only reports. A test that failed some of
  its rounds fails at random: fix it before the PR opens. One that failed them all may just need macOS.
- **Read a run's records in `.test-results/<suite>/latest/`;** don't pipe test output through
  `grep`, `tail` or `head`.
- **Flaky tests are fixed, deleted with a reason, or quarantined; never skipped or retried to get
  green.** A failure that passes on a rerun gets a `flaky` issue with its output and the load.
  `scripts/quarantine.txt` changes only by an owner-approved PR.
- **CI runs every suite but the finished app's two on each PR, on macOS only:** jobs need Seatbelt
  and the login keychain.
  No self-hosted runner on the owner's Mac: it would run PR code next to `~/.reef`.
  When GitHub has no free Mac, `.github/workflows/rerun.yml` reruns the cancelled jobs of a PR
  or of the nightly run.
- **The finished app is tested each night on `main` and before a release**
  (`.github/workflows/mac-app.yml`), not on PRs: run that workflow on your branch when you change
  `desktop/`, how the app is built, or `window_test.go`. Its page links a video of the window flows.
- **An AI uses the finished app before a release, when the owner starts it**
  (`.github/workflows/ai-tester.yml`): about $2.55 at API prices, after the owner approves the
  `ai-tester` environment. It notes what looks wrong. Check each note before you call it a fault.
- **A branch can't weaken its own judge:** `scripts/guard` fails a branch that touches a file it
  lists. On a PR, `.github/workflows/guard.yml` runs it and waits for the owner's approval of that
  commit. Locally `make check` stops at such a change; CI runs the rest. A thread hands the owner a
  patch, and `scripts/owner-change` runs a check that leaves the guard out, on `main` and then with
  the patch, before it opens the PR.
- **The pre-push hook runs `scripts/rules` on the checked-out branch,** so a bad commit title stops
  before the push; `bun install` (run by `make`) installs it from `scripts/pre-push`.
- **`make dev` needs a terminal;** from a non-interactive shell use `tail -f /dev/null | make dev`.
