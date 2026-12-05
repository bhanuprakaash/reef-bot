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

// nextSlot is the first time after now that the zone's clock reads hour:minute, on the given days
// (0 is Sunday) when asked.
export function nextSlot(hour: number, minute: number, days: number[] | undefined, zone: string) {
  const offset = (ms: number) => {
    const p = parts(ms, zone);
    return Date.UTC(+p.year, +p.month - 1, +p.day, Number(p.hour), +p.minute) - (ms - (ms % 60000));
  };
  const now = Date.now();
  for (let day = 0; ; day++) {
    const p = parts(now + day * 864e5, zone);
    const wall = Date.UTC(+p.year, +p.month - 1, +p.day, hour, minute);
    const ms = wall - offset(wall - offset(now + day * 864e5));
    const dow = new Date(wall).getUTCDay();
    if (ms > now && (!days || days.includes(dow))) return ms;
  }
}
