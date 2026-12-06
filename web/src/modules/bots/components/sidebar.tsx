import { useState } from "react";
import { NavLink } from "react-router";
import type { Bot } from "@/api.gen";
import { Wave } from "@/components/wave";
import { BotCreature } from "@/modules/bots/components/bot-creature";
import { readSeen } from "@/utils/seen";

const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => word[0].toUpperCase())
    .join("");

const link = ({ isActive }: { isActive: boolean }) =>
  `outline-none ${isActive ? "bg-selected" : "hover:bg-field"}`;

const roundButton =
  "flex size-9 flex-none items-center justify-center rounded-full border border-line bg-composer text-ink";

function Icon({ d }: { d: string }) {
  return (
    <svg
      aria-hidden="true"
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
    >
      <path d={d} />
    </svg>
  );
}

// A brief or a failed routine run landed since the owner last had the bot's chat open.
function Unread({ bot, className }: { bot: Bot; className: string }) {
  return (
    bot.lastBrief > readSeen(bot.id) && (
      <span
        role="img"
        aria-label="Unread"
        className={`size-2 flex-none rounded-full bg-accent ${className}`}
      />
    )
  );
}

function Tile({ bot }: { bot: Bot }) {
  return (
    <NavLink
      to={`/bots/${bot.id}`}
      className={(state) =>
        `relative flex min-w-0 flex-col items-center gap-1 rounded-2xl px-1 pt-2.5 pb-2 ${link(state)}`
      }
    >
      {({ isActive }) => (
        <>
          <BotCreature bot={bot} size={64} still />
          <span className="w-full truncate text-center text-[13px]">{bot.name}</span>
          {!isActive && <Unread bot={bot} className="absolute top-2 right-2" />}
        </>
      )}
    </NavLink>
  );
}

function Row({ bot }: { bot: Bot }) {
  return (
    <NavLink
      to={`/bots/${bot.id}`}
      className={(state) => `flex items-center gap-3 rounded-xl p-2 ${link(state)}`}
    >
      {({ isActive }) => (
        <>
          <BotCreature bot={bot} size={40} still />
          <span className="min-w-0 flex-1 leading-[1.35]">
            <span className="block truncate text-sm">{bot.name}</span>
            <span className="flex items-center gap-1.5 text-[13px] text-muted">
              <span className="min-w-0 truncate">{bot.preview || "No messages yet"}</span>
              {bot.running && <Wave />}
            </span>
          </span>
          {!isActive && <Unread bot={bot} className="mr-1" />}
        </>
      )}
    </NavLink>
  );
}

export function Sidebar({
  bots,
  ownerName,
  onNew,
  onSettings,
}: {
  bots: Bot[];
  ownerName: string;
  onNew: () => void;
  onSettings: () => void;
}) {
  const [query, setQuery] = useState("");
  const shown = bots.filter((b) => b.name.toLowerCase().includes(query.toLowerCase()));
  const pinned = shown.filter((b) => b.pinnedAt != null);
  const rest = shown.filter((b) => b.pinnedAt == null);
  return (
    <nav
      aria-label="Bots"
      className="flex w-75 flex-none flex-col border-r border-line bg-card px-3 pt-3.5 pb-3"
    >
      {/* The window's traffic lights sit in this row, over the space before the buttons. */}
      <div data-tauri-drag-region className="flex h-11 flex-none items-center gap-2 px-1">
        <div data-tauri-drag-region className="w-16 flex-none self-stretch" />
        {/* Search is a round button until it has focus or text, then it widens into the field. */}
        <div className="relative ml-auto w-9 flex-none focus-within:flex-1 has-[input:not(:placeholder-shown)]:flex-1">
          <input
            aria-label="Search bots"
            placeholder="Search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className={`${roundButton} w-full px-0 text-sm focus:pr-3 focus:pl-8.5 not-placeholder-shown:pr-3 not-placeholder-shown:pl-8.5 outline-none placeholder:text-transparent focus:placeholder:text-muted`}
          />
          <span className="pointer-events-none absolute top-0 left-0 flex size-9 items-center justify-center">
            <Icon d="M10.5 17.5a7 7 0 1 0 0-14 7 7 0 0 0 0 14ZM20 20l-4.5-4.5" />
          </span>
        </div>
        <button type="button" aria-label="New bot" onClick={onNew} className={roundButton}>
          <Icon d="M12 5v14M5 12h14" />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto pt-3.5 pb-2 [scrollbar-width:thin]">
        {pinned.length > 0 && (
          <section aria-label="Pinned" className="mb-3 grid grid-cols-3 gap-1.5">
            {pinned.map((bot) => (
              <Tile key={bot.id} bot={bot} />
            ))}
          </section>
        )}
        <div className="flex flex-col gap-0.5">
          {rest.map((bot) => (
            <Row key={bot.id} bot={bot} />
          ))}
        </div>
      </div>
      <div className="flex flex-none items-center gap-2.5 border-t border-line px-1.5 py-2">
        <span
          aria-hidden="true"
          className="flex size-8 flex-none items-center justify-center rounded-full bg-selected text-xs text-muted"
        >
          {initials(ownerName)}
        </span>
        <span className="min-w-0 flex-1 truncate text-sm">{ownerName}</span>
        <button
          type="button"
          aria-label="Settings"
          onClick={onSettings}
          className="flex size-8 flex-none items-center justify-center rounded-full text-muted hover:bg-field hover:text-ink"
        >
          <svg
            aria-hidden="true"
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <circle cx="12" cy="12" r="3" />
            <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
          </svg>
        </button>
      </div>
    </nav>
  );
}
