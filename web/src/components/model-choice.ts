export const models = [
  { value: "sonnet", label: "Sonnet" },
  { value: "opus", label: "Opus" },
  { value: "haiku", label: "Haiku" },
];

// choice is the style of a choice in a small segmented control on a card.
export const choice = (on: boolean) =>
  `h-6.5 rounded-[7px] px-2.5 text-xs ${on ? "bg-chip text-ink" : "text-muted hover:text-ink"}`;
