# Memory behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

- `memory.1` `remember` adds one line dated in the bot's zone, each run of whitespace in it, line breaks too, made one space; the same line again adds nothing.
- `memory.2` `edit_memory` replaces exact text as given (`$&` is not a pattern); text matching 0 or 2+ times writes nothing and says so.
- `memory.3` `read_memory` with a query returns the first line and only matching lines.
- `memory.4` A file over 16k characters reads to the end in pages cut on line ends.
- `memory.5` `read_memory` refuses a path outside the memory folders.
- `memory.6` `save_progress`, `read_progress`, `drop_progress` round-trip; a new session's `<known>` lists each item's first line.
- `memory.7` Two bots writing `people.md` at once: both lines land.
- `memory.8` `me.md` and `people.md` are the same files for every bot; memory survives a restart.
- `memory.9` Each save shows as a notice in the chat, also after a reload.
- `memory.10` Deleting a bot moves its memory folder to `~/.reef/deleted/`; shared memory stays; a new bot gets a new id and starts empty.
- `memory.11` A bot deleted three times in one second keeps all three memory folders in `~/.reef/deleted/`.
- `memory.12` A tool that fails tells the model the file's name, never a path on this Mac.
- `memory.13` A file name's `.md` suffix is lowercase whatever the model wrote.
- `memory.14` A notice shows after the message its run answered, also when that message ran behind a newer one.
- `memory.27` A line that starts with today's date (then `:`, `|` or a space) is saved with one date; another date stays.
- `memory.28` The snapshot lists every memory file the bot keeps for itself (`loops.md`, `done.md`, its other files by name, progress items, `done/` archives) with what each holds and its line count; `GET /api/bots/{bot}/memory?file=` reads one, and any other name (`me.md`, `people.md`, a path outside, a missing file) is a 400.
- `memory.38` A save, an edit or a `me.md` card whose new text holds a password or key is refused: nothing is written, no card is made, and the refusal doesn't repeat it.
- `memory.41` The bot's skills, follow-ups, routines, personas and artifacts refuse a password or key, as memory does: nothing is written and no card is made. One the text already held passes, and the owner's own edits are not checked.
- `memory.44` A Zoom link with its passcode in it (`?pwd=`) is saved, in memory and in what `memory.41` lists; a password beside it, or in another site's link, is refused.
- `memory.46` `search_chat` gives the bot's own exchanges that hold the query's words, in any case (one of up to 3 letters as a word of its own or with an s, not inside another): those with more of them first, then the newest, at most 10, each with its date and time in the bot's zone and each side cut at 1,500 characters, around the first match when the start has none. No other bot's chat is searched, and a search writes nothing and shows no notice.
- `memory.47` When an exchange `search_chat` returns is of a run that read from outside, itself or through the chat, or of one too old to tell, the run counts as having read `chat`: a later `people.md` save waits on a card.

## Nightly tidy

