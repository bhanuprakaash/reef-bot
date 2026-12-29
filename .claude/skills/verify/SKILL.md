---
name: verify
description: Use a change by hand in the running Reef app with the real model, talking to the bot as a user does. Use it once a change to the app, a bot or a prompt works, before its PR opens or is called ready to merge.
---

# Verify a change by hand

Tests and evals don't count as this. Run it once per finished change, not at every commit, and again
if the code it checked changes. A change nobody can see in the app (docs, tests, CI) needs no hand
check: say so in the PR and stop.

## 1. Plan the chat

Write down what the owner should see when the change works, and what they would see without it. Then
write the messages. A user says what they want in everyday words. They don't know Reef's files,
tools, ids or rules, so never name them, and never hint at the behaviour you hope to see.

- Wrong: "Update people.md and set Priya's Slack id to U_LENA."
- Right: "Catch up on #design. Priya has a new Slack account, so use that one from now on."

Plan one try at breaking it too: other words, a second request at once, a change of mind.

## 2. Use the app

```bash
V=.claude/skills/verify/scripts
$V/app start                              # builds this branch and opens it; about a minute the first time
node $V/chat.mjs say "anything new in eng?"   # sends it, waits for the reply
node $V/chat.mjs click "Send"             # presses the newest button or link of that name
node $V/chat.mjs click "Send" "Priya"     # the same, on the newest card with that text
node $V/chat.mjs wait                     # until running jobs end and the bot has said so
node $V/chat.mjs look                     # the whole page now
$V/app stop
```

Each `chat.mjs` call prints what is new in the chat and saves a picture: open the picture, the text alone
can hide a broken screen. The app has one bot, Catch-up, on Sonnet, with a stand-in Slack (#eng,
#releases, #random; Priya Shah, Ravi Menon, Lena Ortiz, Sam Lee, Sam Kumar) and GitHub, and a
repo, payments-api. Nothing reaches a real person, `~/.reef` or a real repo. In a cloud session
`claude` is already signed in; on a Mac set `CLAUDE_CODE_OAUTH_TOKEN` first (`claude setup-token`).

Check what really happened, not only what the bot says. While the app runs, `.dev/verify/slack.txt`
is every call Slack got, and the `home` that `app start` printed holds `reef.db`, `memory/` and `logs/`.

## 3. Report

If the bot does the right thing only after a hint, the check failed: report that, and don't reword
the message until it passes. In the PR's Proof section, and to the owner, give:

- every message you sent, copied from `.dev/verify/said.txt`, and what came of each
- what you saw in the app, Slack or the database that proves it, with a picture for the owner
- what went wrong or looked odd, even when it isn't yours
- what you didn't try
