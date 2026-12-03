import type { Bot } from "@/api.gen";
import { BotCreature } from "@/modules/bots/components/bot-creature";

export function BotHeader({
  bot,
  open,
  onToggle,
}: {
  bot: Bot;
  open: boolean;
  onToggle: () => void;
}) {
  return (
    <header className="flex h-14 flex-none items-center px-4">
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className="flex items-center gap-2.5 rounded-full border border-line bg-card py-1 pr-4 pl-1.5 text-[15px] hover:bg-field"
      >
        <BotCreature bot={bot} size={32} />
        {bot.name}
      </button>
    </header>
  );
}
