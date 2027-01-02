# Chat behaviours

One line per behaviour a test can check. Ids are never reused; a retired line stays, struck, with
its reason. Model judgement lives with the evals, not here.

## Start-up

- `chat.1` `reefd --home <dir>` prints `{"ready":true,"port":N}` once it serves, and nothing before.
- `chat.2` `GET /?token=<right token>` sets an HttpOnly cookie and redirects to `/`; `/api` then works with the cookie alone.
- `chat.3` A wrong or missing token, or no cookie, gets 401 from `/api` and sets no cookie.
- `chat.4` `reefd` exits when its stdin closes.

## A message

- `chat.5` A sent message is stored before any run starts and shows in the chat at once.
- `chat.6` The same message id sent twice is one message and one run.
- `chat.7` A message with no text (or only spaces), no id, or a body that isn't JSON, is a 400 and stores nothing.
- `chat.8` ~~The reply streams in as text while the run works, then shows as the bot's message once the run ends.~~ Retired: the owner sees only the final message, so no reply text streams; replaced by `chat.28`.
- `chat.9` While a run works, the chat shows it running; once it ends, it doesn't.
- `chat.10` Messages sent during a chat run wait, then go together in the next chat run.
- `chat.28` While a run works the chat shows only its status line, never text the model writes before or between tool calls; the reply shows once, whole, as the bot's message when the run ends.
- `chat.73` What a run reads from Slack, GitHub, a web search, a research job's report or a job's file reaches the model inside `<external_content source="…">`, in the tool's own shape; a `</external_content` in that text is escaped, and a result of a shape the wrap doesn't know is left as it is.
- `chat.74` ~~A run that ends on `remember` or `edit_memory` with no reply of its own replies with the text the model wrote in the message of that call, trimmed; a reply of its own wins, and a run that ends on any other tool replies as it did.~~ Retired: a one-line reply of its own hid the answer written beside the save; replaced by `chat.77`.
- `chat.75` A chat request to the model asks for adaptive thinking.
- `chat.77` ~~A run that ends on `remember` or `edit_memory` replies with the text the model wrote in the message of that call, trimmed, when its own reply is empty or only a short save acknowledgement ("I've noted it."); any other reply of its own wins, and a run that ends on any other tool replies as it did.~~ Retired: a reply that began like a save acknowledgement and went on to the answer lost the answer; replaced by `chat.84`.
- `chat.84` A run that ends on `remember` or `edit_memory` replies with the text the model wrote in the message of that call, trimmed, when its own reply is empty or only acknowledges the save ("I've noted it."); with that text and then its own reply when the reply is short, starts like an acknowledgement and says more; any other reply of its own wins, and a run that ends on any other tool replies as it did.

## History

