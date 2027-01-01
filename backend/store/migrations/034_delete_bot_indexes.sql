-- For each row deleted from events or runs, SQLite looks for the rows that point at it: without an
-- index on the pointing column it scans the whole table, and deleting an old bot held the write lock
-- past the busy timeout.
CREATE INDEX events_run_id ON events(run_id);
CREATE INDEX cards_run ON cards(run_id);
CREATE INDEX cards_after_event ON cards(after_event);
CREATE INDEX notices_after_event ON notices(after_event);
CREATE INDEX timers_after_event ON timers(after_event);
