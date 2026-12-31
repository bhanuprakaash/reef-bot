# Job behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Model judgement
lives with the evals, not here.

## Starting

- `jobs.1` A chat run's `start` returns the job id at once; the job runs in its own clone on `reef/<id>` from the repo's HEAD and ends `done` with a commit there; the repo's own branch is untouched.
- `jobs.2` `start`'s result names the repo and its path.
- `jobs.3` A retried run (the same owner messages, kind, repo and goal, its spaces aside) gets the same job back and starts no second one.
- `jobs.51` Two starts with different goals in one repo from one message make two jobs, and each card's click starts its own.
- `jobs.4` ~~At most 3 jobs run at once; a 4th is `queued`, `start` says so, and it starts when one ends.~~ Retired: code jobs and explore and research jobs have their own slots; replaced by `jobs.68` and `jobs.69`.
- `jobs.68` At most 3 code jobs run at once; a 4th is `queued`, `start` says so, it has no clone and no branch until it runs, and it starts when one ends.
- `jobs.69` Explore and research jobs start at once while 3 code jobs run; at most 2 of them run at once, and a 3rd is `queued`.
- `jobs.5` A job's session runs on the job model, with the owner's Claude Code settings, in auto mode in the sandbox, and none of the bot's tools or servers.
- `jobs.60` A job's and its verifier's sessions load none of the owner's MCP servers or connectors.
- `jobs.6` `start` and `follow_up` in a run with no owner message (a timer or job-end run) are refused ("this run has no message from the owner"), and start nothing.

## Repos

- `jobs.7` `start` with a full path to a git repo saves it in the repos table, named for its folder; a later `start` with that name finds it.
- `jobs.8` An unknown name is refused, the result listing the known names; a path that isn't a git repo is refused, as is a bad ref; nothing starts and no repo is saved.
- `jobs.9` With two saved repos of one name, the name is refused and the path is asked for.
- `jobs.125` `start` with a path beginning `~/` starts the job in that repo and saves its full path; a `~/` path that isn't a git repo is refused with the same answer as its full path.
- `jobs.10` `start`'s description is fixed text, the same whatever repos are saved.

## Who may code

- `jobs.11` A bot with Coding Off and Web off has no job tools; Explore only can start only explore jobs; Code and explore can start both. A new bot is Off.
- `jobs.59` `start` for a bot with Explore only says in its description that it can start explore jobs only and can't start code jobs or push fixes, and that the owner can set Coding to "Code and explore" in Profile, and its schema offers only kind explore, with no brief fields for code; a Code and explore bot's `start` is the one that describes and offers code jobs.
- `jobs.12` A change of a bot's Coding applies from its next run.
- `jobs.111` Coding turned off while a job's session or verifier works, or at a restart past them: the job ends with its report, with no push and no PR, and says why and which branch holds the work, in its detail and in the side panel, beside an older PR too. A push cut off by the restart is said to be cut off, not "not pushed". A follow-up starts without the last run's reason.

## Stop, stuck and limits

- `jobs.13` `stop` on a running or queued job gives `stopped`, stores no event and wakes nothing; nothing later overwrites `stopped`.
- `jobs.14` A job silent for the stuck time (15 minutes) after its first message is stopped and ends `stuck`; so is one with no first message in 2 minutes.
- `jobs.15` A job past its minutes or dollar limit, or that hit a rate limit, ends `limited`.
- `jobs.16` A job cut off (stuck, limited or stopped) in its session ends with our code's report: "No report from the job (…). Last activity: …. This run took …", shown by `jobs`.
- `jobs.109` A job cut while its work is checked keeps its own report and says the check was cut off (stuck, limited) or that it was stopped then, with no verdict or checks.
- `jobs.114` A file kept as the owner pressed Stop has its notice, and the job still wakes nothing.

- `jobs.48` A follow-up on a job whose old session is still ending (the owner stopped it a moment ago) is refused, and the job stays stopped.

## Recovery

