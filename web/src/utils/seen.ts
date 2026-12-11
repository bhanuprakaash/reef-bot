const key = (botId: number) => `reef.seen.${botId}`;

export function readSeen(botId: number) {
  try {
    return Number(localStorage.getItem(key(botId)));
  } catch {
    return 0;
  }
}

export function saveSeen(botId: number, at: number) {
  try {
    if (at) localStorage.setItem(key(botId), String(at));
    else localStorage.removeItem(key(botId));
  } catch {
    // storage unavailable: no bot shows unread
  }
}
