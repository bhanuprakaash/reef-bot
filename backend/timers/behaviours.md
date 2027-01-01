# Timer behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## Routines firing

- `timers.1` A routine fires at its slot in its bot's time zone: `daily HH:MM` every day, `weekdays HH:MM` Monday to Friday, `every Nm` every N minutes.
- `timers.2` A slot fires once: a slot that comes due again, or a reefd restart, makes no second run; a run killed mid-way is retried and posts one brief.
- `timers.3` Ready owner messages are claimed together, with card outcomes, never with a fire; fires go one at a time, oldest first, beside any chat run. `runs.kind` records which.
- `timers.4` A timer run starts a new session with the 5-minute cache and is never resumed; the next chat message resumes the chat's own session.
- `timers.5` A routine run never ends the chat's session: idle rollover counts chat runs only.
- `timers.6` A paused routine doesn't fire; unpaused, it fires at its next slot after now, with no catch-up.
- `timers.7` A routine run gets its bot's connections and no others.
- `timers.34` A timer run works unseen: the chat shows no dots, status or Stop for it, and the bot list doesn't show the bot running.
- `timers.36` An owner message gets its reply while a timer run of the same bot is in progress; the brief the timer run writes sits after that message and its reply.
- `timers.37` A timer run that hit the time limit doesn't hold up the bot's next due routine: it runs after the limit ends the first, and the failed fire is not retried.
- `timers.32` A brief sits in the chat after everything that existed when its run committed: owner messages sent after its fire was queued, and their replies, come first. Briefs written with no event between them keep the order they were written. A reply sorts by its message, so a reply that lands after a brief written during its chat run sits above that brief.
- `timers.33` A new time zone for a bot moves its unpaused `daily` and `weekdays` routines to their next slot in that zone; `every Nm` routines, paused routines and follow-ups keep theirs. An Undo puts a `daily`, `weekdays` or weekly routine on its next slot in the bot's zone now, and an `every Nm` one back on a slot still ahead.
- `timers.72` Every weekly slot has a next one, also in the week a clock change skips its time at midnight (Havana, Santiago, the Azores).
- `timers.73` Random mixes of time passing, restarts, rate limits, pauses, edits, Run now, zone changes and deletes lose and double no fire or brief, and leave each timer at its next slot.
- `timers.74` A routine that gives up slot after slot with no internet says so once, until a run of any bot reaches Claude; a Run now is always answered, also when the next slot took its place. Each slot still shows as failed in the side panel.

## Mac asleep

- `timers.8` No backfill: a routine that missed several slots fires once, for the latest one.
- `timers.9` ~~A routine fired more than 5 minutes after its slot shows "Late: due HH:MM, your Mac was asleep." at the top of its brief, when it tells something; the run's prompt has no late line.~~ Retired: the line says when it ran; replaced by `timers.41`.
- `timers.10` A routine more than half its interval late is skipped to its next slot, with no run.
- `timers.11` A follow-up missed while the Mac slept always fires, however late.
- `timers.12` While reefd runs it checks every bot's timers every 10 s, by wall-clock time, also while a timer run of the bot works or waits for an engine slot, so a clock jump fires what is due, and a fire that waits (a rate limit) is claimed within 10 s of its wait passing, also after the Mac slept.

## Follow-ups

- `timers.13` `schedule_followup`, `list_timers` and `cancel_followup` have fixed names, descriptions and result texts, word for word, except where they say routines are the owner's alone: `list_timers`' "(read-only)", `cancel_followup`'s "Routines are the owner's settings; you can't change or cancel them" and its refusal now point to `set_routine`.
- `timers.14` A follow-up fires once at its time, then is done.
- `timers.15` A retried run that sets a follow-up of the same name, at any time or wording, finds the existing one; no second follow-up.
- `timers.16` After an outside read, `schedule_followup` makes a follow-up card and schedules nothing until the owner sets it. A card the owner discarded or left waiting blocks an equal one only in the run that proposed it; a later run's follow-up of the same name gets its own card.
- `timers.17` A new session's first message lists active follow-ups in `<timers>`, after `<cards>`, and the routine names too.
- `timers.18` `cancel_followup` on a routine is refused and points to `set_routine`.

## Routines from chat

