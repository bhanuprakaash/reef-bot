# Reef Bot

Read `docs/design.md` and `GLOSSARY.md` before changing anything. Use the glossary's words;
add a term there when it settles.

- Smallest change that does the job; no speculative options or layers.
- Unclear item or word: find its source first (`docs/design.md`).
  Still unclear: ask the owner. Never guess and act on it.
- Prove changes by running the app, not by reading code.
- A design decision goes into `docs/design.md` in the same PR as the change, with its reason and
  what it replaces. Rewrite a changed decision in place; git keeps the old one. Plans and progress
  go in GitHub issues (the plan: #1), not in `docs/`.
- Nothing in `docs/` is fixed: change it when a better idea beats it.
- PRs target `main`.
- `~/.reef` holds the owner's email, Slack and memory: never commit it, never send it off this Mac.

## Rules

- Go follows `docs/go-style.md`; the web follows `docs/react-style.md`.
- Branches `<type>/<slug>` (`feat`, `fix`, `chore`, `docs`, `test`, `build`). Conventional commits:
  one-line subject, no ticket ids in it, no AI attribution anywhere.
- Each PR has a Proof section: per acceptance line, the command and what it showed.
- Comments only for a constraint the code can't show.
- Behaviours: each feature's `behaviours.md` lists what its tests must show (format in
  `docs/design.md`, Verification). A test claims an id by its name; `scripts/behaviours` checks.
  Never skip, retry or weaken a test to get green.
- A failure that passes on a rerun with no edit gets a `flaky` issue with its output and the load;
  never rerun silently. Quarantine only through a PR to `scripts/quarantine.txt` that the owner
  approves.
- `make check` is the gate (also the Stop hook); `make gen` after changing `backend/protocol` or
  `backend/api`; `make format` fixes formatting. Never edit a `.gen.ts` file.
- While working, `make e2e-affected` runs the tests a change touches, in every suite (`docs/design.md`,
  Verification).
- `make e2e-jobs` runs the jobs tests that `make check` leaves out (build tag `jobs`), `make e2e-sandbox`
  the sandbox probes, `make e2e-ui` the Playwright flows. CI runs all four on every PR and is the merge
  gate; locally, `make e2e-affected` runs what a change touches.
- `make eval` runs only the scenarios a change touches (`RUN=…`); which ones: `docs/design.md`,
  Verification, "Run the evals a change touches".

## Testing

- Prove each behaviour at the cheapest layer that can fail for it (`docs/design.md`, Verification).
  End to end, for wiring: the real reefd, engine and `claude` against a temp home and the fake API
  (`backend/internal/fakeapi`; its doc comment is the guide). Example: `backend/engine/engine_test.go`.
- A test scripts the model with `fakeapi.Reply` (text, a pause, or an error status), never the
  owner's `claude` login: the fake's `Env()` gives `claude` a dummy key and blocks off-host calls.
- Tests fail, never skip, when `claude` or the engine binary is missing. `make test` builds the
  engine and sets `REEF_ENGINE`.
- Read a run's records in `.test-results/<suite>/latest/` (`go.json`, Playwright traces); don't pipe
  test output through `grep`, `tail` or `head`.
- To prove a process is gone, scope the check to this test (a unique path in its command line)
  and first show the check finds it while it runs.

## Definition of done

- `make check` and `make e2e-affected` pass locally; CI is green on the PR.
- Every acceptance line of the issue is proved by running the real thing and ticked in the issue
  (`gh issue edit <n> --body`). A line you couldn't prove stays unticked with a short note; a line
  only the owner can check goes under "Only you can check" with exact steps.
- Design changes are in `docs/design.md` in the same PR.
- Anything made for testing (servers, temp homes, scratch files, branches) is removed.

## Slice verification

A slice (an issue labelled `slice`) closes after one pass on Opus, recorded in one comment on it:

1. Re-run every acceptance line of every sub-issue against `main` with the real thing and the fake
   API; run the real-model verify skill once.
2. `interrogate` the slice's diff: standards, spec against `docs/design.md`, correctness, design.
3. `blast-radius` on what the slice changed that earlier slices use; prove the fact it's safe
   because of by running code.
4. Gremlins (`go run github.com/go-gremlins/gremlins/cmd/gremlins@v0.5.1 unleash <pkg>`) on the
   changed packages; each surviving mutant is a finding.
5. Each finding becomes a ticket or a written reason to skip it.
