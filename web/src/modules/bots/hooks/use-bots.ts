import { useEffect, useState } from "react";
import { type Bot, EventBots } from "@/api.gen";
import { botsStreamUrl } from "@/lib/api-client";

// Undefined until the first event, which is the whole list; every later event replaces it.
export function useBots(): Bot[] | undefined {
  const [bots, setBots] = useState<Bot[]>();

  useEffect(() => {
    const events = new EventSource(botsStreamUrl);
    events.addEventListener(EventBots, (e) => setBots(JSON.parse(e.data) as Bot[]));
    return () => events.close();
  }, []);

  return bots;
}
