# Web behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

- `web.1` A bot with Web on has WebSearch in its chat, routine and follow-up runs; a bot without it has none; WebFetch is never in a bot's run.
- `web.2` Turning Web on or off starts a new session on the next run.
- `web.3` After a session's WebSearch, `set_persona` and `me.md` changes are cards.
- `web.4` Each search shows `Searching the web for "x"…`.
- `web.5` `start` with kind research needs no repo and is refused for a bot with Web off; after an outside read it, and a `follow_up` to a research job, is a card.
- `web.6` A research job has only WebSearch and WebFetch, no settings files and no MCP servers, in its own empty folder that is gone when it ends.
- `web.7` A research job with no limits in its brief stops at 15 minutes or the research cost limit in Settings ($1 at first).
- `web.8` A research job's first message asks for the report headings; its report comes back as the job-end reply, and follow_up continues its session.
- `web.9` Reading a research job with `jobs` (its report or its log) sets the outside-read flag; a failed call sets nothing.
- `web.10` Now shows a research job's current search or page.
- `web.11` `<known>` says that Web is off, that no routine or follow-up that needs the web is to be set, and that the owner turns it on in the bot's Profile, for a bot with a persona and Web off; not for one with Web on, nor in setup, where `<capabilities>` says it.
