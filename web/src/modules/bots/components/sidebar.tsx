import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { NavLink, useNavigate } from "react-router";
import { type Bot, MostPinned, type Owner } from "@/api.gen";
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

// A brief or a failed routine run landed since the owner last had the bot's chat open.
const unread = (bot: Bot) => bot.lastBrief > readSeen(bot.id);

// One dot, as two unexplained ones read as a fault. Waiting wins: it asks for something.
function Dot({ bot }: { bot: Bot }) {
  return (
    <span
      role="img"
      aria-label={bot.needsYou ? "Needs you" : "Unread"}
      className={`size-2 rounded-full ${bot.needsYou ? "bg-warn" : "bg-ink"}`}
    />
  );
}

// The menu is wider than a tile, and what scrolls the sidebar cuts what sticks out at its sides.
const tileMenus = ["left-0", "left-1/2 -translate-x-1/2", "right-0"];

// Item is a bot in the sidebar: its link (children) with the ⋯ button in the corner and its menu.
// tileAt is a tile's place among the pinned ones; a row has none. full is whether no more bots can be
// pinned.
function Item({
  bot,
  tileAt,
  full,
  children,
}: {
  bot: Bot;
  tileAt?: number;
  full?: boolean;
  children: ReactNode;
}) {
  const [menu, setMenu] = useState(false);
  const [looking, setLooking] = useState(false);
  const navigate = useNavigate();
  const tile = tileAt !== undefined;
  const pinned = bot.pinnedAt != null;
  const pin = useMutation({ mutationFn: () => updateBot(bot.id, { pinned: !pinned }) });
  return (
    <>
      {/* biome-ignore lint/a11y/noStaticElementInteractions: the right-click menu is the mouse's way to the ⋯ button, which the keyboard has */}
      <div
        className="group relative min-w-0"
        style={botVars(bot)}
        onContextMenu={(e) => {
          e.preventDefault();
          setMenu(true);
        }}
      >
        {children}
        {/* On a tile it lies over the creature at the narrowest width, so it has a ground of its own. */}
        <button
          type="button"
          aria-label={`More for ${bot.name}`}
          aria-haspopup="menu"
          aria-expanded={menu}
          onClick={() => setMenu(!menu)}
          className={`${iconButton} absolute top-2 right-1.5 size-6 opacity-0 hover:bg-s5 aria-expanded:opacity-100 group-focus-within:opacity-100 group-hover:opacity-100 ${tile ? "bg-s3" : ""}`}
        >
          <Icon name="more" />
        </button>
        {menu && (
          <PopupMenu
            label={`${bot.name} menu`}
            onClose={() => setMenu(false)}
            className={`top-8 w-45 ${tile ? tileMenus[tileAt % 3] : "right-1.5"}`}
            items={[
              {
                label: pinned ? "Unpin" : full ? `Up to ${MostPinned} pins` : "Pin to the top",
                icon: "pin",
                disabled: !pinned && full,
                onSelect: () => pin.mutate(),
              },
              {
                label: "Open profile",
                icon: "user",
                onSelect: () => navigate(`/bots/${bot.id}/profile`),
              },
              { label: "Change look", icon: "pencil", onSelect: () => setLooking(true) },
            ]}
          />
        )}
        {looking && <ChangeLook bot={bot} onClose={() => setLooking(false)} />}
      </div>
      {pin.error && (
        <p role="alert" className={`px-2 text-ui text-del ${tile ? "order-last col-span-3" : ""}`}>
          {pin.error.message}
        </p>
      )}
    </>
  );
}

// Tile is a pinned bot: its creature, large, over its name. at is its place among the pinned ones,
// three to a line.
function Tile({ bot, at }: { bot: Bot; at: number }) {
  return (
    <Item bot={bot} tileAt={at}>
      <NavLink
        to={`/bots/${bot.id}`}
        title={bot.name}
        // At the narrowest, with a scrollbar, a tile is narrower than its creature.
        className={({ isActive }) =>
          `flex h-26 flex-col items-center justify-center gap-1 [&>svg]:max-w-full ${isActive ? selectedRow : row}`
        }
      >
        {({ isActive }) => {
          const fresh = unread(bot) && !isActive;
          return (
            <>
              <BotCreature bot={bot} size={64} still />
              <span
                dir="auto"
                className={`w-full truncate px-1.5 text-center text-ui ${fresh || bot.needsYou ? "font-medium" : ""}`}
              >
                {bot.name}
              </span>
              <span className="absolute top-2 right-2 flex group-focus-within:opacity-0 group-hover:opacity-0">
                {bot.needsYou || fresh ? <Dot bot={bot} /> : bot.running && <Wave small />}
              </span>
            </>
          );
        }}
      </NavLink>
    </Item>
  );
}

function Row({ bot, full }: { bot: Bot; full: boolean }) {
  return (
    <Item bot={bot} full={full}>
      <NavLink
        to={`/bots/${bot.id}`}
        className={({ isActive }) =>
          `flex h-14 items-center gap-2.5 px-2 ${isActive ? selectedRow : row}`
        }
      >
        {({ isActive }) => {
          const fresh = unread(bot) && !isActive;
          return (
            <>
              <BotCreature bot={bot} size={36} still />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex items-center gap-2">
                  <span
                    dir="auto"
                    className={`min-w-0 flex-1 truncate text-left text-body ${fresh || bot.needsYou ? "font-medium" : ""}`}
                  >
                    {bot.name}
                  </span>
                  <span className="flex flex-none items-center gap-2 text-meta text-ink-3 group-focus-within:opacity-0 group-hover:opacity-0">
                    {stamp(bot.lastActivity)}
                    {(bot.needsYou || fresh) && <Dot bot={bot} />}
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
                      dir="auto"
                      className={`min-w-0 flex-1 truncate text-left ${fresh || bot.needsYou ? "text-ink" : "text-ink-2"}`}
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
    </Item>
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
  // Pinned bots are tiles above the rest, in the order they were pinned.
  const pinned = shown
    .filter((b) => b.pinnedAt != null)
    .sort((a, b) => (a.pinnedAt ?? 0) - (b.pinnedAt ?? 0));
  const rest = shown.filter((b) => b.pinnedAt == null);
  // Counted without the search, which may hide some.
  const full = (bots ?? []).filter((b) => b.pinnedAt != null).length >= MostPinned;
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
        {pinned.length > 0 && (
          <section aria-label="Pinned" className="mb-2 grid flex-none grid-cols-3 gap-1">
            {pinned.map((bot, i) => (
              <Tile key={bot.id} bot={bot} at={i} />
            ))}
          </section>
        )}
        {rest.map((bot) => (
          <Row key={bot.id} bot={bot} full={full} />
        ))}
        {bots && shown.length === 0 && query.trim() && (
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
