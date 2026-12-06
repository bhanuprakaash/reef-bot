import { Link } from "react-router";
import type { Bot } from "@/api.gen";
import { Icon } from "@/components/icons";
import { BotCreature } from "@/modules/bots/components/bot-creature";

const focus =
  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-bot-sky";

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
      className="relative z-10 flex h-14 flex-none items-center justify-center bg-bg px-3"
    >
      <Link
        to={`/bots/${bot.id}/profile`}
        aria-label={`Open ${bot.name}'s profile`}
        className={`group motion-press flex h-9 items-center gap-2 rounded-full border border-button bg-card pr-3.5 pl-2 hover:bg-selected ${focus}`}
      >
        <BotCreature bot={bot} size={22} />
        <span className="text-[14.5px] font-medium">{bot.name}</span>
        <span
          data-arrow
          aria-hidden="true"
          className="motion-arrow -ml-2 flex max-w-0 -translate-x-1 overflow-hidden text-muted opacity-0 group-focus-visible:-ml-0.5 group-focus-visible:max-w-4 group-focus-visible:translate-x-0 group-focus-visible:opacity-100 group-hover:-ml-0.5 group-hover:max-w-4 group-hover:translate-x-0 group-hover:opacity-100"
        >
          <Icon name="arrowRight" size={14} />
        </span>
      </Link>
      <button
        type="button"
        aria-label={open ? "Hide side panel" : "Show side panel"}
        aria-expanded={open}
        onClick={onToggle}
        className={`motion-state absolute right-3 flex size-7.5 items-center justify-center rounded-lg text-muted hover:bg-tilebg hover:text-ink ${open ? "bg-tilebg text-ink" : ""} ${focus}`}
      >
        <Icon name="panel" />
      </button>
    </header>
  );
}
