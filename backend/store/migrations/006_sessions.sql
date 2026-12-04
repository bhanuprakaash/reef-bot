-- What a committed run leaves for the next run to decide whether to resume its model session. All
-- NULL on a run that did not commit, so the next run starts a new session. call_tokens is the input
-- of the run's last model call, cache reads and writes included; local_date is YYYY-MM-DD in
-- timezone; files_seen is JSON {file: hash} of the memory the session had seen. The run's cost is in
-- outbox.meta.
ALTER TABLE runs ADD COLUMN session_id  TEXT;
ALTER TABLE runs ADD COLUMN call_tokens INTEGER;
ALTER TABLE runs ADD COLUMN local_date  TEXT;
ALTER TABLE runs ADD COLUMN timezone    TEXT;
ALTER TABLE runs ADD COLUMN files_seen  TEXT;
