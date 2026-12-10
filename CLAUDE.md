# Reef Bot

Read `docs/design.md` before changing anything. Read `GLOSSARY.md` when you name a new type,
feature or user-facing text, and `docs/testing.md` when you add or change a test, a fake, an eval,
CI or a gate script.

- Prove changes by running the app, not by reading code.
- Plans and progress go in GitHub issues (the plan: #1), not in `docs/`.
- A better idea can beat what `docs/` says: propose it to the owner, and change the doc only once
  they agree.
- PRs target `main`.
- `~/.reef` holds the owner's email, Slack and memory: never commit it, never send it off this Mac.

## docs/design.md

- Most PRs don't touch it: change it only to add a subsystem or change a boundary, a dependency
  rule, or a trust, security or recovery invariant. Rewrite the line in place.
- Every line passes the deletion test: without it, could an agent break a boundary or repeat a
  costly mistake? A one-sentence why only where the obvious alternative is a trap.
- Never there: timings, benchmarks, eval scores, `claude` versions, UI copy, pixels or layout,
  code, schema, route or migration mirrors, test and CI plumbing (that is `docs/testing.md`).

## Rules

- Go follows `docs/go-style.md`; the web follows `docs/react-style.md`.
- Each PR has a Proof section: per acceptance line, the command and what it showed. No AI
  attribution in PR text.
- Each feature's `behaviours.md` lists what its tests must show (format in `docs/testing.md`); a
  test claims an id by its name. Never skip, retry or weaken a test to get green.
- `make check` is the gate (also the Stop hook); while working, `make e2e-affected` runs the tests
  a change touches and `make eval RUN=…` the evals it touches (`docs/testing.md`). `make format`
  fixes formatting.

## Definition of done

- `make check` and `make e2e-affected` pass locally; CI is green on the PR.
- Every acceptance line of the issue is proved by running the real thing and ticked in the issue
  (`gh issue edit <n> --body`). A line you couldn't prove stays unticked with a short note; a line
  only the owner can check goes under "Only you can check" with exact steps.
- A changed boundary or invariant is in `docs/design.md` in the same PR (see above).
- The reviewer agent (`.claude/agents/reviewer.md`) has run on the branch before the PR opens.
