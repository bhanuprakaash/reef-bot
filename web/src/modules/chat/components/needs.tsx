import { useMutation, useQuery } from "@tanstack/react-query";
import {
  type Bot,
  CodingExplore,
  CodingOff,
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

// lacking is the sources of needs that are off for the bot, and those on that need a sign-in, GitHub
// once. Turning GitHub on adds only the groups the job uses, and turning Coding on allows explore jobs
// alone: Code pushes draft PRs without asking.
function lacking(bot: Bot, needs: string[]): Lack[] {
  const has = (name: string) => bot.connections.includes(name);
  const out: Lack[] = [];
  if (needs.includes("slack")) {
    const patch = has("slack") ? undefined : { connections: [...bot.connections, "slack"] };
    out.push({ name: "Slack", connection: "slack", patch });
  }
  const groups = needs.filter((n) => n.startsWith("github:"));
  if (groups.length > 0) {
    const on = has("github");
    // Groups kept from before GitHub was turned off don't come back with it.
    const kept = on ? bot.connections : bot.connections.filter((c) => !c.startsWith("github"));
    const added = (on ? groups : ["github", ...groups]).filter((c) => !kept.includes(c));
    const patch = added.length > 0 ? { connections: [...kept, ...added] } : undefined;
    out.push({ name: "GitHub", connection: "github", patch });
  }
  if (needs.includes("coding") && bot.coding === CodingOff) {
    out.push({ name: "Coding", patch: { coding: CodingExplore } });
  }
  if (needs.includes("web") && !bot.web) out.push({ name: "Web search", patch: { web: true } });
  return out;
}

const signedOut: Record<string, (name: string) => string> = {
  [ConnectionMissing]: (name) =>
    name === "Slack" ? "Slack isn't set up in Claude Code" : `${name} isn't signed in`,
  [ConnectionNeedsAuth]: (name) => `${name} isn't signed in`,
  [ConnectionSigningIn]: (name) => `${name} is signing in…`,
  [ConnectionFailed]: (name) => `Couldn't reach ${name}`,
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
  const { data, isLoading } = useQuery({
    queryKey: connectionsKey,
    queryFn: getConnections,
    enabled: lacks.some((l) => l.connection),
  });
  const turnOn = useMutation({
    mutationFn: ({ patch }: { name: string; patch: UpdateBot }) => updateBot(bot.id, patch),
  });
  // A patch holds every connection of the bot, so the next one waits until the bot shows the last.
  const busy =
    turnOn.isPending ||
    (turnOn.isSuccess && lacks.some((l) => l.patch && l.name === turnOn.variables.name));
  const rows = lacks.flatMap((l) => {
    const status = data?.find((c) => c.name === l.connection)?.status;
    const out = l.connection && status && signedOut[status];
    return out || l.patch ? [{ ...l, out }] : [];
  });
  if (rows.length === 0) return null;
  return (
    <ul
      aria-label="What this job needs"
      className="flex w-full flex-col rounded-lg border border-line text-ui"
    >
      {rows.map(({ name, connection, patch, out }) => (
        <li
          key={name}
          className="flex min-h-11 items-center gap-2 border-t border-line px-3 first:border-t-0"
        >
          <span className="min-w-0 flex-1 text-ink-2">{out ? out(name) : `${name} is off`}</span>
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
                disabled={busy || (connection !== undefined && isLoading)}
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
