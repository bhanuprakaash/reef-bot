CREATE TABLE bots (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT    NOT NULL,
  persona    TEXT    NOT NULL DEFAULT '',
  model      TEXT    NOT NULL DEFAULT 'sonnet',
  effort     TEXT    NOT NULL DEFAULT 'medium',
  created_at INTEGER NOT NULL
);

-- A run is open while ended_at is NULL. It ends committed (error NULL, one outbox row) or failed
-- (error set: 'stopped', 'interrupted' or why the engine failed).
CREATE TABLE runs (
  id         INTEGER PRIMARY KEY,
  bot_id     INTEGER NOT NULL REFERENCES bots(id),
  started_at INTEGER NOT NULL,
  ended_at   INTEGER,
  error      TEXT,
  CHECK (error IS NULL OR ended_at IS NOT NULL)
);
-- At most one open run per bot.
CREATE UNIQUE INDEX runs_open ON runs(bot_id) WHERE ended_at IS NULL;

-- An event's status is its run's: no run_id = pending, open run = running, committed run = done,
-- failed run = failed. It is derived on read, never stored.
CREATE TABLE events (
  id         INTEGER PRIMARY KEY,
  bot_id     INTEGER NOT NULL REFERENCES bots(id),
  source     TEXT    NOT NULL,           -- 'chat'
  source_id  TEXT    NOT NULL,           -- for chat, the client's message id
  payload    TEXT    NOT NULL,           -- JSON; chat: {"text": …}
  run_id     INTEGER REFERENCES runs(id),
  attempts   INTEGER NOT NULL DEFAULT 0, -- runs that took it
  created_at INTEGER NOT NULL,
  UNIQUE (bot_id, source, source_id)
);
CREATE INDEX events_run ON events(bot_id, run_id);

CREATE TABLE outbox (
  id         INTEGER PRIMARY KEY,
  bot_id     INTEGER NOT NULL REFERENCES bots(id),
  run_id     INTEGER NOT NULL UNIQUE REFERENCES runs(id),
  prompt     TEXT    NOT NULL,
  reply      TEXT    NOT NULL,
  meta       TEXT    NOT NULL,           -- JSON {"usd":…, "ms":…, "turns":…}
  created_at INTEGER NOT NULL
);

INSERT INTO bots (name, persona, created_at) VALUES ('Reef', 'You help the owner with whatever they ask, plainly and briefly.', CAST(unixepoch('subsec') * 1000 AS INTEGER));
