-- The row itself is what says a card applied without a click, so an Undo needs no new card state.
-- before and after stay NULL until the card is done: a card cut off by a crash has nothing to put
-- back.
CREATE TABLE undos (
  card_id   INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE,
  before    TEXT,
  after     TEXT,
  undone_at INTEGER
);
