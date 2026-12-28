import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import {
  type Bot,
  CodingExplore,
  CodingOff,
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
  ConnectionSigningIn,
  type UpdateBot,
} from "@/api.gen";
import { Button, link } from "@/components/button";
import { connectionsKey } from "@/components/slack-status";
import { getConnections, updateBot } from "@/lib/api-client";

// A source a job uses that the bot can't use now. patch is the change that turns it on, missing when
// it is on already and only its sign-in is not. connection is the sign-in it needs, if any.
type Lack = { name: string; connection?: string; patch?: UpdateBot };

const groupNames: Record<string, string> = {
  "github:code": "GitHub code",
  "github:pulls": "GitHub pull requests",
  "github:issues": "GitHub issues",
  "github:ci": "GitHub CI",
};

// lacking is the sources of needs that are off for the bot, and those on that need a sign-in: GitHub
// once when it is off itself, else each of its groups that is. Turning GitHub on adds only the groups
// the job uses, and turning Coding on allows explore jobs alone: Code pushes draft PRs without asking.
function lacking(bot: Bot, needs: string[]): Lack[] {
  const has = (name: string) => bot.connections.includes(name);
  const out: Lack[] = [];
  if (needs.includes("slack")) {
    const patch = has("slack") ? undefined : { connections: [...bot.connections, "slack"] };
    out.push({ name: "Slack", connection: "slack", patch });
  }
  const groups = needs.filter((n) => n.startsWith("github:"));
  const missing = groups.filter((g) => !has(g));
  if (groups.length > 0 && !has("github")) {
    // Groups kept from before GitHub was turned off don't come back with it.
    const kept = bot.connections.filter((c) => !c.startsWith("github:"));
    const patch = { connections: [...kept, "github", ...groups] };
    out.push({ name: "GitHub", connection: "github", patch });
  } else if (groups.length > 0 && missing.length === 0) {
    out.push({ name: "GitHub", connection: "github" });
  } else {
    for (const g of missing) {
      const patch = { connections: [...bot.connections, g] };
      out.push({ name: groupNames[g] ?? g, connection: "github", patch });
    }
  }
  if (needs.includes("coding") && bot.coding === CodingOff) {
    out.push({ name: "Coding", patch: { coding: CodingExplore } });
  }
  if (needs.includes("web") && !bot.web) out.push({ name: "Web search", patch: { web: true } });
  return out;
}

// firstStep is what the owner does before a source that is off can be turned on here. The bot knows
// only that it is off and that the card turns it on, so the card has to say what comes before that.
const firstStep: Record<string, string> = {
  "Slack isn't set up in Claude Code": "Set it up in Claude Code",
  "Slack isn't signed in": "Sign in",
  "GitHub isn't signed in": "Sign in",
};

const slackOut: Record<string, string> = {
  [ConnectionMissing]: "Slack isn't set up in Claude Code",
  [ConnectionNeedsAuth]: "Slack isn't signed in",
  [ConnectionFailed]: "Couldn't reach Slack",
};
const githubOut: Record<string, string> = {
  [ConnectionMissing]: "GitHub isn't signed in",
  [ConnectionNeedsAuth]: "GitHub isn't signed in",
  [ConnectionSigningIn]: "GitHub is signing in…",
  [ConnectionFailed]: "Couldn't check GitHub",
};

// Needs says which sources a job uses that the bot can't use now: one that is off has Turn on, and one
// with no working sign-in has the way to Settings instead. It is nothing when the bot has them all.
export function Needs({
  bot,
  needs,
  onSettings,
}: {
  bot: Bot;
  needs: string[];
  onSettings: (page: string) => void;
}) {
  const lacks = lacking(bot, needs);
  const { data } = useQuery({
    queryKey: connectionsKey,
    queryFn: getConnections,
    enabled: lacks.some((l) => l.connection),
  });
  const turnOn = useMutation({
    mutationFn: ({ patch }: { name: string; patch: UpdateBot }) => updateBot(bot.id, patch),
  });
  // A patch holds every connection of the bot, so the next one waits until the bot shows the last.
  const busy = turnOn.isPending || turnOn.isSuccess;
  const shows = turnOn.isSuccess && !lacks.some((l) => l.patch && l.name === turnOn.variables.name);
  const { reset } = turnOn;
  useEffect(() => {
    if (shows) reset();
  }, [shows, reset]);
  const rows = lacks
    .map((l) => {
      const status = data?.find((c) => c.name === l.connection)?.status ?? "";
      const out = (l.connection === "slack" ? slackOut : githubOut)[status];
      const ready = !l.connection || status === ConnectionConnected;
      const off = `${l.name} ${l.name.endsWith("s") ? "are" : "is"} off`;
      const step = l.patch && out && firstStep[out];
      const words = step ? `${off}. ${step} first, then turn it on here.` : (out ?? off);
      return { ...l, ready, out, words };
    })
    // The groups of a GitHub that is signed out say so once.
    .filter((r, i, all) =>
      r.out ? all.findIndex((o) => o.out === r.out) === i : r.patch !== undefined,
    );
  if (rows.length === 0) return null;
  return (
    <ul
      aria-label="What this job needs"
      className="flex w-full flex-col rounded-lg border border-line text-ui"
    >
      {rows.map(({ name, patch, ready, out, words }) => (
        <li
          key={name}
          className="flex min-h-11 items-center gap-2 border-t border-line px-3 first:border-t-0"
        >
          <span className="min-w-0 flex-1 py-2 text-ink-2">{words}</span>
          {out ? (
            <button type="button" className={link} onClick={() => onSettings("Connections")}>
              Open Settings
            </button>
          ) : (
            patch && (
              <Button
                variant="secondary"
                aria-label={`Turn on ${name}`}
                className="h-7!"
                busy={busy && turnOn.variables?.name === name}
                disabled={busy || !ready}
                onClick={() => turnOn.mutate({ name, patch })}
              >
                Turn on
              </Button>
            )
          )}
        </li>
      ))}
      {turnOn.error && (
        <li role="alert" className="border-t border-line px-3 py-2 text-del">
          Couldn't turn it on: {turnOn.error.message}
        </li>
      )}
    </ul>
  );
}
