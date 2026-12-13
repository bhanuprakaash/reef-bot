import { useEffect, useState } from "react";
import { type Bot, EventBots } from "@/api.gen";
import { botsStreamUrl } from "@/lib/api-client";
import { keep } from "@/utils/keep";

// Undefined until the first event, which is the whole list; every later event replaces it, keeping
// the object of each bot that didn't change, so another bot's change doesn't redraw an open chat.
export function useBots(): Bot[] | undefined {
  const [bots, setBots] = useState<Bot[]>();

  useEffect(() => {
    const events = new EventSource(botsStreamUrl);
    events.addEventListener(EventBots, (e) =>
      setBots((old) => keep(old, JSON.parse(e.data) as Bot[])),
    );
    return () => events.close();
  }, []);

  return bots;
}
