-- A timer is a routine (the owner's schedule, made in Work or by a routine card) or a follow-up (a
-- one-off run a bot set for itself). schedule is a routine's 'daily HH:MM', 'weekdays HH:MM' or
-- 'every Nm' in its bot's zone, '' for a follow-up. next_run_at is unix ms of its next slot; a
-- follow-up's is NULL once it fired or was cancelled. A routine's name is its bot's own: set_routine
-- finds the routine by it. key and after_event are a follow-up's retry key and the newest event the
-- run that set it took, so a retried run finds it, as a card is found.
CREATE TABLE timers (
  id          INTEGER PRIMARY KEY,
  bot_id      INTEGER NOT NULL REFERENCES bots(id),
  kind        TEXT    NOT NULL CHECK (kind IN ('routine', 'followup')),
  name        TEXT    NOT NULL,
  prompt      TEXT    NOT NULL,
  schedule    TEXT    NOT NULL DEFAULT '',
  paused      INTEGER NOT NULL DEFAULT 0,
  next_run_at INTEGER,
  key         TEXT    NOT NULL DEFAULT '',
  after_event INTEGER REFERENCES events(id),
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);
CREATE UNIQUE INDEX timers_routine ON timers(bot_id, name COLLATE NOCASE) WHERE kind = 'routine';
CREATE INDEX timers_due ON timers(bot_id, next_run_at);
-- What a run worked: 'chat' (the owner's messages, with card outcomes) or 'timer' (one fire).
ALTER TABLE runs ADD COLUMN kind TEXT NOT NULL DEFAULT 'chat';
-- A timer run's row: label is its routine's or follow-up's name ('' for a chat reply), and brief is
-- JSON of what the chat draws around it (timer id and kind, the slot it was due, when it fired, the
-- sources it failed or half read, and why it couldn't run).
ALTER TABLE outbox ADD COLUMN label TEXT NOT NULL DEFAULT '';
ALTER TABLE outbox ADD COLUMN brief TEXT;
