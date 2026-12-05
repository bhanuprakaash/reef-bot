// When the owner last had a bot's chat open, unix ms, kept per bot to mark a bot unread. Bot ids are
// reused after a delete, so deleting a bot clears it.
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
