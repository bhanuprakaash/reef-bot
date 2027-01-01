# Glossary

The words Reef Bot uses, each with one meaning, in code, docs, tests and UI. Only terms whose
meaning is easy to get wrong are here.

## Core

- **Owner:** the person whose Mac, accounts and data Reef Bot works for.
- **Bot:** one job, one persona, one chat that never ends.
- **Persona:** the owner's words for a bot: its job and voice, nothing else.
- **Event:** anything that should start a run: a message, a timer coming due, a job ending, the owner setting a bot's
  first job.
- **Run:** one short model call over pending events.
- **Engine:** the process that runs Claude for one run or job.
- **Core prompt:** Reef's instructions, the same for every bot.
- **Session:** the model's context across a burst of runs. A cache, never the record.
- **Card:** a stored change a bot asked for, which the owner answers with a click or, when it applied at
  once, can undo. It is done at most once, with no model judgement.
- **Send run:** the narrow run a Send click starts: it may make only the card's one Slack send.
- **Outside read:** a session reading through a connection, searching the web, or reading an
  explore or research job's report, a file a job made, or an earlier exchange of the chat that such a
  read shaped. After it, actions the bot could take alone wait for a
  card.
- **Setup:** a bot's chat while its persona is empty. A **setup question** (`ask`) is not a card.
- **Timer:** a routine, a follow-up, or a bot's nightly tidy.
- **Routine:** a run on the owner's schedule. **Follow-up:** a one-off run a bot set for itself,
  not a job's follow-up.
- **Brief:** what a routine run tells the owner through `notify_owner`. **Brief status:** the line
  Reef adds at its top (late, failed or half read, or an item it closed), not the live status line.
- **Bookmark:** where a routine last read a source, or a Slack channel, up to. **Ledger:** what a
  bot's briefs reported, and what is still open.
- **Tidy:** the nightly pass over a bot's memory: code drops repeats and archives, the model
  rewords changed files.
- **Connection:** a source a bot can read, **provided** by Reef: it signs in and keeps the token
  (Slack, GitHub). **Group:** some of a connection's tools, turned on per bot.
- **Home:** the folder that holds one Reef's data (`~/.reef`; a temp folder in tests).
- **API-equivalent cost:** what a run would cost on the API; on a subscription it isn't what the
  owner pays.

## Memory and artifacts

- **Memory:** what a bot keeps for itself between runs. `me.md` and `people.md` are shared by
  every bot.
- **Skill:** the owner's own way of doing a task, a folder with `SKILL.md`.
- **Artifact:** a file a bot made for the owner, with a history. Not memory.
- **View:** a page Reef draws from an artifact of data (`.view.json`); the app calls it a Page. Its
  `page` block runs an `.html` artifact.
- **Notice:** the quiet, stored line a save, an artifact change, a cancelled follow-up, an item
  the owner said is done or a routine's missing skill leaves in the chat.

## Jobs

- **Job:** work a bot hands off with `start`: **code**, **explore** (read-only, about a repo) or
  **research** (the web, no repo). `follow_up` is that job's next run.
- **Verifier:** a fresh model session that checks a code job before it can be pushed. **Check:** a
  command in the job's brief or, when it names none, a test command the verifier found, whose exit
  code our code reads. **Verdict:** `pass`, `fail` or `blocked`; only `pass` makes a job `done`.
- **Draft PR:** the pull request Reef opens, as a draft, for a verified job's branch.
- **Reef agent:** what Settings calls the agent that does jobs.
