# Review rules

The reviewer (`.claude/agents/reviewer.md`) reads this file from `origin/main`, so a branch can't
change what judges it. Each finding names the rule, the file and line, and what to do.

1. Each new or changed behaviour id has a test that claims it by name and would fail without the
   change.
2. No skipped, retried or weakened tests (a looser assertion, a longer timeout hiding a race, a
   deleted case).
3. A changed decision is updated in `docs/design.md` in the same PR, with its reason and what it
   replaces.
4. Code, tests, docs and UI use the glossary's words (`GLOSSARY.md`).
5. Nothing speculative: no option, layer, wrapper, interface or guard the change doesn't need now.
6. No hand edits to a `.gen.ts` file: it matches what `make gen` writes.
7. Nothing from `~/.reef` in the diff, the tests or the fixtures.
8. A PR that changes `.claude/settings.json`, `scripts/check`, `scripts/guard` or this file says
   why; flag it to the owner.
