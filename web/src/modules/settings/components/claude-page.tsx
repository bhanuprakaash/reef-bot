import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ClaudeOld, ClaudeUnchecked } from "@/api.gen";
import { claudeKey, claudeWhy } from "@/components/claude-state";
import { ClaudeLogo } from "@/components/logos";
import { MoreMenu } from "@/components/more-menu";
import { getClaude, refreshClaude } from "@/lib/api-client";
import {
  mono,
  Page,
  PageTile,
  Pill,
  Row,
  rows,
  Section,
  sub,
} from "@/modules/settings/components/page";

// The owner's Claude Code: signed in or not, its version against the one Reef needs, and where it
// is. Check again asks reefd to look again, after the owner fixed something in Terminal.
export function ClaudePage() {
  const queryClient = useQueryClient();
  const { data: claude } = useQuery({ queryKey: claudeKey, queryFn: getClaude });
  const check = useMutation({
    mutationFn: refreshClaude,
    onSuccess: (c) => queryClient.setQueryData(claudeKey, c),
  });
  const sign = claude?.signedIn
    ? ["Signed in", claude.method].filter(Boolean).join(" · ")
    : claude?.problem === ClaudeUnchecked
      ? "Sign-in not checked"
      : claude?.path
        ? "Signed out"
        : "Not installed";
  return (
    <Page
      title="Claude"
      lead="Your bots think with Claude Code, signed in as you."
      tile={
        <PageTile>
          <ClaudeLogo size={30} />
        </PageTile>
      }
      pill={
        claude &&
        (claude.problem ? (
          <Pill tone="warn">
            {claude.problem === ClaudeUnchecked ? "Couldn't check" : "Needs you"}
          </Pill>
        ) : (
          <Pill tone="ok">Ready</Pill>
        ))
      }
      action={
        <MoreMenu
          label="More for Claude Code"
          items={[
            { label: "Check again", disabled: check.isPending, onSelect: () => check.mutate() },
          ]}
        />
      }
    >
      {claude && (
        <Section label="Claude Code">
          <div className={rows}>
            <Row label="Sign-in">{sign}</Row>
            <Row label="Version">
              <span className={`${mono} ${claude.problem === ClaudeOld ? "text-warn" : ""}`}>
                {claude.version || "—"}
              </span>
              <span className={sub}>Needs {claude.minimum} or newer</span>
            </Row>
            <Row label="Path">
              <span className={`${mono} truncate`}>{claude.path || "—"}</span>
            </Row>
          </div>
        </Section>
      )}
      {claude?.problem && (
        <div
          role="alert"
          className="mt-3.5 flex flex-col gap-1 rounded-xl border border-warn/20 bg-warn/6 px-3.5 py-3 text-[13px]"
        >
          <p className="text-warn">{claudeWhy(claude)}</p>
          <p>
            Run <code className="font-mono">{claude.fix}</code> in Terminal, then Check again.
            {claude.problem !== ClaudeUnchecked && " Bots stay paused until then."}
          </p>
        </div>
      )}
      {check.error && (
        <p role="alert" className="mt-2 text-xs text-del">
          {check.error.message}
        </p>
      )}
    </Page>
  );
}
