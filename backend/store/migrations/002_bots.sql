ALTER TABLE bots ADD COLUMN look      TEXT NOT NULL DEFAULT 'jellyfish';
ALTER TABLE bots ADD COLUMN colour    TEXT NOT NULL DEFAULT 'orange';
-- Unix ms when pinned, NULL when not; pin order is pinned_at order.
ALTER TABLE bots ADD COLUMN pinned_at INTEGER;

-- The owner's name is the row 'owner_name', absent until set.
CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
