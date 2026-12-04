-- The hash of the system prompt a committed run sent. claude keeps a resumed session's first system
-- prompt and tools, so a run whose system prompt differs starts a new session.
ALTER TABLE runs ADD COLUMN system_hash TEXT;
