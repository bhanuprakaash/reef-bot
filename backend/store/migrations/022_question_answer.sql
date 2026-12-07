-- What the run answered beside its question: an answer to something else the owner asked in the
-- same message, or ''. It is the run's reply; the model's own closing text is dropped.
ALTER TABLE questions ADD COLUMN answer TEXT NOT NULL DEFAULT '';
