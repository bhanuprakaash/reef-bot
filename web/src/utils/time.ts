const parts = (ms: number, zone: string) =>
  Object.fromEntries(
    new Intl.DateTimeFormat("en-US", {
      timeZone: zone,
      hourCycle: "h23",
      year: "numeric",
      month: "numeric",
      day: "numeric",
      weekday: "short",
      hour: "numeric",
      minute: "2-digit",
    })
      .formatToParts(ms)
      .map((p) => [p.type, p.value]),
  );

const hhmm = (p: Record<string, string>) => `${Number(p.hour)}:${p.minute}`;
const date = (p: Record<string, string>) => `${p.year}-${p.month}-${p.day}`;

// clock is the time of day in the zone, "8:30" or "18:30".
export const clock = (ms: number, zone: string) => hhmm(parts(ms, zone));

// when is the day and time in the zone, "today 18:30" or "Thu 8:30".
export function when(ms: number, zone: string) {
  const p = parts(ms, zone);
  return `${date(p) === date(parts(Date.now(), zone)) ? "today" : p.weekday} ${hhmm(p)}`;
}
