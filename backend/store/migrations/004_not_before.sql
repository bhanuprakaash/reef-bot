-- Unix ms. A pending event is not claimed before it: a run that hit a rate limit or a server error
-- put it back to wait. NULL = ready now.
ALTER TABLE events ADD COLUMN not_before INTEGER;
-- Server-error waits the event has had. They pick the next wait from Go's list and are not crash
-- tries: attempts counts only the runs a crash cut off.
ALTER TABLE events ADD COLUMN waits INTEGER NOT NULL DEFAULT 0;
