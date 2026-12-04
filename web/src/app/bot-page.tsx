import { useState } from "react";
import type { Bot } from "@/api.gen";
import { colourOf, colourVars } from "@/components/creature";
import { BotDrawer } from "@/modules/bots/components/bot-drawer";
import { BotHeader } from "@/modules/bots/components/bot-header";
import { Chat } from "@/modules/chat/components/chat";

export function BotPage({ bot }: { bot: Bot }) {
  const [drawer, setDrawer] = useState(false);
  return (
    <>
      <section className="flex min-h-0 min-w-0 flex-1 flex-col">
        <BotHeader bot={bot} open={drawer} onToggle={() => setDrawer(!drawer)} />
        <Chat
          key={bot.id}
          botId={bot.id}
          botName={bot.name}
          colour={colourVars[colourOf(bot.look, bot.colour)]}
          setup={bot.persona.trim() === ""}
        />
      </section>
      {drawer && <BotDrawer key={bot.id} bot={bot} onClose={() => setDrawer(false)} />}
    </>
  );
}
