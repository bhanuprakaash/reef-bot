-- What a bot may do with coding jobs: off (no job tools), explore or code (explore and code jobs).
ALTER TABLE bots ADD COLUMN coding TEXT NOT NULL DEFAULT 'off' CHECK (coding IN ('off', 'explore', 'code'));

-- The repos a job may work in, by the folder's name. Two folders may share a name.
CREATE TABLE repos (
  id         INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  path       TEXT    NOT NULL UNIQUE,
  created_at INTEGER NOT NULL
);

-- A coding job. start_key is what a retried run starts again (the owner's messages, the kind, the repo
-- and the goal). brief is the bot's brief as JSON; repo is the repo's path. A code job's worktree is
-- ~/.reef-worktrees/<id>, beside the home. ended_at is when the job last stopped working, NULL while
-- it works or waits.
-- remote is the push URL taken at start ('' for an explore job or a repo with no origin). verdict,
-- checks, verifier, push and pr are what the verifier and the push leave: pr is the draft PR's URL.
-- usd is what the job's own session has cost, as claude reports it (a resumed session reports its
-- total); verifier_usd is what its verifiers have cost, added at each run's end. Its cost is both.
CREATE TABLE jobs (
  id            TEXT    PRIMARY KEY,
  bot_id        INTEGER NOT NULL REFERENCES bots(id),
  start_key     TEXT    NOT NULL UNIQUE,
  kind          TEXT    NOT NULL,
  brief         TEXT    NOT NULL,
  repo          TEXT    NOT NULL,
  state         TEXT    NOT NULL,
  session_id    TEXT,
  branch        TEXT    NOT NULL,
  base          TEXT    NOT NULL,
  remote        TEXT    NOT NULL DEFAULT '',
  run_no        INTEGER NOT NULL DEFAULT 1,
  usd           REAL    NOT NULL DEFAULT 0,
  verifier_usd  REAL    NOT NULL DEFAULT 0,
  last_activity TEXT,
  report        TEXT,
  error         TEXT,
  verdict       TEXT,
  checks        TEXT,
  verifier      TEXT,
  push          TEXT,
  pr            TEXT,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  last_event_at INTEGER NOT NULL,
  ended_at      INTEGER
);
CREATE INDEX jobs_bot ON jobs(bot_id);

-- The jobs a run took, as the badge on its reply shows them: JSON [{"id":…,"state":…}], NULL for none.
ALTER TABLE outbox ADD COLUMN jobs TEXT;
