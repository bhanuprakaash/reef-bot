export const skillChip =
  "inline-flex h-6 items-center rounded-full border border-claude/50 bg-claude-bg px-2.5 text-xs text-claude";

export function SkillChips({ label, names }: { label: string; names: string[] }) {
  if (names.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-xs text-label">{label}</span>
      {names.map((name) => (
        <span key={name} className={skillChip}>
          {name}
        </span>
      ))}
    </div>
  );
}
