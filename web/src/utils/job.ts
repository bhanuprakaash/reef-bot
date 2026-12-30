// stateLabel is a job's state in words: "needs input".
export const stateLabel = (state: string) => state.replace("_", " ");

const kindLabels: Record<string, string> = {
  code: "Code",
  explore: "Explore",
  research: "Research",
};

// kindLabel is a job's kind as a title: "Research".
export const kindLabel = (kind: string) => kindLabels[kind] ?? "Job";

// jobName is a job's kind in the middle of a sentence: "coding job". A reply stored before jobs had a
// kind has none: every job was a coding job then.
export const jobName = (kind: string) =>
  kind === "explore" || kind === "research" ? `${kind} job` : "coding job";

// took is how long a job worked, "45 s", "18 min" or "3 h".
export function took(ms: number) {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  return m < 60 ? `${m} min` : `${Math.round(m / 60)} h`;
}
