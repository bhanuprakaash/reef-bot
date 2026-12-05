-- The skills a timer's run is given: a JSON array of names from its bot's skills folder, put in the
-- run's first message.
ALTER TABLE timers ADD COLUMN skills TEXT NOT NULL DEFAULT '[]';
