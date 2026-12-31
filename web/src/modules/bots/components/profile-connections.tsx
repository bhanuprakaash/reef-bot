import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import {
  type Bot,
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
  ConnectionSigningIn,
} from "@/api.gen";
import { Button, ghostButton, link } from "@/components/button";
import { ConnectionList, ConnectionRow } from "@/components/connection-row";
import { Empty, NotLoaded } from "@/components/empty";
import { Icon } from "@/components/icons";
import { GitHubLogo, SlackLogo } from "@/components/logos";
import { PopupMenu } from "@/components/popup-menu";
import { connectionsKey } from "@/components/slack-status";
import { Switch } from "@/components/switch";
import { fieldBox, TextField } from "@/components/text-field";
import { getConnections, updateBot } from "@/lib/api-client";

// The words of a connection that isn't connected here, in the Settings row's colours; Settings
// says what to do about it.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionMissing]: { words: "Not signed in", tone: "text-ink-2" },
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-ink-2" },
  [ConnectionFailed]: { words: "Couldn't check Slack", tone: "text-del" },
};
const githubStates: Record<string, { words: string; tone: string }> = {
  [ConnectionMissing]: { words: "Not signed in", tone: "text-ink-2" },
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-ink-2" },
  [ConnectionFailed]: { words: "Couldn't check GitHub", tone: "text-del" },
};

// GitHub's groups of tools, by the name a bot keeps them under ("github:code").
const githubGroups = [
  ["code", "Code"],
  ["pulls", "Pull requests"],
  ["issues", "Issues"],
  ["ci", "CI"],
];

// ProfileConnections is what the bot may read: the Settings row of each connection with this bot's
// switch. A connection that isn't connected shows its state, with the way to Settings, beside a
// disabled switch.
export function ProfileConnections({
  bot,
  onSettings,
}: {
  bot: Bot;
  onSettings: (page: string) => void;
}) {
  const [search, setSearch] = useState("");
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: connectionsKey,
    queryFn: getConnections,
  });
  const update = useMutation({
    mutationFn: (connections: string[]) => updateBot(bot.id, { connections }),
  });
  const status = data?.find((c) => c.name === "slack")?.status;
  const state = status ? states[status] : undefined;
  const on = bot.connections.includes("slack");
  const github = data?.find((c) => c.name === "github");
  const githubState = github && githubStates[github.status];
  const githubOn = bot.connections.includes("github");
  const wanted = search.trim().toLowerCase();
  const shown = "slack".includes(wanted);
  const none = !shown && !"github".includes(wanted);
  const withoutGitHub = bot.connections.filter((c) => c !== "github" && !c.startsWith("github:"));
  const toggle = (name: string, next: boolean) =>
    update.mutate(next ? [...bot.connections, name] : bot.connections.filter((c) => c !== name));
  const signIn = (
    <button
      type="button"
      className={`${link} text-warn!`}
      onClick={() => onSettings("Connections")}
    >
      Sign in again
    </button>
  );
  const notHere = (words: string) => (
    <>
      <span>{words}</span>
      {" · "}
      <button type="button" className={link} onClick={() => onSettings("Connections")}>
        Open Settings
      </button>
    </>
  );
  if (error && !data)
    return (
      <NotLoaded what="the connections" error={error} busy={isFetching} onRetry={() => refetch()} />
    );
  return (
    <>
      <div className={`${fieldBox} mt-5 flex h-10 items-center gap-2 px-3 text-ink-2`}>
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
      {none && (
        <Empty
          icon="search"
          title={`No connection called "${search.trim()}"`}
          detail="Slack and GitHub are the ones Reef has."
        >
          <Button variant="secondary" onClick={() => setSearch("")}>
            Clear search
          </Button>
        </Empty>
      )}
      <ConnectionList>
        {shown && (
          <ConnectionRow
            name="Slack"
            logo={<SlackLogo size={20} />}
            reads="Channels, DMs, threads"
            state={
              status === ConnectionNeedsAuth
                ? signIn
                : status === ConnectionSigningIn
                  ? state?.words
                  : state
                    ? notHere(state.words)
                    : !status && "Checking…"
            }
            tone={state?.tone}
          >
            <Switch
              aria-label="Slack"
              checked={on}
              disabled={status !== ConnectionConnected}
              onChange={(next) => toggle("slack", next)}
            />
          </ConnectionRow>
        )}
        {!status && "github".includes(wanted) && (
          <ConnectionRow
            name="GitHub"
            logo={<GitHubLogo size={20} />}
            reads="Repos, PRs, issues, CI"
            state="Checking…"
          />
        )}
        {github && "github".includes(wanted) && (
          <ConnectionRow
            name="GitHub"
            logo={<GitHubLogo size={20} />}
            reads="Repos, PRs, issues, CI"
            state={
              github.status === ConnectionNeedsAuth
                ? signIn
                : github.status === ConnectionSigningIn
                  ? githubState?.words
                  : githubState && notHere(githubState.words)
            }
            tone={githubState?.tone}
          >
            {githubOn && (
              <GitHubAccess
                connections={bot.connections}
                connected={github.status === ConnectionConnected}
                onToggle={toggle}
              />
            )}
            <Switch
              aria-label="GitHub"
              checked={githubOn}
              disabled={github.status !== ConnectionConnected && !githubOn}
              onChange={(next) =>
                update.mutate(
                  next
                    ? [...withoutGitHub, "github", ...githubGroups.map(([id]) => `github:${id}`)]
                    : withoutGitHub,
                )
              }
            />
          </ConnectionRow>
        )}
      </ConnectionList>
      {update.error && (
        <p role="alert" className="mt-2 text-xs text-del">
          {update.error.message}
        </p>
      )}
    </>
  );
}

// GitHubAccess says how much of GitHub the bot may use, and its menu turns each part on or off.
// Signed out, a part can only be turned off.
function GitHubAccess({
  connections,
  connected,
  onToggle,
}: {
  connections: string[];
  connected: boolean;
  onToggle: (name: string, next: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  const items = githubGroups.map(([id, label]) => {
    const checked = connections.includes(`github:${id}`);
    return {
      label,
      checked,
      disabled: !connected && !checked,
      onSelect: () => onToggle(`github:${id}`, !checked),
    };
  });
  const on = items.filter((i) => i.checked).length;
  return (
    <span className="relative">
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={`${ghostButton} h-7! tabular-nums`}
      >
        {on === items.length ? "Full access" : on === 0 ? "No access" : `${on} of ${items.length}`}
        <Icon name="chevronDown" size={14} />
      </button>
      {open && (
        <PopupMenu
          label="What it may use on GitHub"
          items={items}
          onClose={() => setOpen(false)}
          className="top-8 right-0 w-44"
        />
      )}
    </span>
  );
}
