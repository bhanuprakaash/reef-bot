# Glossary

The words Reef Bot uses, each with one meaning. Use them in code, docs, tests and UI. A new or
changed term goes here when it settles; how things work goes in `docs/design.md`.

- **Owner:** the person whose Mac, accounts and data Reef Bot works for.
- **Bot:** one job, one persona, one chat that never ends.
- **Core prompt:** Reef's instructions, the same for every bot.
- **Persona:** the owner's words for a bot: its job and voice, nothing else.
- **Creature:** how a bot looks: a sea animal (its `look`) in one of nine colours (its `colour`).
  Only the open bot's creature moves.
- **Memory:** what a bot keeps between runs, as files the owner can read and edit. `me.md` and
  `people.md` are shared by every bot; the rest is the bot's own.
- **Artifact:** a file a bot made for the owner (a table, a write-up, a page), kept in the bot's own
  `artifacts/` folder with a history of its changes. Not memory: memory is what a bot keeps for
  itself, an artifact is what it makes for the owner. A job adds new ones (files it leaves for the
  owner, a research report) and never changes one.
- **Artifact page:** an artifact open as a page beside the sidebar (`/bots/:id/artifacts/:name`), at the
  app's height, with its kind, times, History and Show in Finder; its content scrolls inside. An HTML
  artifact runs in it in a sealed frame.
- **Progress item:** unfinished work a bot saves (a draft, a half-done task) so a later session can
  pick it up; one file in the bot's `progress/` folder.
- **Notice:** the quiet line a memory, progress, persona or skill save, or an artifact added or
  updated, leaves in the chat, after the owner message its run answered, or for a job's file after
  the message that tells the bot the job ended. An artifact's opens its page. Stored, so a reload
  keeps it.
- **Setup:** a bot's chat while its persona is empty: it asks what its job is and saves the owner's
  words as its persona.
- **Setup question:** one question a bot in setup asks with `ask`, shown in the chat with numbered
  options, Something else, Back, Skip and Next; the answer goes back as the owner's message. Not a
  card: nothing waits on a click to act.
- **Greeting:** a new bot's first message, fixed text from Reef with no model call.
- **Skill:** the owner's own way of doing a task, which a bot reads before doing it: a folder of
  the bot's own with its `SKILL.md`.
- **Skill card:** a skill the bot proposed with `set_skill` after an outside read, waiting for the
  owner's Save it.
- **Tidy:** the nightly pass over a bot's memory: code drops repeats, marks stale loops and rolls
  `done.md`; the model rewords only the files changed since the last one.
- **Event:** anything that should start a run: a message, a routine or follow-up coming due, a job
  ending. A card's outcome is an event too, but it waits for the next message.
- **Run:** one short model call over pending events.
- **Session:** the model's context across a burst of runs. A cache, never the record.
- **Outbox:** what a bot said; the record the chat shows.
- **Card:** an action waiting for the owner's click: a send, a `me.md` change, a persona change, a
  routine, a follow-up, a skill, a job start. The click does it at most once, with no model judgement.
- **Stacked card:** two or more pending `me.md` cards after one message, shown as one card that steps
  through them ("1 of 3"); each change is still its own card.
- **Send run:** the narrow Haiku run a Send click starts: it may make only the card's one Slack send.
- **Outside read:** a session reading through any connection (Slack, GitHub; later email), searching
  the web, reading a research job's report or a file a job made: after it, actions the bot could take
  alone wait for a card. What it read is outside content.
- **Routine:** a run on the owner's schedule ("weekdays 8:30"), made in the side panel or by a
  routine card. Its Active switch is its pause.
- **Follow-up:** a one-off run a bot set for itself.
- **Timer:** a routine or a follow-up; when one comes due it is a timer event.
- **Routine card:** a routine the bot proposed with `set_routine`, new or changed, waiting for the
  owner's Set it.
- **Brief:** what a routine run tells the owner, through `notify_owner`, in the bot's chat.
- **Brief badge:** the chip over a brief in the chat, in the bot's colour, with the routine's name
  and the time it ran; it opens the routine's dialog.
