import { useEffect, useState } from "react";
import type { Bot } from "@/api.gen";
import { listBots } from "@/lib/api-client";
import { Chat } from "@/modules/chat/components/chat";

export function App() {
  const [bot, setBot] = useState<Bot>();

  useEffect(() => {
    listBots().then((bots) => setBot(bots[0]));
  }, []);

  if (!bot) return null;
  return (
    <main>
      <h1>{bot.name}</h1>
      <Chat botId={bot.id} />
    </main>
  );
}
