import { useEffect, useState } from "react";
import { EventSnapshot, type Snapshot } from "@/api.gen";
import { streamUrl } from "@/lib/api-client";

// loaded turns true with the first snapshot, so the chat can tell old items from ones arriving live.
export function useChat(botId: number): Snapshot & { loaded: boolean } {
  const [chat, setChat] = useState<Snapshot & { loaded: boolean }>({
    loaded: false,
    messages: [],
    notices: [],
    questions: [],
    cards: [],
    timers: [],
    jobs: [],
    skills: [],
    files: [],
  });

  useEffect(() => {
    const events = new EventSource(streamUrl(botId));
    events.addEventListener(EventSnapshot, (e) =>
      setChat({ ...(JSON.parse(e.data) as Snapshot), loaded: true }),
    );
    return () => events.close();
  }, [botId]);

  return chat;
}
