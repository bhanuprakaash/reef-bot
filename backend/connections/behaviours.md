# Connections behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## Slack

- `slack.1` A bot with Slack turned on reads channels and threads through the connector; a bot without it has no Slack tools.
- `slack.2` Slack's own write tools are hidden; a tool outside the allowed reads and our servers is denied.
- `slack.3` Each Slack read shows its status sentence, with the channel's name once a result has named it ("Checking #eng…"), else "a channel".
- `slack.4` A long channel reads to the end through the connector's cursor pages.
- `slack.5` A run without a Slack sign-in is told so in `<known>` and adds no line to the reply. A sign-in that worked and is lost gives the next reply the "sign in again in Claude Code (/mcp)" line, once. A run checks a signed-out Slack again first, so the one after the owner signs in has it.
- `slack.6` Turning a connection on or off for a bot starts a new session on its next run.
- `slack.7` After a session reads Slack, `set_persona` during setup becomes a card, also in a later resumed run.
- `slack.8` A new bot has no connections; Profile turns Slack on and off.
- `slack.9` ~~First run, after the name, offers to connect Slack and makes a catch-up bot from the template, which replaces the seeded bot.~~ Retired: the Connect Slack step is gone; replaced by `firstrun.1` and `firstrun.4`.
- `slack.10` A run learns the workspace's link base from a Slack result that carries a link and lists it in `<known>`; before that `<known>` says to give channel and time.
- `slack.11` A chat run whose Slack failed at start-up gets "Couldn't reach Slack" in its reply and a reefd.log entry, and the next run starts a new session.
- `slack.12` With Slack on but not set up in Claude Code, a chat run is told so in `<known>` and leaves a reefd.log entry; a bot in setup, which has no such block, gets the "Not set up in Claude Code" line.
- `slack.13` A chat run with Slack and GitHub on has none of their tools in the request, only named in the deferred list; ToolSearch and all of Reef's tools are in it.
- `slack.14` The send run has Slack's send loaded in its request, and no ToolSearch.
- `slack.16` A Slack tool on neither list has no schema in the request, and a call to it is denied at the gate.

## GitHub

- `github.1` Connect GitHub shows the device code; once approved, the row says "Signed in as @login", with Sign in again and Sign out in its menu, and the token is in the keychain under an entry named for the home.
- `github.2` Sign out deletes the token; the bots keep their switch.
- `github.3` ~~A bot with GitHub on gets GitHub's read-only server with only its groups' tools, always loaded; a bot without it has no GitHub tools.~~ Retired: GitHub's tools are deferred behind ToolSearch; replaced by `github.17`.
- `github.4` A GitHub tool outside the bot's groups is denied.
- `github.5` Turning GitHub or one of its groups on or off starts a new session on the next run.
- `github.6` A token with under an hour left is refreshed before the run; a rejected token or refresh runs without GitHub and the reply gets the sign-in line, once. When a routine's run lost it, the next chat reply gets the line; when the owner signed out, none does.
- `github.7` After a session reads GitHub, `set_persona` and `me.md` changes are cards, as after a Slack read.
- `github.8` Each GitHub read shows its status sentence.
- `github.9` `<known>` lists each GitHub group that is off for the bot (`bots.43`).
- `github.10` Profile's GitHub row says how much the bot may use ("Full access", "3 of 4"), and its menu turns Code, Pull requests, Issues and CI on or off, all on for a bot that just turned GitHub on.
- `github.11` With CI off, `pull_request_read`'s check runs and status are denied with "CI is off for this bot."; the rest of the pull request still reads.
- `github.12` Stop during a token refresh keeps the sign-in: the next run gets the refreshed token, not the sign-in line.
- `github.13` reefd quitting during a token refresh keeps the sign-in: after the restart the next run gets the refreshed token.
- `github.14` Sign out during a token refresh answers at once and stays signed out once the refresh ends.
- `github.15` With a refresh held, a bot without GitHub runs at once and Settings › Connections answers at once; bots with GitHub share one refresh request and wait at most 10 s.
- `github.16` A run whose token another bot's refresh replaced gets no sign-in line, and the sign-in stays.
- `github.17` A bot with GitHub on gets GitHub's read-only server with only its groups' tools, deferred behind ToolSearch; a bot without it has no GitHub tools.
- `github.18` fakegithub serves github-mcp-server v2.3.0's description and inputSchema for each of its tools.
- `github.19` A chat run loads a GitHub tool with ToolSearch, the call is allowed, and the GitHub call then runs.
