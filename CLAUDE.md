# Reef Bot

- Prove changes by running the app, not by reading code.
- Plans and progress go in GitHub issues (the plan: #1), not in `docs/`.
- A better idea can beat what `docs/` says: propose it to the owner, and change the doc only once
  they agree.
- PRs target `main`.
- `~/.reef` holds the owner's email, Slack and memory: never commit it, never send it off this Mac.

## Rules

- The web follows `docs/react-style.md`.
- Each PR has a Proof section: per acceptance line, the command and what it showed.
- Commits carry no AI attribution.
- Each feature's `behaviours.md` lists what its tests must show; a test claims an id by its name.
  Never skip, retry or weaken a test to get green.
- A comment says why, not what; when you change code, fix or delete every comment it makes untrue.
- `make check` is the gate (also the Stop hook); while working, `make e2e-affected` runs the tests
  a change touches and `make eval RUN=…` the evals it touches. `make format` fixes formatting.

## Definition of done

- `make check` and `make e2e-affected` pass locally; CI is green on the PR.
- A change you can see in the app was used by hand with the `verify` skill
  (`.claude/skills/verify/SKILL.md`), and the PR quotes the exact messages sent to the bot.
- Every acceptance line of the issue is proved by running the real thing and ticked in the issue
  (`gh issue edit <n> --body`). A line you couldn't prove stays unticked with a short note; a line
  only the owner can check goes under "Only you can check" with exact steps.
- A changed boundary or invariant is in `docs/design.md` in the same PR.
- The reviewer agent (`.claude/agents/reviewer.md`) has run on the branch before the PR opens.
