-- started_at is when the job's current run left the queue: a follow-up starts it again, a restart
-- that resumes the run doesn't. NULL before the first run and on rows from before it was kept.
ALTER TABLE jobs ADD COLUMN started_at INTEGER;
