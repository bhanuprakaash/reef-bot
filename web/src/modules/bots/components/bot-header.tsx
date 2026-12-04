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
    <header
      data-tauri-drag-region
      className="relative z-10 flex h-16 flex-none items-center justify-center bg-bg"
    >
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className="flex items-center gap-2 rounded-full border border-line bg-card py-1.25 pr-4 pl-2 text-[15px] hover:bg-field"
      >
        <BotCreature bot={bot} size={26} />
        {bot.name}
      </button>
      <button
        type="button"
        aria-label="Bot panel"
        aria-expanded={open}
        onClick={onToggle}
        className={`absolute right-5 flex size-9 items-center justify-center rounded-full border border-line text-ink ${open ? "bg-selected" : "bg-card hover:bg-field"}`}
      >
        <svg
          aria-hidden="true"
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
        >
          <rect x="3" y="4" width="18" height="16" rx="3" />
          <path d="M15 4v16" />
        </svg>
      </button>
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-full h-6 bg-linear-to-b from-bg to-transparent"
      />
    </header>
  );
}
