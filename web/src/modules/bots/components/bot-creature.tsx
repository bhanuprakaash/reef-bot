import type { Bot } from "@/api.gen";
import { Creature } from "@/components/creature";

export function BotCreature({ bot, size, still }: { bot: Bot; size: number; still?: boolean }) {
  return (
    <Creature
      look={bot.look}
      colour={bot.colour}
      state={bot.running ? "working" : "idle"}
      still={still}
      size={size}
    />
  );
}