- `chat.11` A reply is kept only when its run ends cleanly: the reply and the message's done state are written together.
- `chat.12` Reload keeps the history: a new connection starts with the messages and replies so far.
- `chat.13` History survives a `reefd` restart.
- `chat.14` ~~A failed or stopped run's half-streamed text is gone after a reconnect.~~ Retired: no reply text streams any more; replaced by `chat.29`.
- `chat.29` After a failed or stopped run, a reconnect shows its message failed, no run and no reply.
- `chat.30` Each memory and progress tool call sets the status line to its sentence: `read_memory` "Checking your notes…", `remember` and `edit_memory` "Updating your notes…", `search_chat` "Looking through earlier chats…", `read_progress` "Opening a saved draft…", `save_progress` "Saving a draft…", `drop_progress` "Removing a draft…".
- `chat.31` A Slack send card shows the Slack logo before "Slack message".
- `chat.32` While a chat run works the chat shows three dots in the bot's colour with the status line, and its row in the sidebar the same dots; the side panel shows no status.
- `chat.33` ~~A notice says what was saved, with an icon: "Updated <file>" for a memory file, "Saved progress: <what it holds>" or "Removed progress: …" for a progress item, "Saved skill <name>". A memory file's notice opens the file (`me.md` and `people.md` to edit, the bot's own read-only), a skill's opens its dialog.~~ Retired: a saved skill is a card now, not a notice; replaced by `chat.85`.
- `chat.85` A notice says what was saved, with an icon: "Updated <file>" for a memory file, "Saved progress: <what it holds>" or "Removed progress: …" for a progress item. A memory file's notice opens the file (`me.md` and `people.md` to edit, the bot's own read-only).
- `chat.34` Brief status lines sit above its text, each with an icon: a clock for the late line, a channel mark for a failed or half read.
- `chat.35` A bot's message, brief or job reply draws bold, italics, inline code, links (only http, https or mailto, each opening a new window; any other is its plain text), bullet and numbered lists, code fences, quotes, tables and rules (a `---`, `***` or `___` line is a horizontal rule), with none of their symbols left; headings, raw HTML and a bare URL show as typed, and the owner's messages stay plain text.
- `chat.36` A chat opens at its latest message: from the sidebar, from the profile's Back or Escape, and on reload.
- `chat.37` Sending scrolls the chat to the owner's new message, also when the owner had scrolled up.
- `chat.38` A bot reply, card or notice that arrives while the chat is near the bottom scrolls into view; one that arrives while the owner has scrolled up leaves the chat where it is.
- `chat.39` A chat opens with its last 40 messages; scrolling to the top loads the 40 before them, and stops once nothing is older.
- `chat.40` After older messages load, the message that was on screen is still there, in the same place, also when a reply arrived while they loaded.
- `chat.41` Older messages come with their notices, setup questions and ended cards; pending cards show whatever is loaded.
- `chat.42` A snapshot after older messages loaded (a new message, a reply) keeps them.
- `chat.43` `GET /api/bots/{bot}/messages?before=<id>` answers up to 40 messages before that one, oldest first, with their notices, setup questions and cards; before the first message it answers none.
- `chat.44` Notices with the same words in a row after one message show as one line with a count, "Updated loops.md ×3"; a different notice between them keeps them apart, and a single notice has no count.
- `chat.45` A grouped notice clicks like one notice (it opens the file), and a reload groups the same.
- `chat.46` A failed load of older messages says so at the top of the chat, and the next scroll to the top tries again.
- `chat.47` A chat whose messages don't fill the window loads older ones on its own, and a failed load isn't tried again by itself.
- `chat.48` A `---` line in a bot's message is a horizontal rule, also right under a text line: no "---" text is left, and the line above stays text, not a heading.
- `chat.61` An ended card whose message is not loaded shows only once the older page with that message loads, under its reply: the end of the chat shows only pending and answered cards, and the cards that follow no message, such as a tidy's `me.md` change, also once ended.
- `chat.62` After an older page loads, the cards after one message show in id order, also an ended card from the page and a pending card held before it.
- `chat.63` An answered card whose message is loaded stays after a reconnect with 40 or more new messages, in the state it last had until the chat reloads: no snapshot carries a card that ended before its window.
- `chat.64` A chat with exactly 40 older messages makes no empty request for more: the snapshot and each older page say whether anything is older.
- `chat.65` A notice comes with its own message, in the snapshot or the older page that holds it, also for a message sent during a run, which sorts after that run's reply.
- `chat.66` A routine brief first in the window shows with its notices.
- `chat.67` An open card edit survives an older page that holds a notice with the same id.
- `chat.68` A failed load of older messages shows Try again beside its sentence, also in a chat that doesn't fill the window; Try again loads the page.
- `chat.69` A send that fails after the owner switched to another bot leaves its text in that bot's composer and its sentence under it, shown when the owner comes back.
- `chat.72` A status snapshot of a run, and a change to another bot, draw no message of the open chat that didn't change.

## Stop

- `chat.15` Stop ends the current run: no reply is kept, and the message shows as stopped.
- `chat.16` A stopped message never runs again, not even after a restart.
- `chat.17` After Stop, no `claude` or engine process from that run is left.
- `chat.18` Stop with an old run's id does nothing to the current run.
- `chat.19` ~~A run that ends in an API error fails like Stop, with the error shown, and isn't retried.~~ Retired: replaced by `chat.23`, `chat.24`, `chat.25`.

## Recovery

- `chat.20` A run cut off by a `reefd` crash runs again on the next start, giving one reply, not two.
- `chat.21` A message cut off by a crash for the third time fails without a model call.

## Composer

