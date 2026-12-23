import type { CSSProperties } from "react";
import type { Bot } from "@/api.gen";
import { Creature, colourOf, colourVars } from "@/components/creature";

// A bot's exact colour, as a value and as the --bot variable the accents of its screens read.
export const botColour = (bot: Bot) => colourVars[colourOf(bot.look, bot.colour)];
export const botVars = (bot: Bot) => ({ "--bot": botColour(bot) }) as CSSProperties;

export function BotCreature({
  bot,
  size,
  still,
  follows,
}: {
  bot: Bot;
  size: number;
  still?: boolean;
  follows?: boolean;
}) {
  return (
    <Creature
      look={bot.look}
      colour={bot.colour}
      state={bot.running ? "working" : "idle"}
      still={still}
      follows={follows}
      size={size}
    />
  );
}
