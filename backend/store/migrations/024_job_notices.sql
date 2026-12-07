-- A notice may be a job's end, not a run's: it has no run (run_id is null) and goes after the job's
-- end event. run_id is NOT NULL, so the table is rebuilt; nothing refers to it.
CREATE TABLE notices_new (
  id          INTEGER PRIMARY KEY,
  run_id      INTEGER REFERENCES runs(id),
  after_event INTEGER NOT NULL REFERENCES events(id),
  tool        TEXT    NOT NULL,
  file        TEXT    NOT NULL,
  created_at  INTEGER NOT NULL
);
INSERT INTO notices_new (id, run_id, after_event, tool, file, created_at)
  SELECT id, run_id, after_event, tool, file, created_at FROM notices;
DROP TABLE notices;
ALTER TABLE notices_new RENAME TO notices;
CREATE INDEX notices_run ON notices(run_id);
