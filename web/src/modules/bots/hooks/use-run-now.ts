import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import type { Timer } from "@/api.gen";
import { runRoutine } from "@/lib/api-client";

export type RunNow = {
  running: boolean;
  outcome: string; // how the run started here ended; "" before
  retryAt?: number; // when a run that Claude couldn't take is tried again
  error: Error | null;
  start: () => void;
};

// useRunNow runs the routine at once and follows that run to its end. A new last_outcome_at is the
// end: the run may be over before a snapshot shows it running. One put back to wait for Claude has
// neither ended nor is it running.
export function useRunNow(botId: number, timer?: Timer): RunNow {
  const [before, setBefore] = useState<number | null>();
  const run = useMutation({ mutationFn: (id: number) => runRoutine(botId, id) });
  const ended = run.isSuccess && timer?.last_outcome_at !== before;
  const running = timer?.running || run.isPending || (run.isSuccess && !ended && !timer?.retry_at);
  return {
    running,
    outcome: ended && !running ? (timer?.last_outcome ?? "") : "",
    retryAt: running ? undefined : (timer?.retry_at ?? undefined),
    error: run.error,
    start: () => {
      if (!timer) return;
      setBefore(timer.last_outcome_at);
      run.mutate(timer.id);
    },
  };
}