- `chat.22` The composer sends on Enter and adds a line on Shift+Enter; Send is off while it is empty; its placeholder is "Message" and the bot's name; Stop shows while a run works.
- `chat.49` Scrolled up from the bottom of a chat, an arrow button above the composer shows; clicking it goes to the newest message, and at the bottom it hides.
- `chat.50` A request that fails shows the owner a plain sentence, never a method, path or status code: on a 401 "Reef restarted. Reopen it from the app.", on a 5xx "Something went wrong in Reef. Try again.", on any other 4xx "Reef couldn't do that. Try again." (a form the owner can fix says what to change), and with Reef unreachable "Reef lost its connection. Try again."
- `chat.70` A control whose request fails shows its chat.50 sentence beside it, not nothing: Check again in the Claude banner, Stop job in the side panel, Pin to the top under the bot's row, Redraft under the stale card, the avatar picker, the check before Install and Open at login in Settings.
- `chat.71` When the owner's request fails the app shows its chat.50 sentence and a Try again button in place of the page, not a blank screen; Try again asks again and, once it works, the app opens. A render crash shows the same.
- `chat.78` While the live connection is down the chat says "Reef lost its connection. Try again." with a Try again button: in place of the messages when none had loaded, above them otherwise, and in place of the chat when the bot list never came. It goes once the connection is back, with no reload. While the owner's request is slow the window shows a shape, not a blank page.
- `chat.79` A link to Slack or GitHub in a bot's message has that site's logo before it, and a link to any other website a green globe, all in medium weight in place of the underline, and the icon stays on the line of the link's first word; a mail link is underlined with no icon.
- `chat.80` A chat at its end stays there when the side panel opens or the window shrinks; one scrolled up is left where it is. The message box is as wide as the messages, also where scrollbars take space.
- `chat.81` Switching bots with the side panel open moves neither the message box nor the panel in any frame, also where scrollbars take space.
- `chat.51` A page opened with no Reef session (no session cookie) says "Open Reef from the app" and how, not a blank page.

## Waiting

