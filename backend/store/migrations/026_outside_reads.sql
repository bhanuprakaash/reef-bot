-- What a run's session read from outside (Slack, GitHub, a research job's report, a file a job made,
-- a web search), a JSON array; outside stays the yes/no. NULL for a run before it, whose session is
-- never resumed: the changed tool texts start a new one.
ALTER TABLE runs ADD COLUMN reads TEXT;
