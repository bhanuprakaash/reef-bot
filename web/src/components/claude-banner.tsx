import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ClaudeMissing, ClaudeOld } from "@/api.gen";
import { secondaryButton } from "@/components/button";
import { claudeKey } from "@/components/claude-state";
import { Icon } from "@/components/icons";
import { getClaude, refreshClaude } from "@/lib/api-client";

// useClaudePaused is true while no run can start: `claude` is missing or below the minimum.
export function useClaudePaused() {
  const { data } = useQuery({ queryKey: claudeKey, queryFn: getClaude });
  return data?.problem === ClaudeMissing || data?.problem === ClaudeOld ? data.problem : "";
}

// The thin banner above a chat while runs are blocked; Check again asks reefd to look again.
export function ClaudeBanner() {
  const queryClient = useQueryClient();
  const problem = useClaudePaused();
  const check = useMutation({
    mutationFn: refreshClaude,
    onSuccess: (c) => queryClient.setQueryData(claudeKey, c),
  });
  if (!problem) return null;
  return (
    <>
      <div
        role="alert"
        className="flex h-10 flex-none items-center gap-2.5 rounded-xl border border-warn/25 bg-warn/8 pr-2.5 pl-3.5 text-[13px]"
      >
        <Icon name="clock" size={15} className="text-warn" />
        <span className="flex-1">
          Bots are paused: Claude Code {problem === ClaudeOld ? "is too old" : "isn't installed"}.
        </span>
        <button
          type="button"
          className={secondaryButton}
          disabled={check.isPending}
          onClick={() => check.mutate()}
        >
          Check again
        </button>
      </div>
      {check.error && (
        <p role="alert" className="px-3.5 text-xs text-danger">
          {check.error.message}
        </p>
      )}
    </>
  );
}
