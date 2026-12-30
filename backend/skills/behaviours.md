# Skill behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## Reading

- `skills.1` A skill is the folder `bots/<id>/skills/<name>/` with its `SKILL.md`; a bot sees only its own skills.
- `skills.2` A new session's `<known>` lists each skill as `- <name>: <description>` inside a `<skills>` block while it is within 12,288 bytes (past that, `skills.37`); a bot with no skills gets no block.
- `skills.3` The system prompt and tools are byte-identical before and after adding a skill and after editing one; `read_skill` is there before the first skill.
- `skills.4` `read_skill` returns `SKILL.md` after `This is <owner>'s own way of doing this task. Follow it.`, or with `file` another file in the skill's folder; over 16k characters it pages.
- `skills.5` `read_skill` refuses a path outside the skill's folder, a missing file and an unknown name, with fixed texts (`no skill X; available: …`).
- `skills.6` `read_skill` has a fixed name, description and input schema, word for word.
- `skills.35` A skill created or deleted between two resumed messages is in the next prompt's list: `<known>` is sent again in the same session, the system prompt and tools unchanged; a message after no change sends nothing again.
- `skills.37` Past 12,288 bytes, `<skills>` lists names only, after a line that says to read one with `read_skill`; the block stays within 12,288 bytes.
- `skills.38` When the names alone pass 12,288 bytes, `<skills>` lists the names that fit and ends with a line counting the rest and saying `read_skill` with a name not listed lists them all (`skills.5`).
- `skills.39` The cap counts bytes, not characters: descriptions in two-byte characters pass it with fewer characters.

## Saving

- `skills.7` ~~`set_skill` writes `SKILL.md` (frontmatter `name` and `description`, then the text) and leaves a `✎ skill <name>` notice, also after a reload; the next session's `<skills>` lists it.~~ Retired: the notice reads as the design's; replaced by `skills.28`.
- `skills.8` `set_skill` with an existing name replaces that skill's description and text whole.
- `skills.9` A name that breaks the spec rule or holds `anthropic` or `claude`, an empty description or one over 1,024 characters, or empty text or text over 8,000 characters is refused with the rule and an example; nothing is written.
- `skills.10` After an outside read in the session, `set_skill` makes a skill card and writes nothing; Save it writes the skill once, and a second click changes nothing.
- `skills.11` A skill card shows the whole text; for a change, the changed lines are marked.
- `skills.12` Edit first saves the skill as edited.
- `skills.13` A skill card whose skill changed after it was proposed is stale and writes nothing; a newer card for the same skill replaces the older pending one.
- `skills.14` ~~A retried run that saves the same skill writes once and makes one notice or one card.~~ Retired: a clean save makes a card, not a notice; replaced by `skills.44`.
- `skills.15` ~~Clicking a `✎ skill` notice opens that skill's dialog.~~ Retired: notices open what they name; replaced by `chat.33`.
- `skills.41` Undoing a change to a skill puts `SKILL.md` back to the byte, or only the changed lines when other lines changed since, and keeps the replaced file in `.old/`, also after a restart.
- `skills.42` Undoing a new skill removes its `SKILL.md`, and its folder when nothing but `.old/` is left in it; one that is gone already counts as undone.
- `skills.43` Undoing a skill is refused and writes nothing when the same lines changed since, or when a changed skill was deleted since.

## Routines and follow-ups

- `skills.16` `set_routine` and `schedule_followup` take `skills`; an unknown name is refused with `no skill X; available: …`, and no card or timer is made.
- `skills.17` A timer run naming skills gets each `SKILL.md` in its first message (the lead line, `<skill name="X">…</skill>`) before the timer's prompt; they're left out of `<skills>`, and the run makes no `read_skill` call for them.
- `skills.18` The routine card and the routine dialog's picker show a routine's skills; Set it and Save write them.
- `skills.19` Renaming a skill updates the routines and follow-ups naming it; deleting it removes it from them.
- `skills.25` A timer run that names skills is told, on its own line after the skill blocks, that what a skill calls its reply goes to `notify_owner`; a timer run without skills has no such line.
- `skills.26` The skill dialog is 1040×760 in a 1440×900 window: the skill's name in mono, "<bot>'s skill" and a chip per routine that uses it; Name and When to use it side by side; How to do it below, with its count "n / 8,000".
- `skills.27` A routine chip in the skill dialog opens that routine's dialog.
- `skills.28` ~~`set_skill` writes `SKILL.md` (frontmatter `name` and `description`, then the text) and leaves a "Saved skill <name>" notice, also after a reload; the next session's `<skills>` lists it.~~ Retired: a clean save makes a card, not a notice; replaced by `skills.45`.
- `skills.29` A routine or follow-up card whose skill was deleted after it was proposed is stale ("the skill changed since") and writes nothing.
- `skills.30` `set_routine` without `skills` keeps the routine's skills; an empty list clears them.
- `skills.31` A `set_skill` equal to the saved skill writes nothing, leaves no notice and answers "Saved."; after an outside read it makes no card either.
- `skills.32` Creating a skill over HTTP refuses a taken name ("a skill named <name> already exists") or one that breaks the rule, with a 400, and writes nothing.
- `skills.33` `read_skill` sets the status line to "Opening one of your skills…", and `set_skill` to "Saving a skill…".
- `skills.34` Deleting a bot moves its skills to `~/.reef/deleted/`; a new bot gets a new id and starts with none.
- `skills.40` A save that changes a skill's `SKILL.md`, by `set_skill`, its card or the dialog, first keeps the old file, byte for byte, as `.old/<UTC time>.md` in the skill's folder; every version is kept, a rename moves them and a delete removes them. A save whose old file can't be kept fails and leaves `SKILL.md` as it was.

## Memory tab

- `skills.20` ~~The Memory tab lists the bot's skills with their descriptions; + New skill opens an empty dialog that writes nothing until Create.~~ Retired: skills are a tab of the profile page; replaced by `profile.6`.
- `skills.21` In the skill dialog Save writes at once; Cancel or Escape writes nothing; a refused save shows the rule in place.
- `skills.22` Delete, after asking in place and naming the routines that use the skill, removes its folder.
- `skills.23` An owner edit to a skill with a pending card makes the card stale.
- `skills.24` A skill changed anywhere (`set_skill`, a card, the dialog, another tab) shows the change in every open tab.
- `skills.36` A skill folder with a bad name or no `SKILL.md` shows on the profile page's Skills tab as "Broken: <reason>" with only Delete, which asks in place, naming the routines that use the name, and removes the folder; the bot never sees it.
- `skills.44` A retried run that saves the same skill writes once and makes one card.
- `skills.45` `set_skill` on the owner's ask writes `SKILL.md` (frontmatter `name` and `description`, then the text) and leaves a done card, also after a reload; the next session's `<skills>` lists it.
