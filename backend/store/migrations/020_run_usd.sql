-- What each run cost, in USD, as claude reports it: chat, timer, tidy and send runs, failed ones
-- too. 'send' is a Send click's run, stored already ended. Runs from before this keep their
-- outbox row's cost.
ALTER TABLE runs ADD COLUMN usd REAL NOT NULL DEFAULT 0;
UPDATE runs SET usd = COALESCE((SELECT sum(meta->>'usd') FROM outbox WHERE run_id = runs.id), 0);