- `timers.19` ~~`set_routine` makes a routine card and writes nothing; the card shows a new routine, old → new, paused, removed or renamed.~~ Retired: the owner's own ask applies at once; replaced by `timers.67` and `cards.65`.
- `timers.20` Set it writes the routine once, in the transaction that ends the card; a second click changes nothing.
- `timers.21` Edit first writes the routine as edited.
- `timers.22` An owner edit in Work to a routine with a pending card makes the card stale; Set it then writes nothing.
- `timers.23` A retried run that proposes the same change finds the existing card; no second card.
- `timers.24` A newer `set_routine` for the same routine replaces its older pending card.
- `timers.35` `set_routine` with a routine's id from `<timers>` (`r3`) as its name means that routine: the card changes it under its own name, and Set it leaves one routine, not a new one named `r3`.
- `timers.38` A weekly schedule (`mondays HH:MM` … `sundays HH:MM`) runs once a week on that day at that wall time in the bot's zone, DST included; its slot is a week, so a run more than half of it late is skipped; a new zone moves it to its next slot; `set_routine` takes it and Set it writes it.

## Work tab

- `timers.25` ~~Work › Routines lists each routine with its schedule, next run and a pause switch.~~ Retired: routines are rows in the side panel, paused in the routine dialog; replaced by `panel.4` and `timers.39`.
- `timers.26` + New routine opens the routine dialog empty (Weekdays 9:00, the bot's time zone) and writes nothing until Create.
- `timers.27` A routine edits in a dialog over the routine list, its time picked, not typed: Save writes the edits at once; Cancel or Escape writes nothing; a refused save (a blank name) is shown and saves nothing.
- `timers.28` Run now starts one run of the routine at once and leaves its next slot unchanged.
- `timers.29` Delete, after asking in place, removes the routine; it never fires again.
- `timers.30` ~~Work › Follow-ups lists each active follow-up with when it fires; Cancel cancels it.~~ Retired: follow-ups are in the side panel's Up next; replaced by `panel.5`.
- `timers.31` A routine changed anywhere (card, Work, another tab) shows the change in every open tab.
- `timers.39` The routine dialog's Active switch is the routine's pause: off and Save pauses it (its side panel row says "Paused"), on and Save resumes it.
- `timers.40` The routine dialog picks When as an hour with ‹ › and :00, :15, :30 or :45, and Repeat as Daily, Weekdays, Weekly (with its day) or Every (15m, 30m, 1h, 2h, 4h); a "Runs … · next …" line says what Save will set.
- `timers.41` A routine fired more than 5 minutes after its slot shows "Late: ran at HH:MM, due at HH:MM; Reef wasn't running or the Mac was asleep" (run start, then slot, in the bot's zone) at the top of its brief; a slot on another day than the run start shows "due on Dec 30 at HH:MM". A run that also waited after the fire adds that wait (`briefs.28`).
- `timers.42` Stop on a chat run ends that run only: a timer run of the same bot keeps working and commits.
- `timers.43` A chat run and a timer run of one bot, both cut off by one `reefd` crash, each run again once on the next start.
- `timers.44` A `set_routine` with a bad schedule, a blank name, or a remove or rename of a routine that doesn't exist makes no card and answers why.
- `timers.45` The routine dialog's Save sends only the fields the owner changed, so an edit made elsewhere while it was open stays.
- `timers.46` In a 700 px high window the routine dialog's fields scroll, and Save, Cancel and Delete stay in view.
- `timers.47` A slot that comes due while the routine's last fire still waits unclaimed makes no second fire; the next slot moves on. `timers.71` and `timers.75` say when it takes the place of that fire instead.
- `timers.48` Pausing or deleting a routine drops a fire it has waiting, also one put back to wait after its first try made a card.
- `timers.49` A routine whose skill is gone or broken runs without it: its run starts with the notice "<routine> uses <skill>, which is gone or broken", which the chat shows as a notice too, and the routine keeps the name, so restoring the folder fixes it.
- `timers.50` While routine A's run is held running, routine B that falls due gets its timer event within 15 s of its slot.
- `timers.51` Deleting a bot while its timers come due leaves reefd running, and other bots' timers still fire.
- `timers.52` A routine's or follow-up's fire that a crash or quit cut off 3 times, with no wait for the internet between, leaves "Couldn't run: interrupted" in the chat, once; a tidy cut off 3 times leaves nothing.
- `timers.53` A routine edited while its fire waits unclaimed runs the edited prompt and skills.
- `timers.54` Each routine's last outcome (`told`, `quiet`, `skipped`, `failed` or `waiting`) and its time are stored where it happens and listed with the routine by the API: `waiting` when a rate limit puts its fire back, `skipped` when its slot is too late to run.
- `timers.55` A routine paused or deleted while its fire runs: a failure, rate limit, server error, lack of internet or restart that ends that run doesn't put the fire back and gives the routine no outcome; a Run now fire of a paused routine is put back.
- `timers.56` A follow-up card clicked after its time fails "Not done — its time has passed" and stores no follow-up.
- `timers.57` A routine is `running` from Run now or its slot until that run ends, and not while a rate limit, a Claude server error or no internet holds its fire back; `retry_at` then says when it runs again. A routine that gets a deleted one's id is not running for that one's run.
- `timers.58` After Run now the dialog says the routine is running and how it ended (told, nothing to tell, failed or waiting for the limit), and the side panel's row says Running meanwhile.
- `timers.59` In the routine dialog a minute or an interval that is not one of the choices (18:07, every 45 min) leaves them all off; picking one sets it.
- `timers.60` The routine dialog keeps its size and place when it says why it couldn't save or how a run went.
- `timers.61` A routine given a name another of the bot's routines has is refused, saying to choose another name.
- `timers.62` While a routine waits to run again after a Claude server error or for the internet, its dialog says when it tries again, not that it is running.
- `timers.63` Reading a bot's timers, as every chat read does, doesn't slow down with its past runs: events are looked up by run.
- `timers.64` While a Claude rate limit holds routines back, Run now on another one says when it tries again, not that it is running; a run already going still shows as running.
- `timers.77` A Claude rate limit holds back the timer runs of the bots on the model that hit it, and no others. They run as soon as Claude answers a run of any bot on that model that started after the limit, also after a restart, and a bot's own run once it moves to another model; else they wait for the reset.
- `timers.65` A `set_routine` that replaces an existing routine's instructions makes no card when its run was not shown that routine's: it is answered once with them as they are, so what the owner didn't ask to change stays word for word. After that answer, or `list_timers`, new instructions make a card.
- `timers.66` A follow-up the bot cancels with `cancel_followup` leaves the notice "Cancelled follow-up: <name>" in the chat, which opens nothing; a call that cancels none (it already ran, an unknown id, a routine) leaves no notice.
- `timers.67` After an outside read, or in a run with no owner's message, `set_routine` makes a routine card and writes nothing; the card shows a new routine, old → new, paused, removed or renamed.
- `timers.68` `cancel_followup`, or Cancel in the side panel, cancels a follow-up until its run ends: one that waits (behind another timer run, a rate limit, a server error or no internet) never runs, and one that runs posts nothing and is not put back. After that it answers that it already ran, and the API refuses to cancel it (409).
- `timers.69` A follow-up that is due stays listed until its run ends, in `list_timers` and `<timers>` as "due, waiting its turn"; its own run isn't told of it and can't cancel it.
- `timers.70` A follow-up that can't reach the internet, or loses it as the Mac sleeps, waits and runs once it can, however long that takes, using none of its tries or server-error waits; a server error or a dropped connection still uses them.
- `timers.71` A routine that can't reach the internet waits the same way, saying nothing of a limit, until it is more than half its interval past its slot or Run now, even across a quit; then it says "Couldn't run: there was no internet; it runs again at its next time." A next slot that comes due while it still waits takes its place.
- `timers.75` A routine's run cut off after its next slot came due (by a sleep, a limit, a server error, no internet or a quit) is not run again: the new slot's run takes its place, so one brief posts. A slot that comes due while Reef is quit takes the place of the run the quit cut off, and of one still queued then. `timers.52` still holds for a third cut-off. A Run now cut off while the next slot waits goes again beside it.
- `timers.76` A time the app shows for a follow-up or a routine, on its card, in the line a card leaves, in Up next and as a routine's next run in its dialog, has its date ("Thu, Jan 21 18:30") when it is 6 days off or more; a nearer one has the weekday alone, and one of today says "today".
