-- Whether the model session a committed run left has read outside content (Slack): a run resumed
-- from it starts with the flag set. NULL on a run that did not commit.
ALTER TABLE runs ADD COLUMN outside INTEGER;
