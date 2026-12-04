-- The connections a bot may use, as a JSON array of names (["slack"]). A new bot has none.
ALTER TABLE bots ADD COLUMN connections TEXT NOT NULL DEFAULT '[]';
