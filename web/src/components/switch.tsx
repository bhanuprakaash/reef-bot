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
      className={`motion-state relative h-5 w-8.5 flex-none rounded-full focus-visible:outline-2 focus-visible:outline-ink-2 disabled:opacity-50 ${checked ? "bg-ink" : "bg-s4"}`}
      {...props}
    >
      <span
        aria-hidden="true"
        className={`absolute top-0.5 left-0.5 size-4 rounded-full motion-safe:transition-transform motion-safe:duration-120 ${checked ? "translate-x-3.5 bg-on-light" : "bg-ink-2"}`}
      />
    </button>
  );
}
