import { useState } from "react";
import { NavLink } from "react-router";
import type { Bot } from "@/api.gen";
import { TextField } from "@/components/text-field";
import { Wave } from "@/components/wave";
import { BotCreature } from "@/modules/bots/components/bot-creature";

const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => word[0].toUpperCase())
    .join("");

const link = ({ isActive }: { isActive: boolean }) =>
  `outline-none ${isActive ? "bg-selected" : "hover:bg-field"}`;

function Tile({ bot }: { bot: Bot }) {
  return (
    <NavLink
      to={`/bots/${bot.id}`}
      className={(state) =>
        `flex flex-col items-center gap-1.5 rounded-xl px-1 py-3 ${link(state)}`
      }
    >
      <BotCreature bot={bot} size={64} still />
      <span className="w-full truncate text-center text-[13px]">{bot.name}</span>
    </NavLink>
  );
}

function Row({ bot }: { bot: Bot }) {
  return (
    <NavLink
      to={`/bots/${bot.id}`}
      className={(state) => `flex items-center gap-2.5 rounded-lg px-2 py-1.5 ${link(state)}`}
    >
      <BotCreature bot={bot} size={36} still />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[15px]">{bot.name}</span>
        <span className="flex items-center gap-1.5 text-[13px] text-muted">
          <span className="min-w-0 truncate">{bot.preview || "No messages yet"}</span>
          {bot.running && <Wave />}
        </span>
      </span>
    </NavLink>
  );
}

export function Sidebar({
  bots,
  ownerName,
  onNew,
}: {
  bots: Bot[];
  ownerName: string;
  onNew: () => void;
}) {
  const [query, setQuery] = useState("");
  const shown = bots.filter((b) => b.name.toLowerCase().includes(query.toLowerCase()));
  const pinned = shown.filter((b) => b.pinnedAt != null);
  const rest = shown.filter((b) => b.pinnedAt == null);
  return (
    <nav
      aria-label="Bots"
      className="flex w-65 flex-none flex-col border-r border-line bg-card pt-4 pb-3"
    >
      <div className="flex flex-none items-center gap-1 px-3">
        <TextField
          size="sm"
          aria-label="Search bots"
          placeholder="Search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <button
          type="button"
          aria-label="New bot"
          onClick={onNew}
          className="flex size-8 flex-none items-center justify-center rounded-control text-muted hover:text-ink"
        >
          <svg
            aria-hidden="true"
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinecap="round"
          >
            <path d="M12 4v16M4 12h16" />
          </svg>
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-2 pt-3 pb-2 [scrollbar-width:thin]">
        {pinned.length > 0 && (
          <section aria-label="Pinned" className="grid grid-cols-2 gap-1.5 pb-2">
            {pinned.map((bot) => (
              <Tile key={bot.id} bot={bot} />
            ))}
          </section>
        )}
        {rest.map((bot) => (
          <Row key={bot.id} bot={bot} />
        ))}
      </div>
      <div className="mt-2 flex flex-none items-center gap-2.5 border-t border-line px-4 pt-3">
        <span
          aria-hidden="true"
          className="flex size-7 flex-none items-center justify-center rounded-full bg-composer text-xs text-muted"
        >
          {initials(ownerName)}
        </span>
        <span className="min-w-0 truncate text-sm">{ownerName}</span>
      </div>
    </nav>
  );
}
