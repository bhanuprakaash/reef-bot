import { memo, useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { type Bot, TimerRoutine } from "@/api.gen";
import { ClaudeBanner, useClaudePaused } from "@/components/claude-banner";
import { botColour } from "@/modules/bots/components/bot-creature";
import { BotHeader } from "@/modules/bots/components/bot-header";
import { BotFileDialog } from "@/modules/bots/components/profile-memory";
import { RoutineDialog } from "@/modules/bots/components/routine-dialog";
import { SidePanel } from "@/modules/bots/components/side-panel";
import { SkillDialog } from "@/modules/bots/components/skill-dialog";
import { Chat } from "@/modules/chat/components/chat";
import { useChat } from "@/modules/chat/hooks/use-chat";
import { SharedFileDialog } from "@/modules/settings/components/shared-memory";
import { saveSeen } from "@/utils/seen";

// The side panel stays open when the owner opens another bot or a profile; everything else is per
// bot. Layout holds it. A change to another bot leaves this bot's object as it was, so the page
// doesn't render again.
export const BotPage = memo(function BotPage({
  bot,
  panel,
  setPanel,
  onSettings,
}: {
  bot: Bot;
  panel: boolean;
  setPanel: (open: boolean) => void;
  onSettings: (page: string) => void;
}) {
  return (
    <BotView key={bot.id} bot={bot} panel={panel} setPanel={setPanel} onSettings={onSettings} />
  );
});

function BotView({
  bot,
  panel,
  setPanel,
  onSettings,
}: {
  bot: Bot;
  panel: boolean;
  setPanel: (open: boolean) => void;
  onSettings: (page: string) => void;
}) {
  const chat = useChat(bot.id);
  // A panel that was open before this bot is just there; only one opened here slides in.
  const [slides, setSlides] = useState(!panel);
  const closePanel = () => {
    setSlides(true);
    setPanel(false);
  };
  const paused = useClaudePaused() !== "";
  // routine is the one open in the routine dialog: an id, or "new"; job is the one open in the side
  // panel. An id that is no routine, job or skill here (one deleted since) opens nothing.
  const [routine, setRoutine] = useState<number | "new">();
  const [job, setJob] = useState<string>();
  const [all, setAll] = useState(false);
  const [skill, setSkill] = useState<string>();
  const [file, setFile] = useState<string>();
  const navigate = useNavigate();
  const openRoutine = chat.timers.find((t) => t.id === routine && t.kind === TimerRoutine);
  const openSkill = chat.skills.find((s) => s.name === skill);
  const onJob = useCallback(
    (id: string) => {
      setJob(id);
      setPanel(true);
    },
    [setPanel],
  );
  // biome-ignore lint/correctness/useExhaustiveDependencies: a brief that lands while the chat is open is seen too
  useEffect(() => saveSeen(bot.id, Date.now()), [bot.id, bot.lastBrief]);
  return (
    <>
      <section className="flex min-h-0 min-w-0 flex-1 flex-col">
        <BotHeader
          bot={bot}
          open={panel}
          onToggle={() => (panel ? closePanel() : setPanel(true))}
        />
        <div className="mx-auto w-full max-w-190 flex-none px-7 empty:hidden">
          <ClaudeBanner />
        </div>
        <Chat
          chat={chat}
          bot={bot}
          colour={botColour(bot)}
          paused={paused}
          onSkill={setSkill}
          onFile={setFile}
          onPersona={() => navigate(`/bots/${bot.id}/profile`)}
          onSettings={onSettings}
          onBrief={setRoutine}
          onJob={onJob}
        />
      </section>
      {panel && (
        <SidePanel
          bot={bot}
          timers={chat.timers}
          jobs={chat.jobs}
          jobCount={chat.jobCount}
          artifacts={chat.artifacts}
          job={job}
          all={all}
          onJob={setJob}
          onAll={setAll}
          onRoutine={setRoutine}
          onClose={closePanel}
          loaded={chat.loaded}
          slides={slides}
        />
      )}
      {(routine === "new" || openRoutine) && (
        <RoutineDialog
          key={openRoutine?.id ?? "new"}
          bot={bot}
          timer={openRoutine}
          skills={chat.skills}
          onClose={() => setRoutine(undefined)}
        />
      )}
      {file &&
        (file === "me.md" || file === "people.md" ? (
          <SharedFileDialog name={file} onClose={() => setFile(undefined)} />
        ) : (
          <BotFileDialog bot={bot} name={file} onClose={() => setFile(undefined)} />
        ))}
      {openSkill && (
        <SkillDialog
          key={openSkill.name}
          bot={bot}
          skill={openSkill}
          timers={chat.timers}
          onOpenRoutine={(t) => {
            setSkill(undefined);
            setRoutine(t.id);
          }}
          onClose={() => setSkill(undefined)}
        />
      )}
    </>
  );
}
