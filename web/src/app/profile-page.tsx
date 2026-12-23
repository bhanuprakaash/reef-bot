import { useEffect, useState } from "react";
import { Link, useMatch, useNavigate, useSearchParams } from "react-router";
import { type Bot, TimerRoutine } from "@/api.gen";
import { ghostButton } from "@/components/button";
import { Preview } from "@/modules/artifacts/components/preview";
import { NotLoaded } from "@/components/empty";
import { Icon } from "@/components/icons";
import { Pinned } from "@/components/pinned";
import { lostConnection } from "@/lib/api-client";
import { ProfileArtifacts } from "@/modules/bots/components/profile-artifacts";
import { ProfileConnections } from "@/modules/bots/components/profile-connections";
import { ProfileGeneral } from "@/modules/bots/components/profile-general";
import { ProfileHeader } from "@/modules/bots/components/profile-header";
import { ProfileMemory } from "@/modules/bots/components/profile-memory";
import { ProfileSkills } from "@/modules/bots/components/profile-skills";
import { ProfileTabs, type Tab, tabs } from "@/modules/bots/components/profile-tabs";
import { RoutineDialog } from "@/modules/bots/components/routine-dialog";
import { SkillDialog } from "@/modules/bots/components/skill-dialog";
import { useChat } from "@/modules/chat/hooks/use-chat";

// What a tab that needs the chat's snapshot lists, in the words of its failure.
const lists = { Memory: "the memory", Skills: "the skills", Artifacts: "the artifacts" };

// ProfilePage is a bot's profile beside the sidebar. Back and Escape return to its chat; the
// chat's snapshot gives the skills, files and routines, and says when the artifacts changed.
export function ProfilePage({ bot, onSettings }: { bot: Bot; onSettings: (page: string) => void }) {
  const navigate = useNavigate();
  const chat = useChat(bot.id);
  const [params] = useSearchParams();
  // Reloaded with an artifact open over it, the profile is on the tab the artifact came from.
  const start = useMatch("/bots/:botId/artifacts/:name") ? "Artifacts" : "General";
  const [tab, setTab] = useState<Tab>(tabs.find((t) => t === params.get("tab")) ?? start);
  // skill is the one open in the skill dialog: its name, or "" for a new one; routine is the one
  // a skill's chip opened. A name or id that is no skill or routine here (deleted since) opens
  // nothing.
  const [skill, setSkill] = useState<string>();
  const [routine, setRoutine] = useState<number>();
  const openSkill = chat.skills.find((s) => s.name === skill);
  const openRoutine = chat.timers.find((t) => t.id === routine && t.kind === TimerRoutine);
  useEffect(() => {
    const back = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || document.querySelector("dialog[open]"))
        return;
      navigate(`/bots/${bot.id}`);
    };
    window.addEventListener("keydown", back);
    return () => window.removeEventListener("keydown", back);
  }, [bot.id, navigate]);
  return (
    <section aria-label={`${bot.name}'s profile`} className="flex min-h-0 min-w-0 flex-1">
      <Pinned
        page={tab}
        top={
          <div className="mx-auto max-w-180 px-8">
            <div data-tauri-drag-region className="flex h-13 items-center">
              <Link
                to={`/bots/${bot.id}`}
                aria-label="Back to chat"
                className={`${ghostButton} -ml-2 pr-2.5 pl-1`}
              >
                <Icon name="chevronLeft" />
                Back
              </Link>
            </div>
            <ProfileHeader bot={bot} />
            <ProfileTabs tab={tab} onTab={setTab} />
          </div>
        }
      >
        <div
          role="tabpanel"
          id="tab-panel"
          aria-labelledby={`tab-${tab}`}
          className="mx-auto max-w-180 px-13 pb-8"
        >
          {tab === "General" && <ProfileGeneral bot={bot} />}
          {tab === "Connections" && <ProfileConnections bot={bot} onSettings={onSettings} />}
          {(tab === "Memory" || tab === "Skills" || tab === "Artifacts") &&
            !chat.loaded &&
            chat.lost && (
              <NotLoaded
                what={lists[tab]}
                error={lostConnection}
                busy={false}
                onRetry={chat.reconnect}
              />
            )}
          {tab === "Memory" && chat.loaded && <ProfileMemory bot={bot} files={chat.files} />}
          {tab === "Skills" && chat.loaded && (
            <ProfileSkills
              botId={bot.id}
              skills={chat.skills}
              broken={chat.brokenSkills}
              onOpen={setSkill}
            />
          )}
          {tab === "Artifacts" && chat.loaded && (
            <ProfileArtifacts
              bot={bot}
              latest={chat.artifacts}
              preview={(a) => <Preview botId={bot.id} artifact={a} />}
            />
          )}
        </div>
      </Pinned>
      {(skill === "" || openSkill) && (
        <SkillDialog
          key={openSkill?.name ?? ""}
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
      {openRoutine && (
        <RoutineDialog
          key={openRoutine.id}
          bot={bot}
          timer={openRoutine}
          skills={chat.skills}
          onClose={() => setRoutine(undefined)}
        />
      )}
    </section>
  );
}
