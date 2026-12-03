# Reef Bot

Read `docs/design.md` and `GLOSSARY.md` before changing anything. Use the glossary's words;
add a term there when it settles.

- Smallest change that does the job; no speculative options or layers.
- Unclear item or word: find its source first (`docs/design.md`, then the mock-up,
  reef-bot-mock). Still unclear: ask the owner. Never guess and act on it.
- Prove changes by running the app, not by reading code.
- A design decision goes into `docs/design.md` in the same PR as the change, with its reason and
  what it replaces. Rewrite a changed decision in place; git keeps the old one. Plans and progress
  go in GitHub issues (the plan: #1), not in `docs/`.
- Nothing in `docs/` is fixed: change it when a better idea beats it.
- PRs target `main`.
- `~/.reef` holds the owner's email, Slack and memory: never commit it, never send it off this Mac.
