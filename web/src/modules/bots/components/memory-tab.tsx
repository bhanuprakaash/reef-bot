import { useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import type { Bot, MemoryFile, Skill, Timer } from "@/api.gen";
import { MemoryFileDialog } from "@/components/memory-file-dialog";
import { getMemoryFile } from "@/lib/api-client";
import { SkillDialog } from "@/modules/bots/components/skill-dialog";

const card = "divide-y divide-line overflow-hidden rounded-xl border border-tile bg-box";
const row = "flex w-full flex-col px-3.5 py-3 text-left leading-snug";

function Section({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="pl-1 text-xs text-label">{label}</span>
      {children}
    </div>
  );
}

function FileDialog({ bot, name, onClose }: { bot: Bot; name: string; onClose: () => void }) {
  const { data, error } = useQuery({
    queryKey: ["memory", bot.id, name],
    queryFn: () => getMemoryFile(bot.id, name),
    gcTime: 0,
  });
  return (
    <MemoryFileDialog name={name} owner={bot.name} file={data} error={error} onClose={onClose} />
  );
}

// skill is the one open in the skill dialog: its name, or "" for a new skill. A name that is no
// skill here (deleted since) opens nothing.
export function MemoryTab({
  bot,
  files,
  skills,
  timers,
  skill,
  onSkill,
  onOpenRoutine,
}: {
  bot: Bot;
  files: MemoryFile[];
  skills: Skill[];
  timers: Timer[];
  skill?: string;
  onSkill: (skill?: string) => void;
  onOpenRoutine: (timer: Timer) => void;
}) {
  const [file, setFile] = useState<string>();
  const open = skills.find((s) => s.name === skill);
  return (
    <>
      <Section label="Memory">
        <div className={card}>
          {files.map((f) => (
            <button key={f.name} type="button" className={row} onClick={() => setFile(f.name)}>
              <b className="font-mono text-[13px] font-normal">{f.name}</b>
              <i className="truncate text-xs not-italic text-muted">
                {[f.about, `${f.lines} ${f.lines === 1 ? "line" : "lines"}`]
                  .filter(Boolean)
                  .join(" · ")}
              </i>
            </button>
          ))}
        </div>
        <span className="px-1 text-xs text-hint">me.md and people.md are shared by every bot.</span>
      </Section>
      <Section label="Skills">
        <div className={card}>
          {skills.map((s) => (
            <button key={s.name} type="button" className={row} onClick={() => onSkill(s.name)}>
              <b className="text-sm font-normal">{s.name}</b>
              <i className="text-xs not-italic text-muted">{s.description}</i>
            </button>
          ))}
          <button
            type="button"
            className="h-11 w-full px-3.5 text-left text-[13px] text-muted"
            onClick={() => onSkill("")}
          >
            + New skill
          </button>
        </div>
      </Section>
      {file && <FileDialog bot={bot} name={file} onClose={() => setFile(undefined)} />}
      {(skill === "" || open) && (
        <SkillDialog
          key={open?.name ?? ""}
          bot={bot}
          skill={open}
          timers={timers}
          onOpenRoutine={onOpenRoutine}
          onClose={() => onSkill()}
        />
      )}
    </>
  );
}
