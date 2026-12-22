# Checks of the UI against its design

The real reefd and web app, a scripted model and a fake Slack on a fixed port, from a fresh home. No
real account, data folder or network service is used.

## Run

Needs Go, bun, Node, the repo's own `make` prerequisites and a `claude` CLI on PATH (CI pins
`@anthropic-ai/claude-code@2.1.345`; the tests point it at a fake API, so no sign-in).

    e2e/verify/serve.sh start full     # http://127.0.0.1:7801/?token=reef-verify; stop, restart, firstrun
    e2e/verify/run.sh                  # 1-parity, 2-flows, 4-regressions, 3-firstrun
    cd e2e/verify && ../node_modules/.bin/playwright test -c playwright.config.ts 5-feedback
    BOMBADIL=<executable> e2e/verify/bombadil.sh kinds --time-limit 4m > kinds.log
    python3 e2e/verify/tools/violations.py kinds.log
    cd e2e/verify && node tools/layout.cjs   # needs a running server; screenshots and layout.json

- `VERIFY_PORT` picks the port and `VERIFY_ORIGIN=http://127.0.0.1:<port>` points the Playwright checks at
  it. `VERIFY_OUT` is where rows and screenshots go. `run.sh` does not run `5-feedback`.
- Bombadil is 0.9.0 from https://github.com/antithesishq/bombadil releases: take the build for the
  machine. `CHROME` picks the browser. In a container it may need `--no-sandbox` among the options.
- `bombadil.sh` runs with scrollbars shown (`chrome-scrollbars.sh`). Playwright hides them unless a test
  says otherwise, as `5-feedback` does.
- Only macOS has been tried. Fonts and scrollbar widths can differ on Linux, so compare a pixel
  failure with a Mac before calling it a fault of the app.

## Rules

`bombadil/reef.ts` holds the app's rules, `bombadil/kinds.ts` rules for kinds of fault: a click that shows
nothing, a Back that takes two steps, neighbours of unequal height, content that doesn't fit, light or
stray scrollbars, a composer out of its column, a dialog that moves. The other specs are one rule each,
for a short trace.

## State on 0734fbe

`baseline-9450fe0.txt` is the last complete run of `run.sh` (314 pass, 82 fail of 396).

Against d792406, before the fixes, `kinds` found by itself the white scrollbars, the silent Run now,
the uneven Slack and GitHub cards, and a Back that did not return in one step (that trace was not
followed to its screen). On 0734fbe, in 4 minutes:

- `windowNeverScrolls`, `windowScrollEnds`: the side panel slides in past the window's edge.
- `composerInColumn`: the composer is 5.5 or 11 px off the chat's column.
- `neighboursMatch`: Slack 107 px, GitHub 127 px.
- `dialogStaysPut`: New bot, Edit routine and Settings. Settings may be the rule's fault: a history step
  and a new window size came just before it. Check that first.
- `clickIsAnswered`, `backIsOneStep`, `contentFits`, `scrollbarsAreDark`: nothing.

## Known faults of the harness

- reefd sometimes starts the seeded queued job, which stops tests that expect it queued (JB-*, SP-13 to
  SP-19). Seen once, on d792406: 296 pass, 77 fail, 2 errors, with rows missing.
- `5-feedback` was written before artifacts opened in a dialog. Its two artifactBack tests look for a
  Back link, so they need Close and Escape instead.
- The seven cases in `4-regressions` fail until their bugs are fixed, on purpose.
