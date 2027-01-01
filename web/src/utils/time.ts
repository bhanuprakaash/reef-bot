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

const dayOfMonth = (ms: number, zone: string) =>
  new Intl.DateTimeFormat("en-US", { timeZone: zone, month: "short", day: "numeric" }).format(ms);

// when is the day and time in the zone: "today 18:30", "Thu 8:30", or "Thu, Jan 21 8:30" once the
// weekday alone could mean a nearer day.
export function when(ms: number, zone: string) {
  const p = parts(ms, zone);
  const now = Date.now();
  if (date(p) === date(parts(now, zone))) return `today ${hhmm(p)}`;
  const day =
    Math.abs(ms - now) < 6 * 86_400_000 ? p.weekday : `${p.weekday}, ${dayOfMonth(ms, zone)}`;
  return `${day} ${hhmm(p)}`;
}

// past is a moment that has gone, as a page says it in the zone: "today 10:14" or "Nov 3 10:14".
export function past(ms: number, zone: string) {
  const p = parts(ms, zone);
  const day = date(p) === date(parts(Date.now(), zone)) ? "today" : dayOfMonth(ms, zone);
  return `${day} ${hhmm(p)}`;
}

const here = Intl.DateTimeFormat().resolvedOptions().timeZone;
const weekday = new Intl.DateTimeFormat(undefined, { weekday: "short" });
const monthDay = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });

// stamp is a past moment as a sidebar row says it: "8:42" today, "Mon" within the week, else "Nov 3".
export function stamp(ms: number) {
  if (new Date(ms).toDateString() === new Date().toDateString()) return clock(ms, here);
  return Date.now() - ms < 7 * 864e5 ? weekday.format(ms) : monthDay.format(ms);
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
