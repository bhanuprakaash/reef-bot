import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { NavLink, useNavigate } from "react-router";
import type { Bot, Owner } from "@/api.gen";
import { Avatar } from "@/components/avatar";
import { iconButton, row, selectedRow } from "@/components/button";
import { Icon } from "@/components/icons";
import { Block, Lines, Placeholder } from "@/components/placeholder";
import { PlainText } from "@/components/plain-text";
import { PopupMenu } from "@/components/popup-menu";
import { ResizeHandle } from "@/components/resize-handle";
import { fieldBox } from "@/components/text-field";
import { Wave } from "@/components/wave";
import { said, setSidebarWidth, updateBot } from "@/lib/api-client";
import { BotCreature, botVars } from "@/modules/bots/components/bot-creature";
import { ChangeLook } from "@/modules/bots/components/change-look";
import { readSeen } from "@/utils/seen";
import { usualSidebarWidth } from "@/utils/sidebar-width";
import { stamp } from "@/utils/time";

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
          `flex h-14 items-center gap-2.5 px-2 ${isActive ? selectedRow : row}`
        }
      >
        {({ isActive }) => {
          const fresh = unread && !isActive;
          return (
            <>
              <BotCreature bot={bot} size={36} still />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex items-center gap-2">
                  <span
                    className={`min-w-0 flex-1 truncate text-body ${fresh || bot.needsYou ? "font-medium" : ""}`}
                  >
                    {bot.name}
                  </span>
                  <span className="flex flex-none items-center gap-2 text-meta text-ink-3 group-focus-within:opacity-0 group-hover:opacity-0">
                    {stamp(bot.lastActivity)}
                    {/* One dot, as two unexplained ones read as a fault. Waiting wins: it asks for something. */}
                    {(bot.needsYou || fresh) && (
                      <span
                        role="img"
                        aria-label={bot.needsYou ? "Needs you" : "Unread"}
                        className={`size-2 rounded-full ${bot.needsYou ? "bg-warn" : "bg-(--bot)"}`}
                      />
                    )}
                  </span>
                </span>
                <span className="flex items-center gap-2 text-ui">
                  {bot.running ? (
                    <span className="flex flex-1 items-center gap-1.5 text-ink-2">
                      <Wave small />
                      Working
                    </span>
                  ) : (
                    <span
                      className={`min-w-0 flex-1 truncate ${fresh || bot.needsYou ? "text-ink" : "text-ink-2"}`}
                    >
                      {bot.preview ? <PlainText text={bot.preview} /> : "No messages yet"}
                    </span>
                  )}
                </span>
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
        className={`${iconButton} absolute top-2 right-1.5 size-6 opacity-0 hover:bg-s5 aria-expanded:opacity-100 group-focus-within:opacity-100 group-hover:opacity-100`}
      >
        <Icon name="more" />
      </button>
      {menu && (
        <PopupMenu
          label={`${bot.name} menu`}
          onClose={() => setMenu(false)}
          className="top-8 right-1.5 w-45"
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
        <p role="alert" className="px-2 text-ui text-del">
          {pin.error.message}
        </p>
      )}
      {looking && <ChangeLook bot={bot} onClose={() => setLooking(false)} />}
    </div>
  );
}

const shapes = [
  ["w-[56%]", "w-[84%]"],
  ["w-[38%]", "w-[62%]"],
  ["w-[44%]", "w-[70%]"],
  ["w-[52%]", "w-[88%]"],
  ["w-[40%]", "w-[74%]"],
];

function Loading() {
  return (
    <Placeholder label="Loading bots" className="flex flex-col gap-0.5">
      {shapes.map(([name, detail]) => (
        <span key={name} className="flex h-14 items-center gap-2.5 px-2">
          <Block className="size-9 rounded-full" />
          <Lines name={name} detail={detail} />
        </span>
      ))}
    </Placeholder>
  );
}

// Sidebar lists the bots; with bots undefined the list has not arrived yet.
export function Sidebar({
  bots,
  ownerName,
  ownerAvatar,
  startWidth,
  onNew,
  onSettings,
}: {
  bots?: Bot[];
  ownerName: string;
  ownerAvatar: string;
  startWidth: number; // as the owner left it; 0 for the usual one
  onNew: () => void;
  onSettings: () => void;
}) {
  const [query, setQuery] = useState("");
  const [width, setWidth] = useState(startWidth || usualSidebarWidth);
  const queryClient = useQueryClient();
  // One at a time, so the last width dragged to is the one kept.
  const keep = useMutation({
    scope: { id: "sidebar" },
    mutationFn: (px: number) => setSidebarWidth(px),
    onMutate: (px) => {
      queryClient.setQueryData<Owner>(["owner"], (was) => was && { ...was, sidebarWidth: px });
    },
  });
  const shown = (bots ?? []).filter((b) =>
    b.name.toLowerCase().includes(query.trim().toLowerCase()),
  );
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
      style={{ width }}
      className="relative flex max-w-[45vw] flex-none flex-col border-r border-line bg-s0 px-2 py-3"
    >
      <ResizeHandle width={width} onWidth={setWidth} onDone={keep.mutate} />
      {/* The window's traffic lights sit in this row, over the space before the button. */}
      <div data-tauri-drag-region className="flex h-8 flex-none items-center pr-0.5 pl-2">
        <div data-tauri-drag-region className="w-16 flex-none self-stretch" />
        <button
          type="button"
          aria-label="New bot"
          onClick={onNew}
          className={`${iconButton} ml-auto size-7`}
        >
          <Icon name="plus" />
        </button>
      </div>
      <label
        className={`${fieldBox} my-2 flex h-8 flex-none items-center gap-2 px-1.75 text-ui text-ink-2`}
      >
        <Icon name="search" size={14} />
        <input
          aria-label="Search bots"
          placeholder="Search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          className="min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-ink-3"
        />
      </label>
      <div className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto">
        {!bots && <Loading />}
        {rows.map((bot) => (
          <Row key={bot.id} bot={bot} />
        ))}
        {bots && rows.length === 0 && query.trim() && (
          <p className="wrap-anywhere px-2 py-1 text-ui text-ink-2">
            No bot called "{query.trim()}".
          </p>
        )}
      </div>
      {keep.error && (
        <p role="alert" className="px-2 py-1 text-ui text-del">
          {said(keep.error)}
        </p>
      )}
      <div className="flex h-10 flex-none items-center gap-2 pr-0.5 pl-2">
        <Avatar name={ownerAvatar} size={28} />
        <span className="min-w-0 flex-1 truncate text-body">{ownerName}</span>
        <button
          type="button"
          aria-label="Settings"
          onClick={onSettings}
          className={`${iconButton} size-7`}
        >
          <Icon name="gear" />
        </button>
      </div>
    </nav>
  );
}
