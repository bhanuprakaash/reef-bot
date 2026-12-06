import { useEffect, useState } from "react";
import { EventSnapshot, type Snapshot } from "@/api.gen";
import { streamUrl } from "@/lib/api-client";

export function useChat(botId: number): Snapshot {
  const [chat, setChat] = useState<Snapshot>({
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
    events.addEventListener(EventSnapshot, (e) => setChat(JSON.parse(e.data) as Snapshot));
    return () => events.close();
  }, [botId]);

  return chat;
}