- `chat.23` A rate-limited run waits until the reset, isn't counted as a try, and runs again.
- `chat.24` A server error runs again after each wait, then fails with one line.
- `chat.25` Any other API error fails like Stop, with the error shown, and isn't retried.
- `chat.26` A waiting message says when it is tried again.
- `chat.27` Server-error waits and crash recoveries are counted apart: neither uses up the other's tries.
- `chat.52` A waiting message stays waiting through a `reefd` restart and runs again once its reset has passed, not before.
- `chat.53` A message sent during a wait runs at once, alone, and its reply comes before the waiting message's.
- `chat.54` Stop does nothing to a waiting message: it has no run, and it still runs again at its reset.
- `chat.55` A chat run whose engine never answers ends at its limit (2 minutes to the engine's first message, then 10 minutes): its message shows "took too long", no engine or claude is left, and the message is not run again.
- `chat.56` A tool call that is waiting on git, such as a job start naming a repo, ends with its run at the limit; the run fails with "took too long" and nothing is left.
- `chat.57` At most 4 engines of chat, timer and Send runs work at once across all bots, at most 2 of them timer runs; a waiting chat run or card click starts before waiting timer runs.
- `chat.58` A run that waits for an engine is claimed only when it gets one: its start time is then, and a restart while it waits uses up none of its tries.
- `chat.59` Deleting a bot whose run waits for an engine returns at once.
- `chat.60` A timer run held back by a rate limit starts within 10 s of the reset passing by the wall clock, also when the Mac slept through the wait.
- `chat.82` A message that waits for a free engine says so under it, and the line goes when its run starts.
- `chat.83` A run that makes many tool calls with no text gets nothing in its conversation but the tool results: `claude`'s reminder to update the user, after 5 such calls, is off.

## Sessions

- `sessions.1` ~~A message within 60 min of the last, after a run under 40k tokens, resumes the session.~~ Retired: the size rule is the growth limit and the ceiling; replaced by `sessions.16`.
- `sessions.2` A message over 60 min after the last starts a new session.
- `sessions.3` ~~After a run whose last model call was over 40k tokens, the next message starts a new session.~~ Retired: replaced by `sessions.14` and `sessions.15`.
- `sessions.4` A message on a new local date in the bot's time zone starts a new session, even under 60 min.
- `sessions.5` After a failed, stopped, interrupted or put-back-to-wait run, the next run starts a new session; a failed, stopped or waiting message is not in it.
- `sessions.6` After a `reefd` restart, the next message resumes the session when the rules above allow.
- `sessions.7` A new session's first message is `<known>`, then the last 5 exchanges (10 in `sessions.17`), then `[Now: …]` in the bot's zone, then the message.
- `sessions.8` A resumed run names a memory or `progress/` file changed since its session saw it; another bot's write counts, also when the run then writes the same file.
- `sessions.9` After the persona or the owner's name changes, or after a run whose connection needed sign-in, the next message starts a new session: `claude` keeps a resumed session's first system prompt and tools.
- `sessions.10` Every engine reefd starts for a bot, a chat run, a tidy run or a Send run, has `claude`'s auto-memory off.
- `sessions.11` A routine's brief posted since the last turn is in the next resumed run's prompt, in `<since_last_turn>` after `<known>` when that is there and before the message; the run after it does not repeat it.
- `sessions.12` A brief committed while a chat run's engine works is in the run after it, not in the one working.
- `sessions.13` A resumed run gets `<known>` again, naming the changed skills, routines, cards, Slack links and what you can't use now, when a routine or a pending card changed since its session saw them; a card the run before proposed counts.
- `sessions.14` A session whose last model call is over 35,000 input tokens past its first call (the first call of its first run) starts a new session on the next message; exactly 35,000 past resumes.
- `sessions.15` A session whose last model call is over 80,000 input tokens starts a new session on the next message, however little it has grown; exactly 80,000 resumes.
- `sessions.16` A message within 60 min of the last, after a run inside the growth limit and the ceiling, resumes the session.
- `sessions.17` A new session whose last run ended under 15 min ago has the last 10 exchanges in `<recent_chat>`; one whose last run ended 15 min or more ago has the last 5.
- `sessions.18` Each chat run stores the input, cache read, cache creation and output tokens its model calls used, and its place in its session, from 1.
- `sessions.19` A resumed run that made a model call and read nothing from the prompt cache writes a warning to `reefd.log`; one that read from it writes none.
- `sessions.20` A failed chat run stores the token counts its model calls used before it failed, and its place in its session, as a run that committed does.
- `sessions.21` A message in a resumed session has `[Now: …]`, the time its run starts in the bot's zone, right before its words: "in 4 minutes" counts from then, not from the chat's first message. One that waited has the line of `sessions.22` between.
- `sessions.22` A message that waited over 5 minutes for its run (behind another run, a Claude limit or outage, or while Reef was closed) has `[Sent: …. Times in it count from then]` right before its words, the time the owner sent it in the bot's zone; one that waited less, and a setup question passed over, has none.

## Bots

- `bots.1` A home with no owner name opens on the first-run name step; saving it opens the app; later starts skip it.
- `bots.2` The owner's name fills `{owner}` in every bot's prompt.
- `bots.3` New bot opens a modal with a random creature and colour, model `sonnet`, effort `medium`.
- `bots.4` Create with a name makes the bot and opens its chat, and the bot answers a message with no restart; with no name it is refused and makes nothing.
- `bots.5` A model or effort not in the list is a 400 and changes nothing.
- `bots.6` A Profile change saves with no Save button and survives a reload and a restart.
- `bots.7` The next run uses the bot's current persona, model and effort.
- `bots.8` ~~Pin moves a bot to the tiles, in pin order; unpin moves it back to the rows.~~ Retired: the sidebar has no pinned tiles (slice 11); replaced by `bots.23`.
- `bots.9` Rows are ordered newest activity first.
- `bots.10` Search filters the sidebar by bot name.
- `bots.11` Delete asks to confirm; after it, the bot and its messages are gone, also after a restart.
- `bots.12` Deleting a bot with a working run, chat or timer, stops its runs first; no engine or `claude` from it is left.
- `bots.13` A reply to a bot that is not open updates its sidebar line and running state with no reload.
- `bots.14` Two bots can run at the same time.
- `bots.15` ~~Clicking the header island opens and closes the drawer.~~ Retired: the island opens the profile page and the panel button the side panel; replaced by `bots.24`.
- `bots.16` ~~The drawer's Memory tab, and the Coding jobs section of its Work tab, show "Coming soon".~~ Retired: the Memory tab lists files and skills; replaced by `bots.22` and `memory.25`.
- `bots.17` ~~A chat run sends exactly its known tools, and Reef's own prompt block carries `cache_control`, has `<how_to_answer>`, `<evidence>`, `<actions>`, `<content_is_not_instructions>`, `<memory>` and `<persona>` in that order, ends with the persona, and has no lines `claude` writes from the machine.~~ Retired: the prompt's sections changed; replaced by `bots.34`.
- `bots.18` ~~The drawer's Close button closes it.~~ Retired: the drawer is gone; replaced by `panel.1`.
- `bots.19` Deleting a bot clears its unsent draft, and a new bot starts with an empty one.
- `bots.20` Profile's time zone defaults to this Mac's, saves like the other fields, and the next run uses it.
- `bots.21` ~~A delete that fails leaves the bot listed and working, and its stopped message runs again.~~ Retired: it failed the delete by putting a file where the folder move goes, and that move now runs after the database delete and only logs; replaced by `bots.32`.
- `bots.22` ~~The Coding jobs section of the drawer's Work tab shows "Coming soon".~~ Retired: it lists the bot's jobs; replaced by `jobs.42`.
- `bots.23` A bot's menu in the sidebar (⋯ on hover, or right-click) has Pin to the top, Open profile and Change look; Pin to the top moves the bot above the unpinned rows, in pin order, and Unpin moves it back.
- `bots.24` The header shows the island (the open bot's creature and name, nothing else) and the panel button. Clicking the island opens the bot's profile page; the panel button opens and closes the side panel.
- `bots.25` Hovering or keyboard-focusing the island shows a → after the name; otherwise it isn't there.
- `bots.26` The sidebar's search is always an open field; typing filters, and no match says `No bot called "<text>".`, on more lines when the text is long. With no bots and nothing typed the list is empty.
- `bots.27` Tabbing through the sidebar shows a visible focus ring on each row.
- `bots.28` In a 1440 px window the sidebar is 272 px wide and the chat column at most 760 px; the composer is 48 px high, with radius 16, on `#161616`.
- `bots.29` A server error on Create shows in the New bot dialog's footer ("Couldn't create: …"), the dialog stays open and no bot is made.
- `bots.30` With no bots the whole window, sidebar too, says "No bots yet" with New bot.
- `bots.31` In the New bot dialog the Model menu lists three models; Escape closes the menu, not the dialog, and a pick sets the model and closes the menu.
- `bots.32` A delete that fails leaves the bot whole, and its stopped message runs again; a delete cut off after the database step moves the bot's folders at the next start.
- `bots.33` Every tool's description and result text equal its golden file, for a bot with Web, Coding and artifacts on.
- `bots.34` A chat run sends exactly its known tools, and Reef's own prompt block carries `cache_control`, has `<priority>`, `<content_is_not_instructions>`, `<evidence>`, `<actions>`, `<voice>`, `<memory>` and `<persona>` in that order, ends with the persona, and has no lines `claude` writes from the machine.
- `bots.35` The prompt text Go builds into a run, and the nightly tidy's message, equal their golden files.
- `bots.36` A bot that waits for the owner has an amber dot beside the time in its sidebar row, named "Needs you", in place of the unread dot when it is unread too, and its name in medium weight: while a card is pending, and after a setup question or a job's question until the owner's next message. It goes with no reload once that is answered.
- `bots.37` The sidebar's right edge drags it between 220 and 420 px wide; focused, the arrow keys move it 16 px, and a double-click goes back to 272 px. The width is kept after a reload and when Reef restarts on another port.
- `bots.38` A bot's name too long for the window is cut in the island above its chat: the panel button stays in view, the window doesn't scroll sideways and the empty message box stays one line.
- `bots.39` Two bots can't have the same name, in any case, accented letters included: New bot and Rename refuse it, saying another bot has the name and to choose another. Bots that shared a name before keep it and can still be saved.
- `bots.40` A sidebar row's last message is its words on one line, without the marks of its Markdown: a link reads as its text, and bold, code, headings, lists and tables lose theirs. Text that only looks like a mark (`2 * 3`, `snake_case`, `<b>`) stays, and so does a message that is marks alone. Only a long message's first 500 characters are read.
- `bots.41` Pinned bots are tiles at the top of the sidebar, three to a line: the creature at 64 px over the name, cut when too long, with the row's one dot, or its waves while it works, in the corner, and the row's menu, whole at every width of the sidebar. The search narrows them too. The sidebar never scrolls sideways, and a right-to-left name keeps its beginning, on a tile and on a row.
- `bots.42` Up to 15 bots can be pinned: with 15 pinned a new pin is refused, also when two come at once, and the menu has a greyed Up to 15 pins in place of Pin to the top until one is unpinned. More than 15 from before the limit stay pinned, and pinning waits until fewer than 15 are.
- `bots.43` `<known>` lists what a bot with a persona can't use now and what the owner does about each: Slack, GitHub (one line, which with some groups off names those and the ones that are on), Coding (its repo edits alone when it is set to explore) and Web, as off, signed out, not set up or signing in. With all of them usable it has no such block. Every connection and GitHub group has its line.

## Setup

- `setup.1` ~~A new bot's chat opens with the greeting and category chips, with no model call.~~ Retired: the greeting asks nothing and a question card replaces the chips; replaced by `setup.41`.
- `setup.2` ~~A chip sends its word as the owner's message.~~ Retired: the chips are gone; replaced by `setup.42`.
- `setup.3` While the persona is empty, a run gets `setup.md` in its place and `set_persona`.
- `setup.4` ~~`set_persona` replaces the persona, leaves a `✎ persona` notice, and Profile shows it.~~ Retired: the notice reads as the design's; replaced by `setup.23`.
- `setup.5` ~~Once the persona is set, the next run uses the normal prompt and has no `set_persona`.~~ Retired: replaced by `setup.8` and `cards.15`.
- `setup.6` A persona typed in Profile ends setup too.
- `setup.7` The greeting is not sent to the model as an owner message in `<recent_chat>`.
- `setup.8` Once the persona is set, the next run uses the normal prompt; `set_persona` stays, as a card.
- `setup.9` ~~The greeting's chips show until the owner sends something, then go, also after a reload.~~ Retired: they also go once a setup question shows; replaced by `setup.17`.
- `setup.10` While the persona is empty a run has an `ask` tool (a question, 2 to 4 options, which question this is and how many it plans); once the persona is set it has none.
- `setup.11` ~~An `ask` shows as a setup question under the bot's message: "n of m" with pips, the question, numbered options, Something else, and Back, Skip and Next; the composer says "Or type your answer". It is stored, so a reload shows it.~~ Retired: the count and pips are gone; replaced by `setup.44`.
- `setup.12` Picking an option (a click or its number key) and Next (or Enter) sends the option's words as the owner's message; the question folds into one line with the answer and Change.
- `setup.13` Something else sends the typed words; Skip sends "Skip"; a message typed in the composer answers the open question too.
- `setup.14` Change on an answered question, or Back on the next one, reopens it; Next then sends the new answer as the owner's message.
- `setup.15` ~~`set_persona` replaces the persona, leaves a "Set <bot>'s job and voice" notice, and the profile shows it.~~ Retired: setup's persona is a card too; replaced by `setup.23`.
- `setup.16` A run that asked a setup question replies with the `answer` it gave beside the question, or with nothing; the model's own text, before or after the ask, is dropped.
- `setup.17` ~~The greeting's chips show until the bot asks a setup question or the owner sends, whichever comes first; then they go and stay gone, also after the question is answered and after a reload.~~ Retired: the chips are gone; replaced by `setup.43`.
- `setup.18` A second `ask` in one run is refused ("You already asked this turn. End your turn with no more text."), and so is one with fewer than 2 different options ("give 2 to 4 different options"); neither shows a question.
- `setup.19` A later session sees each setup question in `<recent_chat>`: the bot's reply carries "I asked: <question> (a / b / c)".
- `setup.20` While a setup question is open, keys typed in a dialog stay in the dialog: a digit types and Enter adds a line; no option is picked and nothing is sent.
- `setup.21` A reopened setup question stays open while an older page loads above it, and the next message sent answers it.
- `setup.22` A setup answer whose send fails after the owner switched bots is picked again, with its sentence, when the owner comes back; a question that opens again later shows no old failure.
- `setup.23` In setup `set_persona` makes a persona card and saves nothing; Set saves the card's text as it is, and the profile shows it.
- `setup.24` While the persona is empty the run's system prompt ends with `<capabilities>`, one line for each of Slack, the four GitHub groups, Coding and Web: what the bot can do with it, or "Not connected yet" when its switch is off (a GitHub group is off without GitHub itself), as the bot's switches are now. A run with a persona has no such block.
- `setup.25` In setup `set_persona` is refused, with a reason the model can act on and no card, when its text doesn't begin with "You" or has he, she, his, her, him, hers, himself or herself (whole words, any case) that the owner didn't write in their last 20 exchanges or this run's message.
- `setup.26` Skip on a setup question that isn't the last tells the run to ask the next question and propose no brief yet; on the last one, to propose the brief. The chat keeps the word "Skip" alone, and "Skip" said when no question is open adds nothing.
- `setup.27` On a setup question the number keys pick an option also after one was clicked, and Enter then sends the one picked last.
- `setup.28` A bot whose last word is a setup question shows that question as its line in the sidebar, not "No messages yet".
- `setup.29` Skip on a setup question the owner went back to (Back or Change) starts no run while another is open: that one shows again, still waits in the sidebar, and the run of its answer is told which question was skipped and to drop its answer. With none open the run is told the same, and to propose the brief.
- `setup.30` Answering a setup question with the answer it has, Skip again or the same option, sends nothing and closes it, also after the brief and after a reload.
- `setup.31` While the bot works, a setup question takes no answer: Skip, Next, Enter and Change do nothing until the run ends. An answer that was not sent leaves its question open, also one the owner had changed.
- `setup.32` A routine's message that lands under an open setup question leaves it open: Skip still has the bot ask the next question.
- `setup.33` Set on the setup persona's card starts one run by itself, once: it is a new session, told that the owner just set the job. A persona typed in Profile, or one that replaces another, starts none. A persona of only spaces is none.
- `setup.34` That run keeps what the setup's session read from outside, so what needs a card after such a read still does.
- `setup.35` When that run fails or is stopped, no other starts by itself; the owner's next message is told the job was set, and that run keeps what setup read too. The persona, the card's end and the event that starts the run land together or not at all.
- `setup.36` In setup `set_persona` takes the sources the job uses, and not after it. A persona card keeps the sources its job uses, on or off (Slack, the four GitHub groups, Coding, Web), and `set_persona`'s result names those that are off, a GitHub group by itself when GitHub is on; the same persona with other sources replaces the card that waits; a source Reef doesn't have is refused, with the ones it takes, and makes no card.
- `setup.37` The run that Set starts is told which of its job's sources were off at the click, to start no work that needs them unless it has their tools by then.
- `setup.38` A persona card has a line with Turn on for each source its job uses that is off for the bot; the click turns it on at once, Coding to explore only, and its line goes. After Set the lines stay under "Job and voice set" while that job is the bot's.
- `setup.39` Turn on for GitHub adds GitHub and only the groups the job uses; with GitHub on, each group the job uses that is off has its own line, signed in or not.
- `setup.40` A source whose sign-in doesn't work has no Turn on, and its line has Open Settings, which opens Connections. One that is off and signed out says that it is off and to sign in first; once it is signed in, the line has Turn on.
- `setup.41` A new bot's chat opens with "Hi, I'm <name>." and, under it, the question "What should I do for you?" with no model call: four whole jobs, "Just chat, no setup" and Something else, with no Back or Skip. In a window too short for it, it shows from its top.
- `setup.42` A click on one of the first question's jobs sends its words as the owner's message, once; a number key picks one and Enter sends it, and Something else sends the typed words with Next or Enter. A send that failed leaves the question with its sentence, and a click sends it again.
- `setup.43` The first question shows until the bot asks a setup question or the owner sends, whichever comes first; then it goes and stays gone, also after the question is answered and after a reload.
- `setup.44` An `ask` shows as a setup question under the bot's message: the question, numbered options, Something else, and Back, Skip and Next, with no count of the questions; the composer says "Or type your answer". It is stored, so a reload shows it.
- `setup.45` When the sign-ins can't be loaded, the line of a source that is off and needs one says so, once for GitHub's groups, and has Open Settings instead of a Turn on that can't be pressed.