- `jobs.17` ~~A reefd restart while a job runs resumes its same session (its log says it was interrupted), or starts again from its brief if it never got a session, and the job goes on to its end.~~ Retired: a restart resumes a job at the phase it was in; replaced by `jobs.70`.
- `jobs.70` A reefd restart while a job's session works resumes its same session (its log says it was interrupted), or starts again from its brief when the model had not replied yet; while a code job is verifying it runs only the verifier again, and while it is pushing only the push, with no model call of the job's own; the job goes on to its end, and a PR made before the restart is the one it ends with.
- `jobs.124` A follow-up that a reefd restart cuts off before its first tool call gets the owner's words again; one cut off after it made a tool call is told to go on where it left off, however many restarts cut it off.
- `jobs.110` Past its session, an old `claude` at a restart doesn't stop a push; whatever ends the job, its report and verdict stay, and a failure names the branch that holds the work.
- `jobs.71` The owner committing on `main` and running `git fetch` in the repo while a code job runs doesn't fail the job: it finishes and its branch is pushed.
- `jobs.72` ~~A code job's `git update-ref refs/heads/main HEAD` is refused, also in the session a reefd restart resumes: `main` stays at its sha and the job goes on to `done`.~~ Retired: the job's `main` is its clone's own, and it may move it; replaced by `jobs.93`.
- `jobs.73` ~~A code `start` in a repo whose refs are in reftable format is refused with the reason: no job and no worktree is made, and an explore `start` there runs.~~ Retired: a job's commit no longer rewrites the owner's reftable list; replaced by `jobs.94`.
- `jobs.93` A code job's Bash and Write change nothing in the owner's git folder or checkout, also in the session a restart resumes; the job goes on to `done`.
- `jobs.94` Commit, amend, rebase, merge, stash, tag and gc work in a code job, with the owner's identity, in an ordinary repo, a linked worktree, a submodule and a repo in reftable format; the job ends `done`.
- `jobs.95` A code job cut off before its first message, with its folder half made and a branch left, starts again from a whole clone and ends `done`; a clone that lacks files of the job's base is refused.
- `jobs.97` The job's branch comes into the owner's repo when its session ends, however it ends, Stop included, before the verifier runs; a branch the owner changed since is left as it is and the job fails with why.
- `jobs.121` A `follow_up` to a job whose branch the owner has checked out is refused, saying where, and runs nothing; once they switch that folder to another branch it runs.
- `jobs.122` When the owner checks a job's branch out, or a rebase or bisect holds it, while the job works, its new commits stay in its folder and the job fails, saying where they are and what to do; the nightly tidy keeps that folder until they come in, and a follow-up brings them in before its session starts. A session with no new commit is not failed for it.
- `jobs.123` When the owner commits on a job's branch and the job has commits their repo never had, the nightly tidy keeps its folder and never moves their branch, also once its reflog has expired; once they give that branch another name, the job's commits come in under `reef/<id>` and the owner's stay on theirs. A job with nothing new does not keep its folder.

## Needs input and follow-ups

- `jobs.18` A report with Status `blocked` gives `needs_input` and wakes the bot with `[Job <id> is waiting for <owner>'s answer. Read it with jobs before telling <owner>.]`.
- `jobs.19` `follow_up` resumes the job's session with the owner's words; its end wakes the bot again.
- `jobs.66` `follow_up` called twice with the same owner messages after the job ended runs one session, and the second call says "Job <id> already ran with this message (run N)."
- `jobs.20` ~~`follow_up` is refused while the job is running or queued, when it has no session, when a code job's worktree is gone, and when 3 jobs already run.~~ Retired: a `follow_up` that finds its slots full is queued, not refused; replaced by `jobs.74` and `jobs.75`.
- `jobs.74` The owner's answer to a `needs_input` job while its slots are full queues the job before new jobs, keeps its worktree, and starts it by itself when a slot frees: the owner sends no second message, and a second `follow_up` to it is refused as waiting.
- `jobs.75` `follow_up` is refused while the job is running or queued for its first run, when it has no session, and when a code job's worktree is gone.

## Job events

- `jobs.21` Every end but `stopped` stores one `job` event (`<id>:<run>`) and wakes the bot; jobs ending together give one run, in the chat's session, with one `[Job … ended: ….]` line each.
- `jobs.65` A job end whose wake run fails or is stopped reaches the next run: it starts no run alone, and rides the owner's next message.
- `jobs.23` ~~`jobs` with no id lists one line per job; with an id it shows state, repo, times, cost, last activity, report, verdict, checks, verifier and push outcome; `part` `diff` and `log` page; the log is `jobs/<id>.log` in the home.~~ Retired: the list is newest first and pages, and the job pages like its diff and log; replaced by `jobs.78` and `jobs.79`.
- `jobs.78` `jobs` with no id lists the bot's jobs newest first, one line each, a page of at most 16,000 characters with a cursor that pages to the oldest.
- `jobs.91` `jobs` with no id starts its first page with the names of the saved repos, for a bot whose Coding isn't Off, with or without past jobs.
- `jobs.79` `jobs` with an id shows state, repo, times, cost, last activity, report, verdict, checks, verifier and push outcome; `part` `diff` and `log` show what it committed and its tool calls; every one pages at 16,000 characters, whatever the report's size; the log is `jobs/<id>.log` in the home.
- `jobs.80` A job made, started or stopped redraws its own bot's chat and no other's; a bot with a queued job is redrawn when another bot's job starts, a queued job stops or the bot of one is deleted, its place in the queue having moved.
- `jobs.81` A bot's snapshot holds its queued and running jobs and its 25 newest, with the count of all its jobs; `GET /api/bots/{bot}/jobs?before=<id>` pages the rest, newest first.

