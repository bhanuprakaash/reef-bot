import type { Skill } from "@/api.gen";
import {
  EmptyRow,
  GhostAction,
  ListRow,
  SectionHead,
} from "@/modules/bots/components/profile-parts";

// ProfileSkills lists the bot's skills, each with the routines that use it. onOpen is given the
// skill's name, or "" for + New skill.
export function ProfileSkills({
  skills,
  onOpen,
}: {
  skills: Skill[];
  onOpen: (skill: string) => void;
}) {
  return skills.length === 0 ? (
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
      </div>
    </>
  );
}
