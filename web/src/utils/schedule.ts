// A routine's schedule on the wire is "daily HH:MM", "weekdays HH:MM" or "every Nm".

// parseSchedule splits a schedule into the fields the editor shows. It keeps whatever was typed,
// valid or not, so the editor can show it back.
export function parseSchedule(schedule: string) {
  const [repeat, arg = ""] = schedule.split(" ");
  return repeat === "every"
    ? { repeat, at: "09:00", every: arg.slice(0, -1) }
    : { repeat, at: arg, every: "60" };
}

export const formatSchedule = (repeat: string, arg: string) =>
  repeat === "every" ? `every ${arg}m` : `${repeat} ${arg}`;

// describeSchedule words a schedule for the owner: "Weekdays 8:30", "Every 60 min".
export function describeSchedule(schedule: string) {
  const { repeat, at, every } = parseSchedule(schedule);
  return repeat === "every"
    ? `Every ${every} min`
    : `${repeat[0].toUpperCase()}${repeat.slice(1)} ${at.replace(/^0/, "")}`;
}
