-- A bookmark is where a routine last read a source up to: since is unix ms. Per routine and source,
-- so one routine's clean read never moves past what another routine hasn't read. A routine's delete
-- takes its bookmarks with it.
CREATE TABLE bookmarks (
  timer_id   INTEGER NOT NULL REFERENCES timers(id) ON DELETE CASCADE,
  source     TEXT    NOT NULL,
  since      INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (timer_id, source)
);
