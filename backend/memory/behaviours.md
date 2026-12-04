# Memory behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification). Model judgement
lives with the evals, not here.

- `memory.1` `remember` adds a line dated in the bot's zone; the same line again adds nothing.
- `memory.2` `edit_memory` replaces exact text as given (`$&` is not a pattern); text matching 0 or 2+ times writes nothing and says so.
- `memory.3` `read_memory` with a query returns the first line and only matching lines.
- `memory.4` A file over 16k characters reads to the end in pages cut on line ends.
- `memory.5` `read_memory` refuses a path outside the memory folders.
- `memory.6` `save_progress`, `read_progress`, `drop_progress` round-trip; the index lists each item's first line.
- `memory.7` Two bots writing `people.md` at once: both lines land.
- `memory.8` `me.md` and `people.md` are the same files for every bot; memory survives a restart.
- `memory.9` Each save shows as a notice in the chat, also after a reload.
- `memory.10` Deleting a bot moves its memory folder to `~/.reef/deleted/`; shared memory stays; a new bot with the same id starts empty.
