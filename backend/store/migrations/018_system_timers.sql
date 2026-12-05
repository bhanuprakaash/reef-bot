-- A timer may be 'system': the nightly memory tidy, one for each bot, which no list or tool shows.
-- kind has a CHECK, so the table is rebuilt. Bookmarks cascade from timers and foreign keys are on
-- (PRAGMA foreign_keys does nothing inside a migration's transaction), so dropping timers would
-- delete them: they are set aside and put back.
CREATE TABLE bookmarks_kept AS SELECT timer_id, source, since, updated_at FROM bookmarks;
DROP TABLE bookmarks;
CREATE TABLE timers_new (
  id          INTEGER PRIMARY KEY,
  bot_id      INTEGER NOT NULL REFERENCES bots(id),
  kind        TEXT    NOT NULL CHECK (kind IN ('routine', 'followup', 'system')),
  name        TEXT    NOT NULL,
  prompt      TEXT    NOT NULL,
  schedule    TEXT    NOT NULL DEFAULT '',
  paused      INTEGER NOT NULL DEFAULT 0,
  next_run_at INTEGER,
  key         TEXT    NOT NULL DEFAULT '',
  after_event INTEGER REFERENCES events(id),
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  skills      TEXT    NOT NULL DEFAULT '[]'
);
INSERT INTO timers_new (id, bot_id, kind, name, prompt, schedule, paused, next_run_at, key,
  after_event, created_at, updated_at, skills)
  SELECT id, bot_id, kind, name, prompt, schedule, paused, next_run_at, key, after_event,
    created_at, updated_at, skills FROM timers;
DROP TABLE timers;
ALTER TABLE timers_new RENAME TO timers;
CREATE UNIQUE INDEX timers_routine ON timers(bot_id, name COLLATE NOCASE) WHERE kind = 'routine';
CREATE UNIQUE INDEX timers_system ON timers(bot_id) WHERE kind = 'system';
CREATE INDEX timers_due ON timers(bot_id, next_run_at);
CREATE TABLE bookmarks (
  timer_id   INTEGER NOT NULL REFERENCES timers(id) ON DELETE CASCADE,
  source     TEXT    NOT NULL,
  since      INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (timer_id, source)
);
INSERT INTO bookmarks SELECT timer_id, source, since, updated_at FROM bookmarks_kept;
DROP TABLE bookmarks_kept;
