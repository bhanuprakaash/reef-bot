import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import type { BrokenSkill, Skill } from "@/api.gen";
import { Button, dangerSolidButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { deleteSkill, said } from "@/lib/api-client";
import {
  EmptyRow,
  GhostAction,
  ListRow,
  SectionHead,
} from "@/modules/bots/components/profile-parts";

// BrokenRow is a folder Reef can't load: why, and Delete, which asks in place. There is nothing to
// open.
function BrokenRow({ botId, broken }: { botId: number; broken: BrokenSkill }) {
  const [confirming, setConfirming] = useState(false);
  const remove = useMutation({ mutationFn: () => deleteSkill(botId, broken.name) });
  return (
    <fieldset aria-label={broken.name} className="flex min-h-14 min-w-0 items-center gap-3 py-2">
      <span className="flex w-5 flex-none justify-center text-muted">
        <Icon name="book" size={17} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col leading-snug">
        <span className="truncate font-mono text-[13.5px]">{broken.name}</span>
        <span className="truncate text-[12.5px] text-del">Broken: {broken.reason}</span>
        {remove.error && (
          <span role="alert" className="truncate text-[12.5px] text-del">
            {said(remove.error)}
          </span>
        )}
      </span>
      {confirming ? (
        <>
          <span className="text-sm">
            Delete {broken.name}?
            {broken.usedBy.length > 0 &&
              ` ${broken.usedBy.join(", ")} ${broken.usedBy.length > 1 ? "use it; they" : "uses it; it"} will run without it.`}
          </span>
          <Button variant="secondary" onClick={() => setConfirming(false)}>
            Keep it
          </Button>
          <button
            type="button"
            className={dangerSolidButton}
            disabled={remove.isPending}
            onClick={() => remove.mutate()}
          >
            Delete
          </button>
        </>
      ) : (
        <Button variant="danger" onClick={() => setConfirming(true)}>
          <Icon name="trash" size={14} />
          Delete
        </Button>
      )}
    </fieldset>
  );
}

// ProfileSkills lists the bot's skills, each with the routines that use it, then the folders that
// are no skill. onOpen is given the skill's name, or "" for + New skill.
export function ProfileSkills({
  botId,
  skills,
  broken,
  onOpen,
}: {
  botId: number;
  skills: Skill[];
  broken: BrokenSkill[];
  onOpen: (skill: string) => void;
}) {
  return skills.length + broken.length === 0 ? (
    <div className="mt-5">
      <EmptyRow
        icon="book"
        action={
          <button
            type="button"
            aria-label="New skill"
            className="motion-state text-ink hover:text-white"
            onClick={() => onOpen("")}
          >
            + New skill
          </button>
        }
      >
        No skills yet
      </EmptyRow>
    </div>
  ) : (
    <>
      <SectionHead title={`${skills.length} ${skills.length === 1 ? "skill" : "skills"}`}>
        <GhostAction icon="plus" onClick={() => onOpen("")}>
          New skill
        </GhostAction>
      </SectionHead>
      <div className="divide-y divide-line">
        {skills.map((s) => (
          <ListRow
            key={s.name}
            icon="book"
            name={s.name}
            detail={s.usedBy.length > 0 ? `Used by ${s.usedBy.join(", ")}` : s.description}
            onOpen={() => onOpen(s.name)}
          />
        ))}
        {broken.map((b) => (
          <BrokenRow key={b.name} botId={botId} broken={b} />
        ))}
      </div>
    </>
  );
}
