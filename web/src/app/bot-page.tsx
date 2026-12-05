import { useEffect, useState } from "react";
import type { Bot } from "@/api.gen";
import { colourOf, colourVars } from "@/components/creature";
import { BotDrawer } from "@/modules/bots/components/bot-drawer";
import { BotHeader } from "@/modules/bots/components/bot-header";
import { Chat } from "@/modules/chat/components/chat";
import { useChat } from "@/modules/chat/hooks/use-chat";
import { saveSeen } from "@/utils/seen";

// The drawer stays open when the owner opens another bot; everything else is per bot.
export function BotPage({ bot }: { bot: Bot }) {
  const [drawer, setDrawer] = useState(false);
  return <BotView key={bot.id} bot={bot} drawer={drawer} setDrawer={setDrawer} />;
}

function BotView({
  bot,
  drawer,
  setDrawer,
}: {
  bot: Bot;
  drawer: boolean;
  setDrawer: (open: boolean) => void;
}) {
  const chat = useChat(bot.id);
  const [tab, setTab] = useState("Profile");
  const [routine, setRoutine] = useState<number | "new">();
  const [job, setJob] = useState<string>();
  const [skill, setSkill] = useState<string>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: a brief that lands while the chat is open is seen too
  useEffect(() => saveSeen(bot.id, Date.now()), [bot.id, bot.lastBrief]);
  return (
    <>
      <section className="flex min-h-0 min-w-0 flex-1 flex-col">
        <BotHeader bot={bot} open={drawer} onToggle={() => setDrawer(!drawer)} />
        <Chat
          chat={chat}
          botId={bot.id}
          botName={bot.name}
          zone={bot.timezone}
          colour={colourVars[colourOf(bot.look, bot.colour)]}
          setup={bot.persona.trim() === ""}
          onSkill={(name) => {
            setTab("Memory");
            setSkill(name);
            setDrawer(true);
          }}
          onBrief={(timer) => {
            setTab("Work");
            setRoutine(timer);
            setDrawer(true);
          }}
          onJob={(id) => {
            setTab("Work");
            setJob(id);
            setDrawer(true);
          }}
        />
      </section>
      {drawer && (
        <BotDrawer
          bot={bot}
          timers={chat.timers}
          jobs={chat.jobs}
          skills={chat.skills}
          files={chat.files}
          tab={tab}
          onTab={setTab}
          routine={routine}
          onRoutine={setRoutine}
          job={job}
          onJob={setJob}
          skill={skill}
          onSkill={setSkill}
          onClose={() => setDrawer(false)}
        />
      )}
    </>
  );
}
