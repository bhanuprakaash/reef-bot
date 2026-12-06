import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import {
  type Bot,
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
} from "@/api.gen";
import { ConnectionCard } from "@/components/connection-card";
import { Icon } from "@/components/icons";
import { SlackLogo } from "@/components/logos";
import { connectionsKey } from "@/components/slack-status";
import { Switch } from "@/components/switch";
import { TextField } from "@/components/text-field";
import { getConnections, updateBot } from "@/lib/api-client";

const link = "underline underline-offset-3 hover:text-white";

// The words of a connection that isn't connected here, in the Settings card's colours; Settings
// says what to do about it.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionMissing]: { words: "Not set up in Claude Code", tone: "text-muted" },
  [ConnectionFailed]: { words: "Couldn't reach Slack", tone: "text-del" },
};

// ProfileConnections is what the bot may read: a Settings card for each connection with this bot's
// switch. A connection that isn't connected shows its state beside a disabled switch.
export function ProfileConnections({
  bot,
  onSettings,
}: {
  bot: Bot;
  onSettings: (page: string) => void;
}) {
  const [search, setSearch] = useState("");
  const { data } = useQuery({ queryKey: connectionsKey, queryFn: getConnections });
  const update = useMutation({
    mutationFn: (connections: string[]) => updateBot(bot.id, { connections }),
  });
  const status = data?.find((c) => c.name === "slack")?.status;
  const state = status && states[status];
  const on = bot.connections.includes("slack");
  const shown = "slack".includes(search.trim().toLowerCase());
  return (
    <>
      <p className="mt-4.5 mb-3.5 text-[13px] text-label">
        What {bot.name} may read. Sign-ins live in{" "}
        <button
          type="button"
          className={`${link} text-ink`}
          onClick={() => onSettings("Connections")}
        >
          Settings › Connections
        </button>
        . Slack sends still wait for your OK.
      </p>
      <div className="flex h-9.5 items-center gap-2 rounded-lg bg-card px-3 text-label">
        <Icon name="search" size={15} />
        <TextField
          size="bare"
          width="flex-1"
          aria-label="Search connections"
          placeholder="Search connections"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      </div>
      <div className="mt-3 grid grid-cols-2 gap-2.5">
        {shown && (
          <ConnectionCard
            name="Slack"
            logo={<SlackLogo size={22} />}
            reads="Channels, DMs, threads"
            from="Borrowed from Claude"
          >
            {status === ConnectionNeedsAuth ? (
              <button
                type="button"
                className={`${link} text-[12.5px] text-warn`}
                onClick={() => onSettings("Connections")}
              >
                Sign in again
              </button>
            ) : state ? (
              <span className={`text-[12.5px] ${state.tone}`}>{state.words}</span>
            ) : !status ? (
              <span className="text-[12.5px] text-label">Checking…</span>
            ) : null}
            <Switch
              aria-label="Slack"
              checked={on}
              disabled={status !== ConnectionConnected}
              onChange={(next) =>
                update.mutate(
                  next
                    ? [...bot.connections, "slack"]
                    : bot.connections.filter((c) => c !== "slack"),
                )
              }
            />
          </ConnectionCard>
        )}
      </div>
      {update.error && (
        <p role="alert" className="mt-2 text-[12.5px] text-del">
          {update.error.message}
        </p>
      )}
    </>
  );
}
