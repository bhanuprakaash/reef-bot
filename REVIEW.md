# Review rules

The review gate before each PR: the reviewer (`.claude/agents/reviewer.md`) reads this file from
`main`, never from the branch under review, so a branch can't change what judges it. Tag each
finding 🔴 Important, 🟡 Nit or 🟣 Pre-existing, and give its file and line and what to do.

## What Important means here

Important is a change that must not merge as it is:

- A new or changed behaviour id whose test would still pass without the change.
- A skipped, retried or weakened test: a looser assertion, a longer timeout hiding a race, a deleted
  case.
- A new subsystem or a changed boundary, dependency rule, or trust, security or recovery invariant
  not updated in `docs/design.md` in the same PR.
- Bloat in `docs/design.md`, `docs/testing.md` or `GLOSSARY.md`: a line that fails the deletion test
  (without it, could an agent break a boundary or repeat a costly mistake?), mirrors code, schemas,
  routes, UI copy or pixels, or `behaviours.md`, or adds a bug-fix story, a timing or dead history.
- A branch that drops `designdoc` or `guard` from the Makefile's `gate` or `hook` target.
- A bug: a race, a leaked process or goroutine, a dropped error, a state the store can't recover
  from.
- Anything from `~/.reef` in the diff, the tests or the fixtures.
- Anything speculative: an option, layer, wrapper, interface or guard the change doesn't need now.
- A change to `.claude/settings.json`, `scripts/check`, `scripts/guard`, `scripts/designdoc`,
  `.claude/agents/reviewer.md` or this file. The PR must say why; flag it to the owner, whatever
  the reason given.

Words that differ from `GLOSSARY.md`, naming and style are Nit at most.

## Cap the nits

Report at most five Nits per review.

## Do not report

- What `make check` already fails on: gofmt, Biome, golangci-lint, `go vet`, type errors, a stale
  generated file, a behaviour id with no test, a `scripts/designdoc` line cap or banned pattern
  (unless the branch changed the Makefile's `gate` or `hook` target).
- Generated files (`*.gen.ts`) and lock files (`bun.lock`, `go.sum`, `Cargo.lock`).

## Always check

- Each behaviour id the diff adds or changes, against its test.
- Every process the change starts: what stops it on Stop, on quit and on a crash.
