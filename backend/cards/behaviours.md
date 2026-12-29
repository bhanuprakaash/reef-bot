# Card behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

- `cards.1` A Slack send the bot proposes becomes a card in the chat that names who it goes to by the bot's label and the id; nothing reaches Slack, and the run's reply lands as usual.
- `cards.2` Send it posts the card's text to its channel or thread once; a second click changes nothing.
- `cards.3` Edit first sends the edited text, and the card shows "Edited and sent". The text is 14 px, and it keeps its size and font while it is edited.
- `cards.4` Discard sends nothing, and the card shows it was discarded.
- `cards.5` reefd killed between answered and done: after the restart the card shows "May have been sent — check Slack" and is never sent.
- `cards.6` A newer send to the same channel and thread marks the older pending card replaced; one to another thread leaves it pending.
- `cards.7` A card from a saved draft that changed or is gone before the click is stale and sends nothing; a sent or discarded card's draft is removed, and a failed one's is kept.
- `cards.8` A retried run that proposes the same send finds the existing card and is told its state; no second card.
- `cards.9` An ended card's outcome reaches the bot as an `[Update: …]` line with the next owner message, and starts no run by itself, except the setup persona's Set (`setup.33`); a run that fails gives the line back to the next run.
- `cards.10` ~~A new session's first message lists the pending cards in `<cards>`.~~ Retired: replaced by `cards.38`.
- `cards.11` A card answered in one tab shows its outcome in every open tab.
- `cards.12` `remember` or `edit_memory` on `me.md` makes a memory card and writes nothing; Approve writes it.
- `cards.13` The same `me.md` change while one is pending, or after it was discarded, is refused ("already waiting for <owner>'s answer" or "already declined this change to me.md; don't propose it again").
- `cards.14` A memory card whose old text no longer matches at the click is stale and writes nothing.
- `cards.15` After setup, `set_persona` makes a persona card; Set replaces the persona, and the next run starts a new session.
- `cards.16` The send run may call only Slack's send, once, with the card's text; any other call is denied.
- `cards.17` A send without `to` is refused and makes no card.
- `cards.18` ~~An ended card shows one outcome line in place of its buttons: "Sent to <name> · HH:MM", "Edited and sent · HH:MM", "Saved to me.md", "Job and voice set", "Routine set: <name> · <schedule>", "Follow-up set: <when>", "Routine removed: <name>", "Saved skill <name>", "Discarded", "Replaced by a newer card", "Stale — redraft?", "May have been sent — check Slack" or "Not done — <why>".~~ Retired: the whole card becomes its line; replaced by `cards.19`.
- `cards.19` An ended card shrinks to one line, an icon and its outcome, in green (done), grey (closed), amber (needs a look) or red (not done): "Sent to <name> · HH:MM", "Edited and sent · HH:MM", "Saved to me.md", "Job and voice set", "Routine set: <name> · <schedule>", "Follow-up set: <when>", "Routine removed: <name>", "Saved skill <name>", "Discarded", "Replaced by a newer card", "Stale — redraft?", "May have been sent — check Slack" or "Not done — <why>". A stale card's Redraft sends "Redraft it." as the owner's message.
- `cards.20` A persona card shows the new persona with what it adds to the current one highlighted.
- `cards.21` Pending `me.md` cards after the same message show as one card: "1 of N", Back and Next step through the changes, and Approve, Edit and Discard act on the change on screen. A single `me.md` card looks as it did before.
- `cards.22` Answering the change on screen ends that card alone: it shows its own outcome line, and the stacked card shows the next change with the count one lower.
- `cards.23` Approve all applies the stacked changes in order; each shows its own outcome: "Saved to me.md", or "Stale — redraft?" or "Not done — <why>" for one that went stale or failed, without stopping the rest. While it works, the buttons of the change on screen are disabled, also those of the last change once it shows alone and its answer is still on its way.
- `cards.24` Discard all discards every stacked change, each showing "Discarded".
- `cards.25` Pending `me.md` cards after different messages stack apart, one stack for each message, also while their messages are not loaded.
- `cards.26` ~~A held card's result names what the session read, in this order: Slack, GitHub, a research job's report, a file a job made, a web search ("this run has read Slack and searched the web"); a source read in an earlier run of the session counts.~~ Retired: the result is JSON; replaced by `cards.44`.
- `cards.27` Every ended card's line ("Saved to me.md", "Discarded" and the rest of `cards.19`) sits centred in the chat column.
- `cards.28` A pending card stays in the chat after its message leaves the last 40, and can still be answered; once answered it stays, with its outcome.
- `cards.29` A newer `set_persona` replaces the older pending persona card; an equal one is refused ("This persona is already waiting for <owner>'s answer.").
- `cards.30` A persona the owner discarded is refused ("<owner> already declined this persona; don't propose it again."); a pending persona card is stale once the persona changed, and sets nothing.
- `cards.31` Deleting a bot stops its Send in progress before the bot is gone: no engine or claude of the Send is left.
- `cards.32` A Send whose engine never answers ends at its limit (2 minutes to the engine's first message, then 10 minutes): the card fails with nothing sent, and the Send is not run again.
- `cards.33` A delete that fails after it stopped a Send in progress leaves the card failed, as the Send ended, not answered; the bot works again and Slack was sent nothing.
- `cards.34` When the last answer of an Approve all fails, "Couldn't do that" and the request's sentence show under that change's card, and its buttons work again.
- `cards.35` A code job card clicked after the bot's Coding is turned off fails "Not done — Coding is off for this bot" and starts no job.
- `cards.36` A research job card clicked after the bot's Web is turned off fails "Not done — Web is off for this bot" and starts no job.
- `cards.37` A send card clicked after Slack is turned off for its bot fails "Not done — Slack is off for this bot" and sends nothing.
- `cards.38` A new session's first message lists the pending cards in `<cards>`: those from the last 14 days, at most the 20 newest, in at most 4 KB, and one line counting the pending cards left out.
- `cards.43` A held card's result is `{"status":"pending_approval","action":"<card kind>","visible_to_owner":true}`, the same for a send, a me.md change, a persona, a routine (also its removal), a follow-up, a skill and a job; a card already waiting, one declined and one already proposed keep their sentences.
- `cards.44` A held result of a card that waits only for what the session read adds `"read": [...]` naming it, in this order: slack, github, research, artifact, web; a source read in an earlier run of the session counts.
- `cards.45` A card shows under the reply of the run that made it, not above it; while that run works it shows under the owner's message, and a card being edited when the reply arrives stays open with its text.
- `cards.46` While a card's answer is on its way its other buttons stay in place, disabled, so the row doesn't change under the pointer.
- `cards.47` After setup too, a persona or `me.md` change the bot proposes is refused, with a reason it can act on and no card, when it has a he or she word (those of `setup.25`) that is in neither the owner's last 20 exchanges, this run's message nor the text it replaces.
- `cards.48` After an outside read, a `follow_up` to a code job is a job card that runs nothing; one click, however many, runs it once.
- `cards.49` After an outside read, `remember` or `edit_memory` on `people.md`, under any spelling of its name, makes a memory card for `people.md` and writes nothing until Approve; with nothing read from outside it is written at once.
