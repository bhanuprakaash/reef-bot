// The coding agent's creature, drawn in the creatures' 64-unit box. It is not one of the bots'
// looks: it takes its colour (clay) from the text colour around it, and `cut` is the colour behind
// it, which the gap in each claw shows.
export function Crab({ size, cut }: { size: number; cut: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      role="img"
      aria-label="The coding agent's crab"
      className="shrink-0"
    >
      <g
        fill="none"
        stroke="currentColor"
        strokeWidth={size < 32 ? 4 : 3.6}
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M18,36 L12,28 L12,24" />
        <path d="M46,36 L52,28 L52,24" />
        <path d="M17,42 L9,44 L6,49" />
        <path d="M18,46 L11,50 L9,55" />
        <path d="M47,42 L55,44 L58,49" />
        <path d="M46,46 L53,50 L55,55" />
        <path d="M27,30 L26,25" />
        <path d="M37,30 L38,25" />
      </g>
      <g fill="currentColor">
        <circle cx="12" cy="17" r="8" />
        <circle cx="52" cy="17" r="8" />
        <ellipse cx="32" cy="41" rx="18" ry="12" />
        <circle cx="26.3" cy="23" r="2.8" />
        <circle cx="37.7" cy="23" r="2.8" />
      </g>
      <g fill={cut}>
        <path d="M12,17 L5,11 L9,9Z" />
        <path d="M52,17 L59,11 L55,9Z" />
      </g>
      <g fill="none" stroke="var(--color-eye)" strokeLinecap="round">
        <path d="M26.3,23v0.01M37.7,23v0.01" strokeWidth="3.2" />
        <path d="M28,44q4,3 8,0" strokeWidth="2.4" />
      </g>
    </svg>
  );
}

// CrabTile is the crab on its dark clay tile: large beside Settings › Reef coding agent, small before the
// title of a job dialog.
export function CrabTile({ large = false }: { large?: boolean }) {
  return (
    <span
      className={`flex flex-none items-center justify-center border border-claude-bg bg-crab-bg text-brand-claude ${large ? "size-13 rounded-xl" : "size-7.5 rounded-lg"}`}
    >
      <Crab size={large ? 40 : 24} cut="var(--color-crab-bg)" />
    </span>
  );
}
