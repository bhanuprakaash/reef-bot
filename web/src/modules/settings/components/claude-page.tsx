import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ClaudeOld, ClaudeUnchecked } from "@/api.gen";
import { ClaudeProblem, claudeKey } from "@/components/claude-state";
import { ClaudeLogo } from "@/components/logos";
import { MoreMenu } from "@/components/more-menu";
import { Tag } from "@/components/settings-ui";
import { getClaude, refreshClaude } from "@/lib/api-client";
import { box, Page, RowText, row } from "@/modules/settings/components/page";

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
    <Page title="Claude" lead="Your bots think with Claude Code, signed in as you.">
      {claude && (
        <div className={box}>
          <div className={row}>
            <span className="flex size-11 flex-none items-center justify-center rounded-xl border border-line bg-box">
              <ClaudeLogo />
            </span>
            <RowText title="Claude Code" detail={sign} />
            {claude.problem ? (
              <Tag tone="warn">
                {claude.problem === ClaudeUnchecked ? "Couldn't check" : "Needs you"}
              </Tag>
            ) : (
              <Tag tone="ok">Ready</Tag>
            )}
            <MoreMenu
              label="More for Claude Code"
              items={[
                { label: "Check again", disabled: check.isPending, onSelect: () => check.mutate() },
              ]}
            />
          </div>
          <div className={row}>
            <span className="flex-1 text-sm text-muted">Version</span>
            <span className="flex flex-col items-end leading-snug">
              <span className="font-mono text-[13px]">{claude.version || "—"}</span>
              <span
                className={`text-xs ${claude.problem === ClaudeOld ? "text-warn" : "text-label"}`}
              >
                Needs {claude.minimum} or newer
              </span>
            </span>
          </div>
          <div className={row}>
            <span className="flex-1 text-sm text-muted">Path</span>
            <span className="truncate font-mono text-[13px]">{claude.path || "—"}</span>
          </div>
        </div>
      )}
      {claude && <ClaudeProblem claude={claude} />}
      {check.error && (
        <p role="alert" className="pl-1 text-xs text-del">
          {check.error.message}
        </p>
      )}
    </Page>
  );
}
