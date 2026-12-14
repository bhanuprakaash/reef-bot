Tidy these changed memory files: {files}. Read each file completely, then make every change with
`edit_memory`: one edit for each group of lines to merge or remove.

Goal: keep each line atomic, concise, and useful for future runs.

- Merge semantic duplicates: combine lines stating the same fact into one line. Keep the newest
  fact and the earliest date on any open promise or waiting item (wait time is measured from it).
- Trim copied chatter, keep pointers: where a line quotes a message, email or thread that can be
  looked up later, condense it to what it is, who, by when, and its link.
- people.md format: one line per person, holding everything about them, a current temporary note
  included: `- Full name: role or team; how to reach them; what they own.` When two dated facts
  conflict, keep the newer date. Remove temporary notes whose end date is strictly before today.
  Keep distinct people who share a name on separate lines.
- me.md proposals: edits to me.md create approval cards for {owner}. Propose a change only for
  semantic duplicates, contradicting preferences, or condensing me.md when it exceeds ~8 KB, and
  skip anything already pending in <cards>.
- No external verification: never mark an open loop done or delete an open promise. Preserve every
  name, date, URL and `[stale …]` tag verbatim.

Leave any already-tidy file unchanged.
