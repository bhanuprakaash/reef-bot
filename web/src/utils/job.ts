// stateLabel is a job's state in words: "needs input".
export const stateLabel = (state: string) => state.replace("_", " ");

// kindLabel is a job's kind as the badge names it: "Research".
export const kindLabel = (kind: string) => kind.charAt(0).toUpperCase() + kind.slice(1);

// took is how long a job worked, "45 s", "18 min" or "3 h".
export function took(ms: number) {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  return m < 60 ? `${m} min` : `${Math.round(m / 60)} h`;
}