## Verifying

- `jobs.24` A success report is verified: `done` with verdict `pass` and every check at exit 0, shown by `jobs`.
- `jobs.25` A job whose check exits non-zero is `failed`, even when its report says success.
- `jobs.26` A verifier that can't run a check gives `blocked`, never `done`.
- `jobs.27` A verifier model equal to the job model gives `blocked`, said in `jobs`.
- `jobs.28` A committed change under `paths_forbidden` fails with no verifier checkout made.
- `jobs.52` A job's cost is the sum of its sessions' and its verifiers', across follow-ups.
- `jobs.49` The verifier loads the owner's settings only, not the checked repo's `.claude` settings, which the job may have written: a committed `env` reaches the job, not the verifier.
- `jobs.50` ~~A code job that moves a ref other than its own branch (`git update-ref refs/heads/main`) fails with the ref named, with no verifier and no push; another job's `reef/` branch moving doesn't fail it.~~ Retired: the sandbox refuses the write, so no ref moves; replaced by `jobs.67`.
- `jobs.29` The verifier has no edit tools and can't commit, branch or tag; a check may write in its checkout.
- `jobs.118` With no `check` in the brief the verifier is told to find the repo's own tests, and those it lists are the job's checks, each once, with the exit codes our code read; `done` when all exit 0.
- `jobs.119` A listed test that exited non-zero fails the job though the verifier says pass, also when a later run of it passed; a listed command that never ran, or whose exit code is not the tests' own (a pipe, `||`, `;` or `&`), or a pass that doesn't say what it ran, blocks it.
- `jobs.120` A repo with no tests (`none`) is judged on the acceptance lines and has no checks.

- `jobs.54` A code job whose branch is still at its base (it committed nothing) fails with "committed nothing: …": no verifier, no push.

## Pushing

- `jobs.30` Nothing is pushed before the verifier passes; then `reef/<id>` is pushed once, at the verified sha, to the URL taken at start, hooks off, past a failing `pre-push` hook and a planted `pushurl`.
- `jobs.31` A branch that moved after the verifier is not pushed, and `jobs` says why.
- `jobs.92` A chat reply of a run that started a code job, and doesn't say where the work goes, ends with a line that does: a draft PR on GitHub or Azure DevOps, a pushed branch on another remote, a branch that stays when the repo has none, also when the reply promised a PR. Jobs in repos with different remotes add no line.
- `jobs.32` A GitHub remote gets a draft PR from `gh`, an Azure DevOps one from `az repos pr create --draft`, titled and described from the goal, verdict and the brief's checks only (not the tests a verifier found), into the brief's `ref` when the remote has that branch, else the remote's default branch; another remote gives "pushed, no PR"; a PR that fails gives "pushed, PR not opened: …", one Reef can't look up "pushed, PR not checked: …"; a push that fails gives "not pushed: …".
- `jobs.33` A follow-up on a pushed job is verified again, its verifier told every follow-up's words so far after the brief, oldest first, the later winning, and pushes the same branch; no second PR is opened, and when Reef can't look the open PR up it opens none, keeps the job's and says why.
- `jobs.100` A follow-up on a job whose PR was merged or closed opens a new draft PR for what it commits and shows its URL; when that one can't be opened, the job links no PR and says why; when it commits nothing, the job keeps its PR.
- `jobs.101` A PR made just before a Stop is the one a follow-up updates and shows: one PR, no second create. A PR that was made though the call that asked for it failed is the job's too.
- `jobs.53` The draft PR's URL is stored as soon as `gh` or `az` returns it, before the job ends, not with the end that a stop or a quit skips.
- `jobs.34` The GitHub account is the remote's owner when that is a `gh` account, else the active one.

## Cards

- `jobs.37` After an outside read, a code `start` is a start card and starts nothing; the click starts one job, however many clicks; an explore `start` is never a card and runs, even in the card's repo.

## Explore

- `jobs.35` An explore job reads the repo folder as it is, with no edit tools and every write denied: no file changes, no branch or worktree, no verifier, no push.
- `jobs.36` `follow_up` on an explore job resumes its session.

