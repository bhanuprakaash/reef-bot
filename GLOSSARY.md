# Glossary

The words Reef Bot uses, each with one meaning. Use them in code, docs, tests and UI. A new or
changed term goes here when it settles; boundaries and invariants go in `docs/design.md`.

## Core

- **Owner:** the person whose Mac, accounts and data Reef Bot works for.
- **Bot:** one job, one persona, one chat that never ends.
- **Persona:** the owner's words for a bot: its job and voice, nothing else.
- **Core prompt:** Reef's instructions, the same for every bot.
- **Event:** anything that should start a run: a message, a timer coming due, a job ending. A card's
  outcome is an event too, but it waits for the next message.
- **Run:** one short model call over pending events.
- **Session:** the model's context across a burst of runs. A cache, never the record.
- **Engine:** the process that runs Claude for one run or job.
- **Outbox:** what a bot said; the record the chat shows.
- **Card:** an action waiting for the owner's click (a send, a `me.md`, persona, routine, follow-up or
  skill change, a job start). The click does it at most once, with no model judgement.
- **Stacked card:** two or more pending `me.md` cards from one message, shown as one; each change is
  still its own card.
- **Send run:** the narrow run a Send click starts: it may make only the card's one Slack send.
- **Outside read:** a session reading through a connection, searching the web, or reading a research
  job's report or a file a job made. After it, actions the bot could take alone wait for a card.
  What it read is outside content.
- **Setup:** a bot's chat while its persona is empty: it asks what its job is and saves the owner's
  words as its persona.
- **Setup question:** one question a bot in setup asks with `ask`; the answer goes back as the
  owner's message. Not a card.
- **Greeting:** a new bot's first message, fixed text from Reef with no model call.
- **Timer:** a routine, a follow-up, or a bot's nightly tidy; when one comes due it is a timer event.
- **Routine:** a run on the owner's schedule. Its Active switch is its pause.
- **Follow-up:** a one-off run a bot set for itself. Not a job's follow-up.
- **Brief:** what a routine run tells the owner, through `notify_owner`, in the bot's chat.
- **Brief status:** a line Reef adds at the top of a brief: late, a failed read or a half read.
  Not the live status line a run shows per tool call.
- **Bookmark:** where a routine last read a source up to.
- **Ledger:** what a bot's briefs reported, and what is still open.
- **Connection:** a source a bot can read, turned on per bot. **Borrowed** from Claude (Slack) or
  **provided** by Reef (GitHub), which signs the owner in and keeps the token.
- **Group:** some of a connection's tools, turned on per bot (GitHub: Code, Pull requests, Issues, CI).
- **Web switch:** the per-bot switch for `WebSearch` and research jobs.
- **Home:** the folder that holds one Reef's data (`~/.reef`; a temp folder in tests). Settings calls
  it the data folder.
- **Minimum version:** the oldest `claude` Reef runs. Below it no run starts.
- **API-equivalent cost:** what a run or job would cost on the API, from claude's own numbers. On a
  subscription it isn't what the owner pays.

## Memory and artifacts

- **Memory:** what a bot keeps between runs, as files the owner can read. `me.md` and `people.md`
  are shared by every bot; the rest is the bot's own.
- **Progress item:** unfinished work a bot saves so a later session can pick it up.
- **Tidy:** the nightly pass over a bot's memory: code drops repeats, marks stale loops and archives
  `done.md`; the model rewords the files changed since the last tidy, and a `me.md` change is a card.
- **Skill:** the owner's own way of doing a task, which a bot reads first: a folder with `SKILL.md`.
- **Artifact:** a file a bot made for the owner, with a history of its changes. Not memory: memory is
  what a bot keeps for itself. A job adds new ones and never changes one.
- **Artifact page:** an artifact open as a page of its own; an HTML artifact runs there in a sealed
  frame.
- **Notice:** the quiet, stored line a save or an artifact change leaves in the chat.

## Jobs

- **Job:** work a bot hands off with `start`: code, explore or research. More work sent with
  `follow_up` is that job's next run.
- **Explore job:** a read-only job that answers a question about a repo, reading its folder as it is.
- **Research job:** a job that answers a question from the web, with no repo.
- **Verifier:** a fresh model session that checks a code job's work before it can be pushed.
- **Check:** a command in a job's brief that proves its work; our code reads its exit code.
- **Verdict:** what the verifier finds: `pass`, `fail` or `blocked`. Only `pass` makes a job `done`.
- **Draft PR:** the pull request Reef opens, as a draft, for a verified job's branch.
- **Reef agent:** what Settings calls the agent that does jobs: Claude Code run by Reef.
- **Crab:** the Reef agent's mark; it stands for a job.
- **Job badge:** the chip over a job-end reply naming the job's kind, id and state.

## UI

- **Creature:** how a bot looks: a sea animal (its `look`) in one of nine colours (its `colour`).
- **Island:** the pill in the header with the open bot's creature and name; it opens the profile.
- **Side panel:** the open bot's panel beside the chat: what it is doing now and will do next.
- **Now:** the side panel's running job.
- **Up next:** the side panel's queued jobs and follow-ups.
- **Brief badge:** the chip over a brief, naming its routine and when it ran.
- **Profile:** a bot's page: its cover, creature, name and settings.
- **Cover:** the band at the top of a profile, computed from the bot's colour; nothing stored.
- **Avatar:** the owner's picture, a Reef object, never an animal, so the owner never looks like a bot.
