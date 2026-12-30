-- The name Slack gives for a user or channel id, "#" first for a channel, as a bot's reads showed it.
-- The owner's send card shows it beside the bot's word, and the bot that sends may not be the bot that
-- read it.
CREATE TABLE slack_names (
  id   TEXT PRIMARY KEY,
  name TEXT NOT NULL
);
