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
  `make eval RUN=<part of its name>`; `core.md` or anything in every prompt runs the full `make eval`.
  Checks decide, a rubric line is a check; read the logged transcripts.
- **`RUN=` is part of a scenario name, `tidy` (or `tidy/<case start>`), `links` or `grader`; one
  that matches nothing fails.** Each run writes its scores as JSON to `.test-results/eval/`.
- **Tool texts are pinned:** each tool server's descriptions and result texts sit in
  `backend/e2e/testdata/tools/`, one file per server (`bots.33`). A change to one regenerates them
  with `REEF_GOLDEN=update` on `TestToolTexts` (its failure prints the command), then runs the
  evals that use that server.
- **`make check` runs `scripts/eval-gate`:** a branch that changes `backend/prompt/*.md`,
  `backend/memory/tidy.md`, `backend/e2e/testdata/tools/*` or `evals/baseline.json` needs a case in
  `evals/baseline.json` recorded at the current inputs; one that changes `core.md` needs every case.
  After `make eval`, `scripts/eval-gate record` writes each case you ran with its inputs hash.
- **A case on `main`'s baseline that scores fewer passes on the branch, or is gone, fails** unless
  `main`'s `exceptions` names it, with why and the tracking issue. A branch can't excuse its own drop.
- **A model grades the rubric lines of scenarios 39 to 47;** `make eval RUN=grader` checks it against
  the owner's labels in `backend/e2e/testdata/grader/labels.md`. `REEF_EVAL_PERSONA` is only for
  making calibration transcripts: its scores are never recorded.

## Flakes and CI

- **`make e2e-affected` runs what the diff touches, in every suite;** a change to a shared e2e helper
  selects every suite.
- **Read a run's records in `.test-results/<suite>/latest/`;** don't pipe test output through
  `grep`, `tail` or `head`.
- **Flaky tests are fixed, deleted with a reason, or quarantined; never skipped or retried to get
  green.** A failure that passes on a rerun gets a `flaky` issue with its output and the load.
  `scripts/quarantine.txt` changes only by an owner-approved PR.
- **CI runs every suite on each PR, on macOS only:** jobs need Seatbelt and the login keychain.
  No self-hosted runner on the owner's Mac: it would run PR code next to `~/.reef`.
- **A branch can't weaken its own judge:** `scripts/guard` fails a branch that touches a file it
  lists; the owner changes those by hand.
- **`make dev` needs a terminal;** from a non-interactive shell use `tail -f /dev/null | make dev`.
