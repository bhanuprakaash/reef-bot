import {
  JobDone,
  JobFailed,
  JobInterrupted,
  JobLimited,
  JobNeedsInput,
  JobQueued,
  JobRunning,
  JobStopped,
  JobStuck,
} from "@/api.gen";
import { Tag } from "@/components/settings-ui";
import { stateLabel } from "@/utils/job";

// Each class is written out in full so the stylesheet keeps it.
const looks: Record<string, { dot: string; tone: "ok" | "warn" | "bad" | "plain" }> = {
  [JobQueued]: { dot: "bg-label", tone: "plain" },
  [JobRunning]: { dot: "bg-bot-orange", tone: "warn" },
  [JobNeedsInput]: { dot: "bg-blocked", tone: "warn" },
  [JobDone]: { dot: "bg-bot-green", tone: "ok" },
  [JobFailed]: { dot: "bg-danger", tone: "bad" },
  [JobStuck]: { dot: "bg-danger", tone: "bad" },
  [JobLimited]: { dot: "bg-danger", tone: "bad" },
  [JobInterrupted]: { dot: "bg-label", tone: "plain" },
  [JobStopped]: { dot: "bg-label", tone: "plain" },
};

export function JobDot({ state }: { state: string }) {
  return (
    <span aria-hidden="true" className={`size-2 flex-none rounded-full ${looks[state].dot}`} />
  );
}

export function JobTag({ state }: { state: string }) {
  return <Tag tone={looks[state].tone}>{stateLabel(state)}</Tag>;
}
