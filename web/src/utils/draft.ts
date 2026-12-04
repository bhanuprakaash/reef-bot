// A bot's unsent message, kept per bot. Bot ids are reused after a delete, so deleting a bot
// clears its draft.
const key = (botId: number) => `reef.draft.${botId}`;

export function readDraft(botId: number) {
  try {
    return localStorage.getItem(key(botId)) ?? "";
  } catch {
    return "";
  }
}

export function saveDraft(botId: number, text: string) {
  try {
    if (text) localStorage.setItem(key(botId), text);
    else localStorage.removeItem(key(botId));
  } catch {
    // storage unavailable: the draft lasts until the composer closes
  }
}
