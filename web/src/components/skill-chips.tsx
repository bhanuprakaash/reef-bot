export const skillChip =
  "inline-flex h-6 items-center rounded-full border border-claude/50 bg-claude-bg px-2.5 text-meta text-claude";

export function SkillChips({
  label,
  names,
  removed = [],
}: {
  label: string;
  names: string[];
  removed?: string[];
}) {
  if (names.length === 0 && removed.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-meta text-ink-2">{label}</span>
      {removed.map((name) => (
        <s key={name} className={`${skillChip} opacity-60`}>
          {name}
        </s>
      ))}
      {names.map((name) => (
        <span key={name} className={skillChip}>
          {name}
        </span>
      ))}
    </div>
  );
}
