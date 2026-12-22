import { Link } from "react-router";
import type { Bot } from "@/api.gen";
import { iconButton } from "@/components/button";
import { Icon } from "@/components/icons";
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
      className="relative z-10 flex h-14 flex-none items-center justify-center bg-s0 px-14"
    >
      <Link
        to={`/bots/${bot.id}/profile`}
        aria-label={`Open ${bot.name}'s profile`}
        className={`group motion-press flex h-9 min-w-0 items-center gap-2 rounded-full border border-line-2 bg-s3 pr-3 pl-2 hover:bg-s4 active:bg-s5`}
      >
        <BotCreature bot={bot} size={22} />
        <span className="min-w-0 truncate text-sm font-medium">{bot.name}</span>
        <span
          data-arrow
          aria-hidden="true"
          className="motion-arrow -ml-2 flex max-w-0 flex-none -translate-x-1 overflow-hidden text-ink-2 opacity-0 group-focus-visible:-ml-0.5 group-focus-visible:max-w-4 group-focus-visible:translate-x-0 group-focus-visible:opacity-100 group-hover:-ml-0.5 group-hover:max-w-4 group-hover:translate-x-0 group-hover:opacity-100"
        >
          <Icon name="arrowRight" size={14} />
        </span>
      </Link>
      <button
        type="button"
        aria-label={open ? "Hide side panel" : "Show side panel"}
        aria-expanded={open}
        onClick={onToggle}
        className={`${iconButton} absolute right-3 size-8`}
      >
        <Icon name="panel" />
      </button>
    </header>
  );
}
