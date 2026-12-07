# Connections behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

## Slack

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

## GitHub

- `github.1` Connect GitHub shows the device code; once approved, the card says "Signed in as @login" and the token is in the keychain under an entry named for the home.
- `github.2` Sign out deletes the token; the bots keep their switch.
- `github.3` A bot with GitHub on gets GitHub's read-only server with only its groups' tools, always loaded; a bot without it has no GitHub tools.
- `github.4` A GitHub tool outside the bot's groups is denied.
- `github.5` Turning GitHub or one of its groups on or off starts a new session on the next run.
- `github.6` A token with under an hour left is refreshed before the run; a rejected token or refresh runs without GitHub and the reply gets the sign-in line.
- `github.7` After a session reads GitHub, `set_persona` and `me.md` changes are cards, as after a Slack read.
- `github.8` Each GitHub read shows its status sentence.
- `github.9` `<known>` lists the GitHub groups that are off for the bot.
- `github.10` Profile's GitHub card shows the four group switches, all on for a bot that just turned GitHub on.

## Gmail

- `gmail.1` Connect Gmail opens Google's sign-in in the browser; once it comes back to this Mac, the card says "Signed in as <email>" and when the sign-in expires, and the token is in the keychain under an entry named for the home. A callback with the wrong state is refused and leaves the sign-in open; a refusal, or a token without Gmail's scope, ends it and the card says why.
- `gmail.2` Sign out deletes the token; the bots keep their switch.
- `gmail.3` With no Google client in the build, the Gmail card says Gmail isn't set up in this build and offers no Connect.
- `gmail.4` A bot with Gmail on gets Google's Gmail server with only the read tools, always loaded, in chat, routine and follow-up runs; a bot without it has no Gmail tools; a Send run never has them.
- `gmail.5` Google's tools outside the read list are hidden from the model, and any other Gmail tool is denied.
- `gmail.6` A token about to expire is refreshed before the run; a rejected refresh runs without Gmail and a chat reply gets the sign-in line.
- `gmail.7` After a session reads Gmail, `set_persona` and `me.md` changes are cards, as after a Slack read.
- `gmail.8` Each Gmail read shows its status sentence.
- `gmail.9` A routine of a bot with Gmail on has a Gmail line in `<bookmarks>`, and a clean Gmail read moves its Gmail bookmark.
- `gmail.10` A Gmail read that failed keeps the bookmark and the brief gets the failed-read line for Gmail; a thread that isn't there is an answer, not a failed read.
- `gmail.11` A brief's item from an email is kept in the ledger with a `gmail:` id and listed in the next run's `<ledger>`.
- `gmail.12` Profile's Gmail card turns Gmail on and off for a bot and says when the sign-in expires.
- `gmail.13` A Gmail search whose result offers a next page the run never follows is a half read: the bookmark stays and the brief says Gmail had more.