## Sessions

- `jobs.38` A new session's `<known>` lists the jobs that still hold a worktree, one line each: id, kind, repo, state, goal.

## Cleanup

- `jobs.39` The nightly tidy removes a job's folder 3 days after the job last ended and keeps its branch; a done job's branch the owner deleted stays deleted.
- `jobs.83` Each start removes the job and `<id>-artifacts` folders of jobs that are gone, such as a deleted bot's, and keeps their branches; it removes the `reef-verify-<id>-*` checkouts in the temp folder of jobs this home has, one cut off in its verifier too, and leaves those of any other id.
- `jobs.112` A follow-up that writes no file names none, though reefd died before the last run's folder was removed.
- `jobs.113` Each start removes the job logs (`jobs/<id>.log`) that no job row names, and no other file.
- `jobs.84` Deleting a bot removes its jobs' logs (`jobs/<id>.log`) and no other bot's.
- `jobs.86` The nightly tidy removes a job's folder without holding up `Stop`: while a removal is slow, stopping a job returns at once.
- `jobs.87` A job its bot's switches no longer allow, such as with Coding turned off, ends failed with why and runs no session: when it leaves the queue, and when it was interrupted by a reefd restart while its session worked.
- `jobs.40` Deleting a bot stops its running jobs, removes their folders and its job rows; branches stay, and an explore job's repo folder is left alone.

## Files not saved

- `jobs.102` What a job leaves that becomes no artifact (in a subfolder, a link, a dotfile, a hard link, over 25 MB, over the artifact budget, or anything of a job the owner stopped, which makes no artifacts) is moved to `bots/<id>/not-saved/<job>-run<n>/`, not deleted, and named in the job's report, with that place, and in its detail. A folder with no file in it is not kept.
- `jobs.103` A follow-up that leaves a file of the same name keeps both, each under its run.
- `jobs.104` Files not saved stay over a restart, those of a stopped job reefd was killed under too, and the nightly tidy removes them 3 days after the job last ended.
- `jobs.105` A bot keeps at most 250 MB of files not saved: a file or folder that would pass it is deleted and named in the report.
- `jobs.106` Deleting a bot while its job runs moves what the job left to `deleted/`, with the bot's artifacts.
- `jobs.107` A job open in the side panel lists, for each run, the files not saved, with Show in Finder, which opens that run's folder.

## Sandbox

- `jobs.41` A job can't read the home (`~/.reef`), can't reach GitHub hosts, and can't write git's config or hooks or redirect its `.git`; it can use every tool in its own folder.
- `jobs.47` A job can't read the owner's SSH keys, `gh` or `az` login, git credentials or keychain, sees no GitHub token variable, and can't reach GitHub by ssh or git, or Azure DevOps by https (`make e2e-sandbox`).
- `jobs.55` A job's and a verifier's shell has none of the owner's shell aliases: `type ls` finds the program, whatever the owner's `.zshrc` aliases.
- `jobs.56` A job can't write `.claude/settings.json` or `.claude/settings.local.json` in its folder, by Bash or by Write; the folder's other files it can.
- `jobs.96` A code job's Write or Edit outside its folder and its files folder is refused by Reef, whatever the owner's own permission rules allow, also through a link; inside both it works.
- `jobs.98` A job can't change its clone's git config, hooks or `commondir`, or swap its `.git`.
- `jobs.99` What a job plants in its clone's `.git` can't bring in what its sandbox may not read: alternates, or a link in place of `objects`, a pack or its branch's ref, reach nothing outside the folder.
- `jobs.67` ~~A code job's sandbox refuses a write to any ref but its own branch, as the repo has them when its session starts, in any namespace (`refs/original/…`, `refs/pull/…`, `refs/bisect/…`), and to the `reef/<id>` branch, lock and worktree folder of every other job of the repo, in any state, a queued one with no branch yet too: `main` and those refs stay at their shas, no tag is made, and the job goes on to `done`; a Write of a ref file is refused by its rules; the owner moving another job's `reef/` branch doesn't fail it. A repo whose `.git` is a file (a linked worktree) gets the same, at its common git folder. The job's own worktree folder is found by its name, so a `.git` the job replaced with a FIFO or a forged gitdir neither hangs the next session's spec nor unlocks another job's folder. Not covered: a ref or worktree made after the session starts, by a job not yet a row.~~ Retired: a job works in its own clone, so it has no ref or worktree of the owner's to write; replaced by `jobs.93`.
- `jobs.76` A code, explore or research job whose brief gives no dollars runs under the cost limit for its kind in Settings ($5, $2 and $1 at first); the brief's dollars win.
- `jobs.77` The verifier stops at the verifier cost limit in Settings ($2 at first).

