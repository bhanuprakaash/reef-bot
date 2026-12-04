-- A card is an action waiting for the owner's click. run_id is the run that proposed it and
-- after_event the newest owner message that run took, the one the chat shows the card after. key
-- is what a retried run proposes again (a send's kind, channel, thread and text; a memory or
-- persona change's old and new text, spaces aside), so the retry finds its card: events a run was
-- cut off from are taken by the next run, so a card is the retry's own when after_event is among
-- its events.
-- draft_id and draft_hash are the saved progress item a send's text came from, as it was when the
-- card was proposed. state is pending, answered, done, failed, stale, discarded, replaced or unsure.
-- final is what the click used.
CREATE TABLE cards (
  id          INTEGER PRIMARY KEY,
  bot_id      INTEGER NOT NULL REFERENCES bots(id),
  run_id      INTEGER NOT NULL REFERENCES runs(id),
  after_event INTEGER NOT NULL REFERENCES events(id),
  kind        TEXT    NOT NULL,
  key         TEXT    NOT NULL,
  channel     TEXT    NOT NULL DEFAULT '',
  reply_to    TEXT    NOT NULL DEFAULT '',
  text        TEXT    NOT NULL,
  final       TEXT,
  input       TEXT    NOT NULL DEFAULT '{}',
  draft_id    TEXT    NOT NULL DEFAULT '',
  draft_hash  TEXT    NOT NULL DEFAULT '',
  state       TEXT    NOT NULL CHECK (state IN
    ('pending', 'answered', 'done', 'failed', 'stale', 'discarded', 'replaced', 'unsure')),
  result      TEXT,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL,
  UNIQUE (bot_id, key, after_event)
);
CREATE INDEX cards_bot ON cards(bot_id, state);
