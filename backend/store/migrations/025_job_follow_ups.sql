-- The owner's words of each follow-up on a job, oldest first, as a JSON array: the verifier of a run
-- checks them with the brief.
ALTER TABLE jobs ADD COLUMN follow_ups TEXT NOT NULL DEFAULT '[]';
