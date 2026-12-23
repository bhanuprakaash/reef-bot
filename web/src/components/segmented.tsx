import type { KeyboardEvent, ReactNode } from "react";

export type Choice = { value: string; label: string; content?: ReactNode };

// track holds the choices; choice is one of them.
export const track =
  "inline-flex flex-none gap-0.5 rounded-lg bg-s2 p-0.5 inset-ring inset-ring-line";
export const choice = (on: boolean) =>
  `motion-state h-7 rounded-md px-2 text-xs font-medium whitespace-nowrap disabled:text-ink-off ${on ? "bg-s4 text-ink not-disabled:hover:bg-s5 not-disabled:active:bg-s3" : "text-ink-2 not-disabled:hover:bg-s3 not-disabled:hover:text-ink not-disabled:active:bg-s4"}`;

// ring is a round choice's edge, in a dialog's colour and then the ink; dimmer when only pointed at.
export const ring = (on: boolean) =>
  on
    ? "shadow-[0_0_0_2px_var(--color-s1),0_0_0_4px_var(--color-ink)]"
    : "hover:shadow-[0_0_0_2px_var(--color-s1),0_0_0_4px_var(--color-ink-3)]";

// A value that is none of the choices, as a bot can set a routine to every 45 minutes, leaves them
// all off; the first still takes the Tab key.
export function Segmented({
  label,
  about,
  value,
  choices,
  onChange,
  className = track,
  choiceClass = choice,
}: {
  label: string;
  about?: string; // what a screen reader adds to the label
  value: string;
  choices: Choice[];
  onChange: (value: string) => void;
  className?: string;
  choiceClass?: (on: boolean) => string;
}) {
  const current = choices.findIndex((c) => c.value === value);
  function move(e: KeyboardEvent<HTMLDivElement>) {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const from = current < 0 && step < 0 ? 0 : current;
    const next = choices[(from + step + choices.length) % choices.length];
    onChange(next.value);
    e.currentTarget.querySelector<HTMLElement>(`[data-value="${next.value}"]`)?.focus();
  }
  return (
    <div
      role="radiogroup"
      aria-label={label}
      aria-description={about}
      className={className}
      onKeyDown={move}
    >
      {choices.map((c, i) => (
        // biome-ignore lint/a11y/useSemanticElements: a styled button with roving focus
        <button
          key={c.value}
          type="button"
          role="radio"
          aria-checked={i === current}
          aria-label={c.content ? c.label : undefined}
          data-value={c.value}
          tabIndex={i === Math.max(current, 0) ? 0 : -1}
          className={choiceClass(i === current)}
          onClick={() => onChange(c.value)}
        >
          {c.content ?? c.label}
        </button>
      ))}
    </div>
  );
}
