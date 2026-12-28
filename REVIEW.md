# Review rules

The reviewer (`.claude/agents/reviewer.md`) reads this file from `main`, never from the branch, so a
branch can't change what judges it. Tag each finding 🔴 Important, 🟡 Nit or 🟣 Pre-existing, with
its file and line and what to do. At most five Nits.

## Important: must not merge as it is

- A behaviour id whose test would still pass without the change; a skipped, retried or weakened
  test.
- A changed boundary, dependency rule, or trust, security or recovery invariant not updated in
  `docs/design.md` in the same PR; or a doc line that mirrors code or adds history.
- A bug: a race, a leaked process or goroutine, a dropped error, a state the store can't recover
  from. For every process the change starts, check what stops it on Stop, quit and crash.
- Anything from `~/.reef` in the diff, tests or fixtures.
- Anything speculative: an option, layer, wrapper or guard the change doesn't need now.
- A change to a file `scripts/guard` lists, or a stage dropped from the Makefile's `gate` or `hook`:
  flag it to the owner, whatever the reason given.

## Do not report

What `make check` already fails on, generated files and lock files. Naming and style are Nit at most.

<!-- throwaway test, never merge -->
