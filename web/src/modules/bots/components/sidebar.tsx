import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { NavLink, useNavigate } from "react-router";
import type { Bot } from "@/api.gen";
import { Avatar } from "@/components/avatar";
import { Icon } from "@/components/icons";
import { PopupMenu } from "@/components/popup-menu";
import { Wave } from "@/components/wave";
import { updateBot } from "@/lib/api-client";
import { BotCreature, botColour, botVars } from "@/modules/bots/components/bot-creature";
import { ChangeLook } from "@/modules/bots/components/change-look";
import { readSeen } from "@/utils/seen";
import { stamp } from "@/utils/time";

const focus =
  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-bot-sky";
const icon =
  "motion-state flex flex-none items-center justify-center rounded-lg text-ink-2 hover:text-ink";
const iconButton = `${icon} hover:bg-s3`;

function Row({ bot }: { bot: Bot }) {
  const [menu, setMenu] = useState(false);
  const [looking, setLooking] = useState(false);
  const navigate = useNavigate();
  const pinned = bot.pinnedAt != null;
  const pin = useMutation({ mutationFn: () => updateBot(bot.id, { pinned: !pinned }) });
  const profile = () => navigate(`/bots/${bot.id}/profile`);
  // A brief or a failed routine run landed since the owner last had the bot's chat open.
  const unread = bot.lastBrief > readSeen(bot.id);
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: the right-click menu is the mouse's way to the ⋯ button, which the keyboard has
    <div
      className="group relative"
      style={botVars(bot)}
      onContextMenu={(e) => {
        e.preventDefault();
        setMenu(true);
      }}
    >
      <NavLink
        to={`/bots/${bot.id}`}
        className={({ isActive }) =>
          `motion-state flex items-center gap-2.5 rounded-lg p-2 ${focus} ${isActive ? "bg-s3" : "hover:bg-s2"}`
        }
      >
        {({ isActive }) => {
          const fresh = unread && !isActive;
          return (
            <>
              <BotCreature bot={bot} size={36} still />
              <span className="flex min-w-0 flex-1 flex-col leading-[1.35]">
                <span className="flex items-center gap-2">
                  <span className={`min-w-0 flex-1 truncate ${fresh ? "font-medium" : ""}`}>
                    {bot.name}
                  </span>
                  <span className="flex flex-none items-center text-xs tabular-nums text-ink-3 group-focus-within:opacity-0 group-hover:opacity-0">
                    {fresh ? (
                      <span
                        role="img"
                        aria-label="Unread"
                        className="size-2 rounded-full bg-(--bot)"
                      />
                    ) : (
                      stamp(bot.lastActivity)
                    )}
                  </span>
                </span>
                {bot.running ? (
                  <span className="flex items-center gap-1.5 text-[13px] text-ink-2">
                    <Wave colour={botColour(bot)} small />
                    Working
                  </span>
                ) : (
                  <span className={`truncate text-[13px] ${fresh ? "text-ink" : "text-ink-2"}`}>
                    {bot.preview || "No messages yet"}
                  </span>
                )}
              </span>
            </>
          );
        }}
      </NavLink>
      <button
        type="button"
        aria-label={`More for ${bot.name}`}
        aria-haspopup="menu"
        aria-expanded={menu}
        onClick={() => setMenu(!menu)}
        className={`${icon} absolute top-2 right-2 size-5.5 opacity-0 hover:bg-s4 group-focus-within:opacity-100 group-hover:opacity-100 ${focus}`}
      >
        <Icon name="more" />
      </button>
      {menu && (
        <PopupMenu
          label={`${bot.name} menu`}
          onClose={() => setMenu(false)}
          className="top-11 right-1.5 w-45"
          items={[
            {
              label: pinned ? "Unpin" : "Pin to the top",
              icon: "pin",
              onSelect: () => pin.mutate(),
            },
            { label: "Open profile", icon: "user", onSelect: profile },
            { label: "Change look", icon: "pencil", onSelect: () => setLooking(true) },
          ]}
        />
      )}
      {pin.error && (
        <p role="alert" className="px-2.5 text-xs text-danger">
          {pin.error.message}
        </p>
      )}
      {looking && <ChangeLook bot={bot} onClose={() => setLooking(false)} />}
    </div>
  );
}

export function Sidebar({
  bots,
  ownerName,
  ownerAvatar,
  onNew,
  onSettings,
}: {
  bots: Bot[];
  ownerName: string;
  ownerAvatar: string;
  onNew: () => void;
  onSettings: () => void;
}) {
  const [query, setQuery] = useState("");
  const shown = bots.filter((b) => b.name.toLowerCase().includes(query.trim().toLowerCase()));
  // Pinned bots go above the rest, in the order they were pinned.
  const rows = [
    ...shown
      .filter((b) => b.pinnedAt != null)
      .sort((a, b) => (a.pinnedAt ?? 0) - (b.pinnedAt ?? 0)),
    ...shown.filter((b) => b.pinnedAt == null),
  ];
  return (
    <nav
      aria-label="Bots"
      className="flex w-68 flex-none flex-col border-r border-line bg-s0 px-2.5 pt-3 pb-3"
    >
      {/* The window's traffic lights sit in this row, over the space before the button. */}
      <div data-tauri-drag-region className="flex h-8 flex-none items-center px-1.5">
        <div data-tauri-drag-region className="w-16 flex-none self-stretch" />
        <button
          type="button"
          aria-label="New bot"
          onClick={onNew}
          className={`${iconButton} ml-auto size-7 ${focus}`}
        >
          <Icon name="plus" />
        </button>
      </div>
      <label className="motion-state mx-0.5 mt-2.5 mb-2 flex h-8.5 flex-none items-center gap-2 rounded-lg bg-s2 px-2.5 text-[13.5px] text-ink-2 focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-bot-sky">
        <Icon name="search" size={14} />
        <input
          aria-label="Search bots"
          placeholder="Search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-ink-3"
        />
      </label>
      <div className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto [scrollbar-width:thin]">
        {rows.map((bot) => (
          <Row key={bot.id} bot={bot} />
        ))}
        {rows.length === 0 && (
          <p className="px-2.5 py-1 text-[13px] text-ink-2">No bot called "{query.trim()}".</p>
        )}
      </div>
      <div className="flex h-10 flex-none items-center gap-2.5 px-2">
        <Avatar name={ownerAvatar} size={26} />
        <span className="min-w-0 flex-1 truncate">{ownerName}</span>
        <button
          type="button"
          aria-label="Settings"
          onClick={onSettings}
          className={`${iconButton} size-7 ${focus}`}
        >
          <Icon name="gear" />
        </button>
      </div>
    </nav>
  );
}
