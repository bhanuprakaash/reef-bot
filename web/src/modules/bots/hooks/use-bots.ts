import { useState } from "react";
import { type Bot, EventBots } from "@/api.gen";
import { botsStreamUrl } from "@/lib/api-client";
import { type Stream, useStream } from "@/lib/use-stream";
import { keep } from "@/utils/keep";

// bots is undefined until the first event, which is the whole list; every later event replaces it, keeping
// the object of each bot that didn't change, so another bot's change doesn't redraw an open chat.
export function useBots(): Stream & { bots?: Bot[] } {
  const [bots, setBots] = useState<Bot[]>();
  const stream = useStream(botsStreamUrl, EventBots, (data) =>
    setBots((old) => keep(old, JSON.parse(data) as Bot[])),
  );
  return { ...stream, bots };
}
