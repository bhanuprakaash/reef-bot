# Web behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `web.1` A bot with Web on has WebSearch in its chat, routine and follow-up runs; a bot without it has none; WebFetch is never in a bot's run.
- `web.2` Turning Web on or off starts a new session on the next run.
- `web.3` After a session's WebSearch, `set_persona` and `me.md` changes are cards.
- `web.4` Each search shows `Searching the web for "x"…`.
