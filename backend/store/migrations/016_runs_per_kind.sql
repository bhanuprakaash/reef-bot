-- At most one open run per bot and kind: a timer run works beside a chat run.
DROP INDEX runs_open;
CREATE UNIQUE INDEX runs_open ON runs(bot_id, kind) WHERE ended_at IS NULL;
