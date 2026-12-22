# Checks of the UI against its design

The real reefd and web app, a scripted model and a fake Slack on a fixed port, from a fresh home. No
real account, data folder or network service is used.

## Run

Needs Go, bun, Node, the repo's own `make` prerequisites and a `claude` CLI on PATH (CI pins
`@anthropic-ai/claude-code@2.1.345`; the tests point it at a fake API, so no sign-in).

    e2e/verify/serve.sh start full     # http://127.0.0.1:7801/?token=reef-verify; stop, restart, firstrun
    e2e/verify/run.sh                  # 1-parity, 2-flows, 4-regressions, 3-firstrun
    cd e2e/verify && ../node_modules/.bin/playwright test -c playwright.config.ts 5-feedback 6-switching 7-by-eye
    BOMBADIL=<executable> e2e/verify/bombadil.sh kinds --time-limit 4m > kinds.log
    python3 e2e/verify/tools/violations.py kinds.log
    cd e2e/verify && node tools/layout.cjs   # needs a running server; screenshots and layout.json

- `VERIFY_PORT` picks the port and `VERIFY_ORIGIN=http://127.0.0.1:<port>` points the Playwright checks at
  it. `VERIFY_OUT` is where rows and screenshots go. `run.sh` runs only the first four files.
- Bombadil is 0.9.0 from https://github.com/antithesishq/bombadil releases: take the build for the
  machine. `CHROME` picks the browser. In a container it may need `--no-sandbox` among the options.
- `bombadil.sh` runs with scrollbars shown (`chrome-scrollbars.sh`). Playwright hides them unless a test
  says otherwise, as `5-feedback` does.
- On Linux it runs too (needs `rsync`). `CHROME=/usr/bin/google-chrome` names an installed browser for all of
  it, and Bombadil's Linux build is in the npm package `@antithesishq/bombadil@0.9.0`. On 81107b1 every row
  had the result it had on macOS, but for three the app changed on purpose.
- To go faster, start servers on several `VERIFY_PORT`s, one after another, then run files side by side.

## Rules

`bombadil/reef.ts` holds the app's rules, `bombadil/kinds.ts` rules for kinds of fault: a click that shows
nothing, a Back that takes two steps, neighbours of unequal height, content that doesn't fit, light or
stray scrollbars, a composer out of its column, a dialog that moves. The other specs are one rule each,
for a short trace.

## State on 81107b1

`baseline-81107b1.txt` is the last complete run of the four files. Fixed since 0734fbe: the window's
scrollbars while the side panel slides in, the uneven Slack and GitHub, and New bot and Edit routine moving.
`6-switching` finds nothing that moves when bots are switched with the side panel open. Still failing:

- `composerInColumn`: with scrollbars that take space, the composer is 10 px off the chat's column.
- `dialogStaysPut`: New routine jumps up 15 px when Create with an empty field shows its error.
- `7-by-eye`: five things seen by looking at every screen, each named in its test.
- `staysAtEnd`: opening the side panel or narrowing the window leaves the newest message out of view.

## Known faults of the harness

- The seven cases in `4-regressions` fail until their bugs are fixed, on purpose.
