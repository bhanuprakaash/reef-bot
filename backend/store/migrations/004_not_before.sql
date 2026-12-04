-- Unix ms. A pending event is not claimed before it: a run that hit a rate limit or a server error
-- put it back to wait. NULL = ready now.
ALTER TABLE events ADD COLUMN not_before INTEGER;
