// stateLabel is a job's state in words: "needs input".
export const stateLabel = (state: string) => state.replace("_", " ");

// took is how long a job worked, "45 s", "18 min" or "3 h".
export function took(ms: number) {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  return m < 60 ? `${m} min` : `${Math.round(m / 60)} h`;
}
