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
import { Tag } from "@/components/tag";
import { stateLabel } from "@/utils/job";

const tones: Record<string, "ok" | "warn" | "bad" | "run" | "plain"> = {
  [JobQueued]: "plain",
  [JobRunning]: "run",
  [JobNeedsInput]: "warn",
  [JobDone]: "ok",
  [JobFailed]: "bad",
  [JobStuck]: "warn",
  [JobLimited]: "bad",
  [JobInterrupted]: "plain",
  [JobStopped]: "plain",
};

export function JobTag({ state }: { state: string }) {
  return <Tag tone={tones[state]}>{stateLabel(state)}</Tag>;
}
