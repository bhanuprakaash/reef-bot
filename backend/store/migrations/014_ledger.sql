-- The ledger is what a bot's briefs reported, per item: id is 'slack:<channel id>:<Message TS>' (or
-- gmail:…), status 'open' or 'resolved', the dates unix ms. A bot's delete takes its ledger with it.
CREATE TABLE ledger (
  bot_id         INTEGER NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
  id             TEXT    NOT NULL,
  summary        TEXT    NOT NULL,
  status         TEXT    NOT NULL,
  first_reported INTEGER NOT NULL,
  last_reported  INTEGER NOT NULL,
  PRIMARY KEY (bot_id, id)
);
