-- How each timer's latest fire ended (told, quiet, skipped, failed or waiting) and when, for the
-- routine's row in the side panel. NULL until it first fires.
ALTER TABLE timers ADD COLUMN last_outcome TEXT;
ALTER TABLE timers ADD COLUMN last_outcome_at INTEGER;
