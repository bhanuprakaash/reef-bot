-- Who or where a send card goes to, as the bot said it ("Sam Lee"), shown beside the channel id.
-- '' on a card made before this column.
ALTER TABLE cards ADD COLUMN label TEXT NOT NULL DEFAULT '';
