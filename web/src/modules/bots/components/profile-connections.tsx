import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import {
  type Bot,
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
  ConnectionSigningIn,
  ConnectionUnavailable,
} from "@/api.gen";
import { ConnectionCard } from "@/components/connection-card";
import { Icon } from "@/components/icons";
import { GitHubLogo, GmailLogo, SlackLogo } from "@/components/logos";
import { connectionsKey } from "@/components/slack-status";
import { Switch } from "@/components/switch";
import { TextField } from "@/components/text-field";
import { getConnections, updateBot } from "@/lib/api-client";
import { expiry } from "@/utils/time";

const link = "underline underline-offset-3 hover:text-white";

// The words of a connection that isn't connected here, in the Settings card's colours; Settings
// says what to do about it.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionMissing]: { words: "Not set up in Claude Code", tone: "text-muted" },
  [ConnectionFailed]: { words: "Couldn't reach Slack", tone: "text-del" },
};
const githubStates: Record<string, { words: string; tone: string }> = {
  [ConnectionMissing]: { words: "Not signed in", tone: "text-muted" },
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-label" },
  [ConnectionFailed]: { words: "Couldn't check GitHub", tone: "text-del" },
};
const gmailStates: Record<string, { words: string; tone: string }> = {
  [ConnectionMissing]: { words: "Not signed in", tone: "text-muted" },
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-label" },
  [ConnectionFailed]: { words: "Couldn't check Gmail", tone: "text-del" },
  [ConnectionUnavailable]: { words: "Not set up in this build", tone: "text-muted" },
};

// GitHub's groups of tools, by the name a bot keeps them under ("github:code").
const githubGroups = [
  ["code", "Code"],
  ["pulls", "Pull requests"],
  ["issues", "Issues"],
  ["ci", "CI"],
];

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
  const github = data?.find((c) => c.name === "github");
  const githubState = github && githubStates[github.status];
  const githubOn = bot.connections.includes("github");
  const gmail = data?.find((c) => c.name === "gmail");
  const gmailState = gmail && gmailStates[gmail.status];
  const wanted = search.trim().toLowerCase();
  const shown = "slack".includes(wanted);
  const withoutGitHub = bot.connections.filter((c) => c !== "github" && !c.startsWith("github:"));
  const toggle = (name: string, next: boolean) =>
    update.mutate(next ? [...bot.connections, name] : bot.connections.filter((c) => c !== name));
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
        . Anything that reaches people still waits for your OK.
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
      <div className="mt-3 grid grid-cols-2 items-start gap-2.5">
        {shown && (
          <ConnectionCard
            name="Slack"
            logo={<SlackLogo size={22} />}
            detail="Borrowed from Claude"
            aside={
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
            }
          >
            <span className="flex flex-col items-start gap-1 text-[12.5px] leading-snug">
              <span className="text-label">Channels, DMs, threads</span>
              {status === ConnectionNeedsAuth ? (
                <button
                  type="button"
                  className={`${link} text-warn`}
                  onClick={() => onSettings("Connections")}
                >
                  Sign in again
                </button>
              ) : state ? (
                <span className={state.tone}>{state.words}</span>
              ) : !status ? (
                <span className="text-label">Checking…</span>
              ) : null}
            </span>
          </ConnectionCard>
        )}
        {github && "github".includes(wanted) && (
          <ConnectionCard
            name="GitHub"
            logo={<GitHubLogo size={22} />}
            detail="Provided by Reef"
            aside={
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
            }
          >
            <span className="flex flex-col items-start gap-1 text-[12.5px] leading-snug">
              <span className="text-label">Repos, PRs, issues, CI</span>
              {github.status === ConnectionNeedsAuth ? (
                <button
                  type="button"
                  className={`${link} text-warn`}
                  onClick={() => onSettings("Connections")}
                >
                  Sign in again
                </button>
              ) : githubState ? (
                <span className={githubState.tone}>{githubState.words}</span>
              ) : null}
            </span>
            {githubOn && (
              <ul className="flex flex-col rounded-lg bg-well px-3 py-1.5">
                {githubGroups.map(([id, name]) => (
                  <li key={id} className="flex items-center justify-between py-1.5 text-[13px]">
                    {name}
                    <Switch
                      aria-label={name}
                      checked={bot.connections.includes(`github:${id}`)}
                      disabled={
                        github.status !== ConnectionConnected &&
                        !bot.connections.includes(`github:${id}`)
                      }
                      onChange={(next) => toggle(`github:${id}`, next)}
                    />
                  </li>
                ))}
              </ul>
            )}
          </ConnectionCard>
        )}
        {gmail && "gmail".includes(wanted) && (
          <ConnectionCard
            name="Gmail"
            logo={<GmailLogo size={22} />}
            reads="Email: search and read"
            from="Provided by Reef"
          >
            {gmail.status === ConnectionNeedsAuth ? (
              <button
                type="button"
                className={`${link} text-[12.5px] text-warn`}
                onClick={() => onSettings("Connections")}
              >
                Sign in again
              </button>
            ) : gmail.status === ConnectionConnected ? (
              gmail.expires && (
                <span className="text-[12.5px] whitespace-nowrap text-label">
                  {expiry(gmail.expires)}
                </span>
              )
            ) : gmailState ? (
              <span className={`text-[12.5px] ${gmailState.tone}`}>{gmailState.words}</span>
            ) : null}
            <Switch
              aria-label="Gmail"
              checked={bot.connections.includes("gmail")}
              disabled={gmail.status !== ConnectionConnected && !bot.connections.includes("gmail")}
              onChange={(next) => toggle("gmail", next)}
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