- **Status line (of a brief):** a quiet line Reef adds at the top of a brief: late, a failed read or
  a half read.
- **Bookmark:** where a routine last read a source up to.
- **Ledger:** what a bot's briefs reported, and what is still open.
- **Connection:** a source a bot can read, turned on per bot in its profile. **Borrowed** from Claude
  (Slack: Claude's own connector), or **provided** by Reef (GitHub; Gmail next): Reef signs the owner
  in, keeps the token and gives a run the provider's own MCP server with a short list of read tools.
- **Web switch:** the per-bot switch that gives a bot's chat, routine and follow-up runs `WebSearch`,
  and lets it start research jobs; what it finds is an outside read.
- **Group:** some of a connection's tools, turned on per bot: for GitHub, Code, Pull requests, Issues
  and CI.
- **Job:** work a bot hands off with `start`, of one kind: code, explore or research. Claude Code does
  it in its own session; a code job works in a sandbox, in a worktree of its own on `reef/<id>`,
  and Reef pushes it once the verifier passes it. More work sent to a job that isn't running, with
  `follow_up`, is that job's next run; its words are kept with the job. Not a timer's follow-up.
- **Crab:** the agent's mark, in clay (on a job badge, in the bot's colour); it stands for a job and its work in the web.
- **Job badge:** the chip centred over a job-end reply, in the bot's colour, "<Kind> N · state" (Code, Explore or Research), with
  the crab; it opens the job in the side panel.
- **Repo:** a git repo a job may work in, saved by the full path the owner gave and named for its
  folder.
- **Verifier:** a fresh model session that checks a job's work before it can be pushed.
- **Check:** a command in a job's brief that proves its work; the verifier runs each and our code
  reads its exit code.
- **Verdict:** what the verifier finds: `pass`, `fail` or `blocked` (it couldn't run or see what it
  needed). Only `pass` makes a job `done`.
- **Draft PR:** the pull request Reef opens, as a draft, for a job's pushed branch `reef/<id>` once
  the verifier has passed it, on GitHub (`gh`) or Azure DevOps (`az`).
- **Explore job:** a read-only job that answers a question about a repo, reading its folder as it is:
  no worktree, verifier or push. A bot whose Coding is Explore only may start these alone.
- **Research job:** a job that answers a question from the web with `WebSearch` and `WebFetch` and
  no repo, in an empty folder removed when it ends. A bot with Web on may start one; reading its
  report with `jobs` is an outside read.
- **Engine:** the process that runs Claude for one run.
- **Home:** the folder that holds one Reef's data: its database, lock, backups and logs
  (`~/.reef`; a temp folder in tests). Settings calls it the data folder.
- **Minimum version:** the oldest `claude` Reef runs, the engine's Agent SDK's `claudeCodeVersion`.
  Below it no run starts `claude`.
- **API-equivalent cost:** what a run or job would cost on the API, from claude's own numbers; what
  Usage shows. On a subscription it isn't what the owner pays.
- **Side panel:** the open bot's panel at the chat's right: its creature, name, Profile and Routine,
  then Now, Routines and Up next. Replaces the drawer.
- **Now:** the side panel's running job: a pulsing dot in the bot's colour, its title, its step,
  Stop.
- **Up next:** the side panel's queued jobs and follow-ups.
- **Profile:** a bot's page beside the sidebar (`/bots/:id/profile`): cover, creature, name, and the
  tabs General, Connections, Memory, Skills and Artifacts.
- **Cover:** the band at the top of a profile, computed from the bot's colour; nothing stored.
- **Avatar:** the owner's picture, one of 12 Reef objects, picked at random at first start and
  changed in Settings › General. Never an animal, so the owner never looks like a bot.
- **Reef agent:** what Settings calls the agent that does jobs: Claude Code run by Reef, with its
  models and repos. Replaces "Reef coding agent".
- **Island:** the pill centred in the header with the open bot's creature and name; it opens the
  profile.
- **Quarantine:** a test listed in `scripts/quarantine.txt` with its issue and expiry date. It still
  runs and is reported, but its failure alone doesn't fail the gate.