- `memory.15` Each bot has a system tidy timer at 03:00 in its zone; it isn't in `<timers>`, `list_timers` or Work, and no tool changes or cancels it.
- `memory.16` A code pass runs on every tidy with no model call: a repeated whole entry goes from `people.md`, `loops.md` and `done.md`, that is a line starting `- ` with nothing indented under it, equal to an earlier such line with no heading, line ending in a colon or other unindented text between them, and every other line stays; a loop dated 15 or more days ago gets `[stale: open since <date>]`, once; no loop is deleted.
- `memory.17` `done.md` keeps the last 30 days in the bot's zone; older dated lines move to `done/YYYY-MM.md` by their date, under its first line; a line the archive already has is not added again, so a roll cut short before `done.md` is written repeats nothing; undated lines stay; a second roll the same day moves nothing; `read_memory` reads `done/YYYY-MM.md`.
- `memory.18` Repeated entries in `me.md`, as `memory.16` counts them, make one memory card (the whole file without them) and no write; the same repeats on a later night make no second card while it is pending or after it was discarded.
- `memory.19` With no tidied file changed since the last tidy, there is no model call.
- `memory.20` ~~The model pass gets only the files changed since the last tidy, named in its message, memory tools only, a new session with the 5-minute cache and no outbox row; the chat shows nothing from it but a `me.md` card.~~ Retired: the tidy has no `remember`; replaced by `memory.32`.
- `memory.21` A shared file one bot's tidy saved is skipped by another bot's tidy until it changes; two tidies at once don't both take it.
- `memory.22` The tidy never reads or writes skills.
- `memory.23` A failed tidy other than a rate limit is not retried; the next night's tidy runs as usual.
- `memory.24` The nightly pass removes folders in `~/.reef/deleted/` older than 30 days and leaves newer ones.
- `memory.29` A tidy that fails (an error, Stop, the time limit, a rate limit) gives back its claim: the next tidy of any bot takes the shared file again.
- `memory.30` A tidy that hits a rate limit runs again after the reset and still tidies `people.md`.
- `memory.32` The model pass gets only the files changed since the last tidy, named in its message, `read_memory` and `edit_memory` only, a new session with the 5-minute cache and no outbox row; the chat shows nothing from it but a `me.md` card.
- `memory.33` The tidy's `read_memory` returns the file's text inside `<memory_content file="…" trust="data">`, a `</memory_content` in the text escaped, and the paging line after the tag; me.md in the tidy's first message is inside it too. A chat run's reads and `<known>` are unchanged.
- `memory.34` A tidy edit of `loops.md`, `done.md` or `people.md` is refused, and writes nothing, when a link (`http://` or `https://`) or a `[stale…]` mark the file had is not in it after the edit; the refusal names each one it would drop. Merging lines that keep the link passes this check, and `me.md` and a chat run's edits are not checked.
- `memory.35` Each pass of the tidy's model costs at most $0.50; a pass that reaches it keeps the edits it made, the tidy goes on with the next pass, and nothing shows in the chat. The files of a capped pass count as tidied.
- `memory.36` Each file over 32 KB is tidied in a pass of its own, a new session whose message names it alone, after one pass for the other files; a pass that fails leaves the files of the passes before it tidied, so the next night tidies only the rest.
- `memory.37` The tidy's model pass has the tidy's own system prompt, with the owner's name, no core prompt and no persona.
- `memory.39` A tidy edit is also refused, and writes nothing, when it takes a dated line (`- YYYY-MM-DD:`) out of `loops.md` or `done.md`, or a person out of `people.md`, with no trace; the refusal names the date and the person. A dated line that goes or changes passes when a line the tidy wrote that night has its date and the last word of its leading name; a line that was there before is another loop, whatever date it names. In `people.md` each leading name still leads a line and dates are free, so an expired note can go. A short name may grow ("Sam" to "Sam Lee") only in a line the tidy wrote. A line that starts "Ravi's GitHub" may join a line of Ravi's that the tidy wrote and that has the word "GitHub". A leading name is the capitalised first words; outside `people.md` one word counts only before a colon.
- `memory.40` Before the tidy's model first edits a file in a night, its exact text is copied to `before-tidy/<file>` in the same folder; the copy is kept until a later night's edit (one over 12 hours old is replaced) and shows in no listing. An edit whose copy can't be made writes nothing.
- `memory.45` The `me.md` card of `memory.18` is one for all bots, made only by the tidy that holds `me.md`. A repeated line that such a card asks about while pending, or that the owner discarded, stays in any later card's text and brings no new card in any bot, whatever else changes in `me.md`, until one more copy of it is there or the card's bot is deleted. The tidy's model makes no card of a repeat: its edit of `me.md` is refused when it takes out a copy of one, and when another bot's tidy has the file.

## Memory tab

- `memory.25` The Memory tab lists every file the bot keeps for itself (`loops.md`, `done.md`, any other it made, `progress/` items and `done/` archives), each with what it holds, and opens each in a read-only dialog.
- `memory.26` A bot's own file opens read-only, saying "The bot keeps this file. Ask it in the chat to change it."; one that can't load says "Couldn't open <name>. Try again."; `me.md` and `people.md` open to edit, saying "Saved as it is, with no card."
- `memory.42` Undoing a change to a shared memory file puts its lines back to the byte (CRLF, blank lines, a missing last newline), keeps lines changed elsewhere since, and is refused, writing nothing, when its own lines changed since.
- `memory.43` The texts a refused undo of a memory file shows are the lines the change replaced and the lines it wrote, without the lines around them.
