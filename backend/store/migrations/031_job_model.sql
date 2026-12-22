-- model is what the job's latest run works on: the setting can change after it. NULL before the first
-- run and on rows from before it was kept.
ALTER TABLE jobs ADD COLUMN model TEXT;
