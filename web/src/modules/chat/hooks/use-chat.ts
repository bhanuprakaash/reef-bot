import { useEffect, useState } from "react";
import { EventSnapshot, type Snapshot } from "@/api.gen";
import { streamUrl } from "@/lib/api-client";

// loaded is false until the first snapshot arrives: what is empty before it is only unknown, and
// what is there then is old, so it doesn't animate.
export function useChat(botId: number): Snapshot & { loaded: boolean } {
  const [chat, setChat] = useState<Snapshot & { loaded: boolean }>({
    messages: [],
    notices: [],
    questions: [],
    cards: [],
    timers: [],
    jobs: [],
    skills: [],
    files: [],
    loaded: false,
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