## Screens

- `jobs.22` ~~A job-end run's reply carries a badge "Job N · <state>" for each job it took; the badge opens that job's dialog and shows the crab.~~ Retired: the badge opens the job in the side panel; replaced by `jobs.57`.
- `jobs.42` ~~Work › Jobs lists running and queued jobs, then the last 3 that ended, live; View all lists every job, newest first; a row opens the job dialog: goal, kind, repo, state, report, verdict, checks, PR link.~~ Retired: jobs are in the side panel's Now and Up next, with View all jobs; replaced by `panel.3`, `panel.5` and `jobs.58`.
- `jobs.43` ~~Stop in the job dialog stops a running job.~~ Retired: a job opens in the side panel; replaced by `jobs.58`.
- `jobs.44` ~~Settings › Coding agent sets the job and verifier models, refusing the same model for both, and lists the repos, each with Remove.~~ Retired: the page is Reef coding agent, repos are one-line rows; replaced by `settings.18`.
- `jobs.45` Profile's Coding choice saves and changes the bot's tools from its next run.
- `jobs.46` ~~The crab shows in Settings › Coding agent and in the job dialogs; a repo's icon colour is the same on every load.~~ Retired: the job dialog is gone; replaced by `jobs.58` and `settings.18`.
- `jobs.57` A job-end run's reply carries a badge "<goal> · <state>" with the crab for each job it took, the goal cut to one line; one stored before badges had the goal says "Coding job", "Explore job" or "Research job"; the badge opens that job in the side panel.
- `jobs.58` A job open in the side panel shows its state: queued (how many ahead), needs your answer (its question), failed (checks and verdict), stuck, stopped, or done (checks, verdict, the draft PR link, and Ran: time, cost, runs); Stop stops a queued or running job. There is no push card anywhere, and the crab never moves.
- `jobs.82` "View all jobs (n)" in the side panel counts every job of the bot and pages through `GET /api/bots/{bot}/jobs`; a job the snapshot lacks opens from the list.
- `jobs.61` A job card's title names its kind ("Code job" or "Research job"; an explore start is never a card), its icon is the crab, and its buttons are Start and Discard, with no Edit; Start starts the job, and the card ends as "Started: <goal>", on one line (Discard: "Discarded").
- `jobs.88` A job's time is its current run's: it counts from when the run left the queue, so neither the wait nor an earlier run is in it, and a restart that resumes the run goes on counting. A run stopped in the queue has no time: "Ran" then gives the runs before it, or is not shown when there were none.
- `jobs.89` A job open in the side panel names its model after its repo and kind ("payments-api · code · Sonnet"): what its latest run works on, whatever the setting says since, also when Reef restarts while that work is checked or pushed; for a queued job, what the setting says now. A job from before it was kept names none.
- `jobs.90` The report of a job stopped in the queue doesn't say how long its run took.
- `jobs.108` A job the bot stopped with `stop` has the report "No report from the job (the bot stopped it)…"; one the owner stopped with Stop says "the owner stopped it". So does one stopped while its work is checked or pushed: "… while its work was being checked".
- `jobs.62` A follow-up card to a research job is titled "More work for a research job" (a code job's says "coding job"), with the crab and that job's goal, and its buttons are Send and Discard; an ended one reads "Sent to: <goal>", or "Sent to the research job" when it was stored without the goal, and Discard ends it as "Discarded". One that failed shows its whole reason.
- `jobs.85` A job that failed after its session, such as on a check that exited non-zero, shows why in its detail and in the side panel ("Why"), beside the report it wrote.
- `jobs.115` An open page gets each phase of a code job, verifying and pushing, as its step.
- `jobs.116` A queued job's panel names its own kind's limit: 3 code jobs, or 2 explore and research jobs.
- `jobs.117` A job's report shows in the side panel as formatted text: headings, lists, to-do lists with their ticks, tables, code and links, with its own line breaks kept and no Markdown marks. A table wider than the panel scrolls sideways, with no word cut in two. An image in it is never loaded and raw HTML never becomes a page.
- `jobs.63` A job's badge sits centred in the chat column above its reply, as a brief's badge does, in the bot's own colour.
- `jobs.64` ~~Each start removes the worktrees of jobs that are gone, such as a deleted bot's, and keeps their branches.~~ Retired: a gone job's artifacts folder is removed too, so it no longer survives a start; replaced by `jobs.83`.
