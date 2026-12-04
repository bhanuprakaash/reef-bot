import { useEffect, useState } from "react";
import { EventSnapshot, EventText, type Snapshot, type Text } from "@/api.gen";
import { streamUrl } from "@/lib/api-client";

export function useChat(botId: number): Snapshot {
  const [chat, setChat] = useState<Snapshot>({ messages: [], notices: [] });

  useEffect(() => {
    const events = new EventSource(streamUrl(botId));
    events.addEventListener(EventSnapshot, (e) => setChat(JSON.parse(e.data) as Snapshot));
    events.addEventListener(EventText, (e) => {
      const more = JSON.parse(e.data) as Text;
      setChat((c) =>
        c.running?.runId === more.runId
          ? { ...c, running: { ...c.running, text: c.running.text + more.text } }
          : c,
      );
    });
    return () => events.close();
  }, [botId]);

  return chat;
}
