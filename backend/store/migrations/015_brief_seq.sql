-- Where a brief sorts in the chat: just after its bot's newest event when it was written.
-- NULL = after the newest event of its own run, as every reply sorts.
ALTER TABLE outbox ADD COLUMN seq REAL;
