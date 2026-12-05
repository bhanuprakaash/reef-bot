import { useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import type { Bot, MemoryFile, Skill } from "@/api.gen";
import { Modal } from "@/components/modal";
import { solidButton } from "@/components/settings-ui";
import { getMemoryFile } from "@/lib/api-client";
import { SkillDialog } from "@/modules/bots/components/skill-dialog";

const card = "divide-y divide-line overflow-hidden rounded-[14px] border border-tile bg-box";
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
    <Modal label={name} onClose={onClose} className="max-w-140">
      <div className="flex min-h-0 flex-1 flex-col gap-4">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className="font-mono text-[15px]">{name}</h2>
          <span className="text-xs text-label">Read-only</span>
        </div>
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error.message}
          </p>
        ) : (
          <pre className="max-h-130 min-h-20 overflow-auto rounded-[14px] border border-composer-line bg-field px-4 py-3.5 font-mono text-[12.5px] leading-[1.7] whitespace-pre-wrap text-ink/85">
            {data?.text}
          </pre>
        )}
        <span className="text-xs text-label">
          The bot keeps this file. Tell it in chat to change something.
        </span>
        <div className="flex justify-end">
          <button type="button" className={solidButton} onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </Modal>
  );
}

// skill is the one open in the skill dialog: its name, or "" for a new skill. A name that is no
// skill here (deleted since) opens nothing.
export function MemoryTab({
  bot,
  files,
  skills,
  skill,
  onSkill,
}: {
  bot: Bot;
  files: MemoryFile[];
  skills: Skill[];
  skill?: string;
  onSkill: (skill?: string) => void;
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
        <span className="px-1 text-xs text-hint">
          me.md and people.md are shared by every bot, in Settings.
        </span>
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
        <SkillDialog key={open?.name ?? ""} bot={bot} skill={open} onClose={() => onSkill()} />
      )}
    </>
  );
}
