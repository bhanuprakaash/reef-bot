import type { ComponentProps } from "react";

const base = "text-ink outline-none placeholder:text-ink-3";
export const field =
  "motion-state rounded-lg border border-line-3 bg-s2 hover:border-ink-3 focus:border-ink focus:inset-ring focus:inset-ring-ink aria-invalid:border-del aria-invalid:focus:inset-ring-del disabled:border-line-2 disabled:bg-s1 disabled:text-ink-off";
// fieldBox is the same box around a field with an icon in it, which holds the focus itself.
export const fieldBox =
  "motion-state rounded-lg border border-line-3 bg-s2 hover:border-ink-3 focus-within:border-ink focus-within:inset-ring focus-within:inset-ring-ink";
const sizes = {
  sm: `h-8 px-3 text-13 ${field}`,
  md: `h-10 px-3 text-13 ${field}`,
  lg: `h-10 px-3 text-base ${field}`,
  bare: "min-w-0 bg-transparent text-sm",
};
const areas = {
  md: `px-3 py-2.5 text-13 leading-normal resize-y ${field}`,
  code: `min-h-[420px] flex-1 resize-y p-3.5 font-mono text-13 leading-[1.7] ${field}`,
  bare: "resize-none bg-transparent",
};

export function TextField({
  size = "md",
  width = "w-full",
  className = "",
  ...props
}: { size?: keyof typeof sizes; width?: string } & Omit<ComponentProps<"input">, "size">) {
  return <input className={`${base} ${width} ${sizes[size]} ${className}`} {...props} />;
}

export function TextArea({
  variant = "md",
  className = "",
  ...props
}: { variant?: keyof typeof areas } & ComponentProps<"textarea">) {
  return <textarea className={`${base} w-full ${areas[variant]} ${className}`} {...props} />;
}
