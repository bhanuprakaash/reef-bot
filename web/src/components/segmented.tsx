import type { KeyboardEvent, ReactNode } from "react";

export type Choice = { value: string; label: string; content?: ReactNode };

export function Segmented({
  label,
  value,
  choices,
  onChange,
  className = "inline-flex rounded-lg bg-tilebg p-0.5",
  choiceClass = (on: boolean) =>
    `motion-state h-6.5 rounded-md px-2.5 text-[12.5px] whitespace-nowrap ${on ? "bg-segment text-ink" : "text-muted hover:text-ink"}`,
}: {
  label: string;
  value: string;
  choices: Choice[];
  onChange: (value: string) => void;
  className?: string;
  choiceClass?: (on: boolean) => string;
}) {
  const current = Math.max(
    0,
    choices.findIndex((c) => c.value === value),
  );
  function move(e: KeyboardEvent<HTMLDivElement>) {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const next = choices[(current + step + choices.length) % choices.length];
    onChange(next.value);
    e.currentTarget.querySelector<HTMLElement>(`[data-value="${next.value}"]`)?.focus();
  }
  return (
    <div role="radiogroup" aria-label={label} className={className} onKeyDown={move}>
      {choices.map((c, i) => (
        // biome-ignore lint/a11y/useSemanticElements: a styled button with roving focus
        <button
          key={c.value}
          type="button"
          role="radio"
          aria-checked={i === current}
          aria-label={c.content ? c.label : undefined}
          data-value={c.value}
          tabIndex={i === current ? 0 : -1}
          className={choiceClass(i === current)}
          onClick={() => onChange(c.value)}
        >
          {c.content ?? c.label}
        </button>
      ))}
    </div>
  );
}
