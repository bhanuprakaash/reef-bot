-- Whether a bot may search the web in its own runs.
ALTER TABLE bots ADD COLUMN web INTEGER NOT NULL DEFAULT 0 CHECK (web IN (0, 1));
