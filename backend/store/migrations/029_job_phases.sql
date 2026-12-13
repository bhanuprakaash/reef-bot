-- phase is where a running code job is after its session: 'verifying' once its report is kept,
-- 'pushing' once the verifier passed verified_sha. NULL while the session works, and once the run
-- ends or stops, so a restart resumes at the phase and an old row reads as the session.
ALTER TABLE jobs ADD COLUMN phase TEXT;
-- verified_sha is the commit the verifier passed: the one the push takes after a restart.
ALTER TABLE jobs ADD COLUMN verified_sha TEXT;
-- A bot's jobs are read newest first.
CREATE INDEX jobs_bot_created ON jobs(bot_id, created_at DESC);
