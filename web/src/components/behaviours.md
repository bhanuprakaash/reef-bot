# Look and motion behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). How a screen
looks beside its design board is proved by screenshots in the PR, not here.

## Look

- `look.1` The shared components draw from `index.css`'s tokens: a button is filled `#212121` with radius 8 and no border; a text field is 40 px high with radius 8; a switch is 36×20; a bubble (its text 15 px) and a dialog have radius 16, the dialog on `#0d0d0d`.
- `look.2` No web source uses `rounded-[`, `transition-all` or `transition: all`, and `rounded-full` is only on chips, tags, avatars, dots and the round buttons (the composer's and the chat's scroll-down).
- `look.3` Every icon comes from the shared set, at stroke 1.75: `web/src` has no other `<svg>` but the creatures, the logos, the crab, the avatars, and the charts and flows of a page Reef draws.
- `look.4` Every page has a favicon: a `link[rel=icon]` that loads with 200, the same bytes as the desktop app's `32x32.png`.
- `look.5` A list still loading after 300 ms (the bots, a chat, the artifacts, Usage) shows its shape in place until it arrives; one that loads sooner shows none.
- `look.6` A view with nothing in it says what will appear there: Usage "Nothing to count yet", Profile › Artifacts "No artifacts yet" with Open the chat, and a connection search with no match `No connection called "<text>"` with Clear search. One that can't load says "Couldn't load …" and why, with Try again.
- `look.7` The page's colour scheme is dark, so the browser's own controls are too, and every scrollbar is thin with a clear track.
- `look.8` A light button, a switch that is on and the chosen segment darken while pressed; a colour or avatar pointed at wears a dim ring; Delete is dark red text on red; no icon is 15, 17 or 18 px; the Model button is medium weight; and the tallest day stays inside the Usage chart.

## Motion

- `motion.1` A message, card or brief that arrives live fades in with a 6 px rise over 180 ms; messages already there on load or on switching bots don't animate, nor does the composer growing.
- `motion.2` The Settings, skill, new bot, routine and memory file dialogs open from the shared modal with a fade and a scale from .98, the backdrop fading; the side panel opens with a fade and a 12 px slide, without making the window scroll, and closes at once; switching bots with it open slides nothing.
- `motion.3` The thinking dots bounce, 150 ms apart, and the ring of a job in Now turns; creatures in the sidebar, cards and Usage don't move.
- `motion.4` With reduced motion on nothing moves: the dialogs, side panel, messages, island arrow and dots have no transform transition or animation, and everything still works.
- `motion.5` ~~A card's buttons turn into its outcome line by a cross-fade that holds its height; error, "Not done" and "may have been sent" lines appear with no movement.~~ Retired: an ended card shrinks to its line; replaced by `motion.6`.
- `motion.6` A card that ends live fades into its outcome line, with no movement; error, "Not done" and "may have been sent" lines appear with no movement.
- `motion.7` Pressing the island or a composer button (Send, Stop) scales it to .97 over 90 ms; a disabled one doesn't move, and with reduced motion nothing scales.
- `motion.8` Scrolling past the end of a pane or a dialog, or where nothing scrolls, never moves the window's page, up, down or sideways; the page is never larger than the window.
- `motion.9` The creature on the profile and at the top of the side panel moves by itself, and its eyes follow the pointer; with reduced motion on it keeps still.

## Dialogs

- `dialog.1` A click outside a dialog closes it as Escape does, writing nothing; a press that starts inside it (a drag out of a field) leaves it open.
- `dialog.2` A dialog opens with the focus on itself and no ring on any control; Tab goes to its first control, with the ring.
- `dialog.3` Escape, or a click outside, in a dialog opened from another closes only that one.
- `dialog.4` A dialog closed while its content loads stays closed; the next Escape goes to the dialog under it.
