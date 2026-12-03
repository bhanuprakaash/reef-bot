import type { Bot } from "@/api.gen";
import { BotCreature } from "@/modules/bots/components/bot-creature";

export function BotDrawer({ bot }: { bot: Bot }) {
  return (
    <aside
      aria-label="Bot"
      className="flex w-105 max-w-[50vw] flex-none flex-col items-center gap-3 border-l border-line bg-bg px-6 pt-8"
    >
      <BotCreature bot={bot} size={96} />
      <h2 className="text-[22px] font-normal tracking-tight">{bot.name}</h2>
    </aside>
  );
}
