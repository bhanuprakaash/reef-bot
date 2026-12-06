import { useEffect, useRef, useState } from "react";
import { CardAnswered, CardPending, EventSnapshot, type Snapshot } from "@/api.gen";
import { getHistory, streamUrl } from "@/lib/api-client";

// The server's page of older messages: fewer means nothing is older.
const page = 40;

// merge is before's items that after lacks, then after: after's version of an item wins by id.
function merge<T extends { id: string | number }>(before: T[], after: T[]): T[] {
  const ids = new Set(after.map((item) => item.id));
  return [...before.filter((item) => !ids.has(item.id)), ...after];
}

// loaded is false until the first snapshot arrives: what is empty before it is only unknown, and
// what is there then is old, so it doesn't animate. The chat keeps every message, notice, question
// and card it has seen, so the snapshot's sliding window of the last 40 never drops what an older
// page loaded; old holds the ids that came with older pages, which never animate. A caller keys
// the hook by bot, as the state is per mount.
export type ChatState = Snapshot & {
  loaded: boolean;
  more: boolean;
  old: Set<string>;
  older: () => Promise<void>;
};

export function useChat(botId: number): ChatState {
  const [chat, setChat] = useState<Omit<ChatState, "older">>({
    messages: [],
    notices: [],
    questions: [],
    cards: [],
    timers: [],
    jobs: [],
    skills: [],
    files: [],
    loaded: false,
    more: true,
    old: new Set(),
  });
  const loading = useRef(false);

  useEffect(() => {
    const events = new EventSource(streamUrl(botId));
    events.addEventListener(EventSnapshot, (e) => {
      const snap = JSON.parse(e.data) as Snapshot;
      setChat((c) => ({
        ...c,
        ...snap,
        running: snap.running, // omitted when none, which `...c` would keep
        loaded: true,
        messages: merge(c.messages, snap.messages),
        notices: merge(c.notices, snap.notices),
        questions: merge(c.questions, snap.questions),
        // A card still waiting that the snapshot lacks has ended since, out of the window.
        cards: merge(
          c.cards.filter((k) => k.state !== CardPending && k.state !== CardAnswered),
          snap.cards,
        ),
      }));
    });
    return () => events.close();
  }, [botId]);

  // older loads the page before the oldest message held, one at a time.
  async function older() {
    const first = chat.messages[0];
    if (!first || !chat.more || loading.current) return;
    loading.current = true;
    try {
      const h = await getHistory(botId, first.id);
      const ids = [...h.messages, ...h.notices, ...h.questions, ...h.cards].map((i) =>
        String(i.id),
      );
      setChat((c) => ({
        ...c,
        messages: merge(h.messages, c.messages),
        notices: merge(h.notices, c.notices),
        questions: merge(h.questions, c.questions),
        cards: merge(h.cards, c.cards),
        more: h.messages.length === page,
        old: new Set([...c.old, ...ids]),
      }));
    } finally {
      loading.current = false;
    }
  }

  return { ...chat, older };
}
