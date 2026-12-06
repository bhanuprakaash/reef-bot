# Slack behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `slack.1` A bot with Slack turned on reads channels and threads through the connector; a bot without it has no Slack tools.
- `slack.2` Slack's own write tools are hidden; a tool outside the allowed reads and our servers is denied.
- `slack.3` Each Slack read shows its status sentence, with the channel's name once a result has named it ("Checking #eng…"), else "a channel".
- `slack.4` A long channel reads to the end through the connector's cursor pages.
- `slack.5` A connector whose sign-in expired gives the "sign in again in Claude Code (/mcp)" line.
- `slack.6` Turning a connection on or off for a bot starts a new session on its next run.
- `slack.7` After a session reads Slack, `set_persona` during setup becomes a card, also in a later resumed run.
- `slack.8` A new bot has no connections; Profile turns Slack on and off.
- `slack.9` ~~First run, after the name, offers to connect Slack and makes a catch-up bot from the template, which replaces the seeded bot.~~ Retired: the Connect Slack step is gone; replaced by `firstrun.1` and `firstrun.4`.
- `slack.10` A run learns the workspace's link base from a Slack result that carries a link and lists it in `<known>`; before that `<known>` says to give channel and time.
