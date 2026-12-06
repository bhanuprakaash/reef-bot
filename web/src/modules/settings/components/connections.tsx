import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import {
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
} from "@/api.gen";
import { ConnectionCard } from "@/components/connection-card";
import { Icon } from "@/components/icons";
import { SlackLogo } from "@/components/logos";
import { connectionsKey } from "@/components/slack-status";
import { TextField } from "@/components/text-field";
import { getConnections, refreshConnections } from "@/lib/api-client";
import { Page } from "@/modules/settings/components/page";

// The card says what to do in Claude Code; the Profile line (slack-status.tsx) points here instead.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionConnected]: { words: "Connected", tone: "text-ok" },
  [ConnectionNeedsAuth]: { words: "Sign in again in Claude Code (/mcp)", tone: "text-warn" },
  [ConnectionMissing]: { words: "Not set up in Claude Code", tone: "text-muted" },
  [ConnectionFailed]: { words: "Couldn't reach Slack", tone: "text-del" },
};

// What bots can read, as cards in a grid that more connections join. Slack is borrowed from Claude
// Code, which keeps its sign-in.
export function Connections() {
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  const { data, error } = useQuery({ queryKey: connectionsKey, queryFn: getConnections });
  const check = useMutation({
    mutationFn: refreshConnections,
    onSuccess: (c) => queryClient.setQueryData(connectionsKey, c),
  });
  const slack = data?.find((c) => c.name === "slack");
  const state = slack && states[slack.status];
  const checking = check.isPending || (!data && !error);
  const shown = "slack".includes(search.trim().toLowerCase());
  return (
    <Page
      title="Connections"
      lead="What your bots can read. Anything that reaches other people still asks you first."
    >
      <div className="mt-5 flex h-9.5 items-center gap-2 rounded-lg bg-field px-3 text-label">
        <Icon name="search" />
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
            logo={<SlackLogo size={24} />}
            reads="Channels, DMs, threads"
            from="Borrowed from Claude"
          >
            <span
              className={`text-[12.5px] leading-snug ${checking ? "text-label" : state ? state.tone : "text-del"}`}
            >
              {checking ? "Checking…" : state ? state.words : "Couldn't check"}
            </span>
            {!checking && (
              <button
                type="button"
                aria-label="Check Slack again"
                onClick={() => check.mutate()}
                className="motion-state flex size-7 flex-none items-center justify-center rounded-lg text-label hover:bg-button hover:text-ink"
              >
                <Icon name="refresh" size={14} />
              </button>
            )}
          </ConnectionCard>
        )}
      </div>
      <p className="mt-3 text-[12.5px] text-hint">
        Borrowed connections sign in through Claude; Reef never holds the keys.
      </p>
      {(check.error ?? error) && (
        <p role="alert" className="mt-2 text-xs text-del">
          {(check.error ?? error)?.message}
        </p>
      )}
    </Page>
  );
}
