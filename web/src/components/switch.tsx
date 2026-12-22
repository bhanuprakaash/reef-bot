import type { ButtonHTMLAttributes } from "react";

export function Switch({
  checked,
  onChange,
  ...props
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "onChange" | "role" | "type">) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={() => onChange(!checked)}
      className={`motion-state relative h-5 w-9 flex-none rounded-full border disabled:border-line-2 disabled:bg-s1 disabled:*:bg-ink-off ${checked ? "border-ink bg-ink not-disabled:hover:bg-white not-disabled:active:bg-ink-pressed" : "border-s5 bg-s4 not-disabled:hover:bg-s5"}`}
      {...props}
    >
      <span
        aria-hidden="true"
        className={`absolute top-0.5 left-0.5 size-3.5 rounded-full motion-safe:transition-transform motion-safe:duration-120 ${checked ? "translate-x-4 bg-on-light" : "bg-ink-2"}`}
      />
    </button>
  );
}
