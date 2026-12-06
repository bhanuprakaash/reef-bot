-- One row per setup question a run asked with the ask tool: the question, its options as a JSON
-- array, which question it is (n) and how many the bot plans (total). A run asks at most once. The
-- chat shows it after the run's reply, so a row whose run has no reply shows nowhere.
CREATE TABLE questions (
  id         INTEGER PRIMARY KEY,
  run_id     INTEGER NOT NULL UNIQUE REFERENCES runs(id),
  question   TEXT    NOT NULL,
  options    TEXT    NOT NULL,
  n          INTEGER NOT NULL,
  total      INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
