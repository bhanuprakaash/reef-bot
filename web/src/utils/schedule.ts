// A routine's schedule on the wire is "daily HH:MM", "weekdays HH:MM", "fridays HH:MM" (any one weekday) or "every Nm".

// parseSchedule splits a schedule into its repeat and its time or minutes.
export function parseSchedule(schedule: string) {
  const [repeat, arg = ""] = schedule.split(" ");
  return repeat === "every"
    ? { repeat, at: "09:00", every: arg.slice(0, -1) }
    : { repeat, at: arg, every: "60" };
}

// describeSchedule words a schedule for the owner: "Weekdays 8:30", "Every 60 min".
export function describeSchedule(schedule: string) {
  const { repeat, at, every } = parseSchedule(schedule);
  return repeat === "every"
    ? `Every ${every} min`
    : `${repeat[0].toUpperCase()}${repeat.slice(1)} ${at.replace(/^0/, "")}`;
}
