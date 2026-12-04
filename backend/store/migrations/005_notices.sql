-- One row per memory or progress save, written when the tool saves. tool is the tool's name and file
-- the file it saved ('people.md', 'progress/p1.md'). The chat shows each after the message its run
-- answered.
CREATE TABLE notices (
  id         INTEGER PRIMARY KEY,
  run_id     INTEGER NOT NULL REFERENCES runs(id),
  tool       TEXT    NOT NULL,
  file       TEXT    NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX notices_run ON notices(run_id);
