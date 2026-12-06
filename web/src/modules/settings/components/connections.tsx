import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
} from "@/api.gen";
import { SlackLogo } from "@/components/logos";
import { MoreMenu } from "@/components/more-menu";
import { connectionsKey } from "@/components/slack-status";
import { getConnections, refreshConnections } from "@/lib/api-client";
import { Page, Section } from "@/modules/settings/components/page";

// The tile says what to do in Claude Code; the Profile line (slack-status.tsx) points here instead.
const states: Record<string, { words: string; ok: boolean }> = {
  [ConnectionConnected]: { words: "Connected", ok: true },
  [ConnectionNeedsAuth]: { words: "Sign in again in Claude Code (/mcp)", ok: false },
  [ConnectionMissing]: { words: "Not set up: add Slack in Claude Code (/mcp)", ok: false },
  [ConnectionFailed]: { words: "Couldn't reach Slack", ok: false },
};

// What bots can read, as tiles in a grid that more connections join. Slack is borrowed from
// Claude Code, which keeps its sign-in.
export function Connections() {
  const queryClient = useQueryClient();
  const { data, error } = useQuery({ queryKey: connectionsKey, queryFn: getConnections });
  const check = useMutation({
    mutationFn: refreshConnections,
    onSuccess: (c) => queryClient.setQueryData(connectionsKey, c),
  });
  const slack = data?.find((c) => c.name === "slack");
  const state = slack && states[slack.status];
  return (
    <Page
      title="Connections"
      lead="What your bots can read. Anything that reaches other people still asks you first."
    >
      <Section
        label="Borrowed from Claude"
        note="Signed in through Claude; Reef never holds the keys"
      >
        <div className="grid grid-cols-[repeat(auto-fill,minmax(170px,1fr))] gap-3">
          <section
            aria-label="Slack"
            className="flex flex-col gap-3 rounded-2xl border border-line bg-well p-3.5"
          >
            <div className="flex items-start justify-between">
              <span className="flex size-11 items-center justify-center rounded-xl border border-line bg-box">
                <SlackLogo />
              </span>
              <MoreMenu
                label="More for Slack"
                items={[
                  {
                    label: "Check again",
                    disabled: check.isPending,
                    onSelect: () => check.mutate(),
                  },
                ]}
              />
            </div>
            <div className="flex flex-col leading-snug">
              <span className="text-sm">Slack</span>
              <span className="text-xs text-muted">Channels, DMs, threads</span>
            </div>
            <span
              className={`flex items-center gap-1.5 text-xs ${state ? (state.ok ? "text-ok" : "text-warn") : "text-muted"}`}
            >
              <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
              {state?.words ?? (error ? "Couldn't check" : "Checking…")}
            </span>
          </section>
        </div>
      </Section>
      {(check.error ?? error) && (
        <p role="alert" className="pl-1 text-xs text-del">
          {(check.error ?? error)?.message}
        </p>
      )}
    </Page>
  );
}
