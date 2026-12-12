-- What a chat run records so the next one can brief a resumed session, decide when it has grown
-- too much, and so a cold prompt cache shows. brief_mark is the bot's highest outbox id the run's
-- prompt was built from: a resumed run is told the briefs above it. base_tokens is the input of the
-- session's first model call, which the session's growth is measured from. The four counts are
-- what the run's model calls used in all, as claude reports them for the run, not for the session;
-- turn_no is the run's place in its session, from 1. All NULL before this, and on a run that never
-- started an engine.
ALTER TABLE runs ADD COLUMN brief_mark            INTEGER;
ALTER TABLE runs ADD COLUMN base_tokens           INTEGER;
ALTER TABLE runs ADD COLUMN input_tokens          INTEGER;
ALTER TABLE runs ADD COLUMN cache_read_tokens     INTEGER;
ALTER TABLE runs ADD COLUMN cache_creation_tokens INTEGER;
ALTER TABLE runs ADD COLUMN output_tokens         INTEGER;
ALTER TABLE runs ADD COLUMN turn_no               INTEGER;
-- Without this the first run resumed after the upgrade would be told every brief ever posted.
UPDATE runs SET brief_mark = (SELECT COALESCE(max(id), 0) FROM outbox WHERE outbox.bot_id = runs.bot_id) WHERE session_id IS NOT NULL;
