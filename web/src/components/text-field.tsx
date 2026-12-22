import type { ComponentProps } from "react";

const base = "text-ink outline-none placeholder:text-ink-3";
export const field =
  "motion-state rounded-lg border border-line-3 bg-s2 hover:border-s5 focus:border-ink-off aria-invalid:border-del disabled:border-line-2 disabled:bg-s1 disabled:text-ink-off";
// fieldBox is a search field's box, around its icon and input: a fill with no edge until it has the
// focus.
export const fieldBox =
  "motion-state rounded-lg border border-transparent bg-s2 hover:bg-s3 focus-within:border-ink-off";
const sizes = {
  sm: `h-8 px-3 text-ui ${field}`,
  md: `h-10 px-3 text-ui ${field}`,
  lg: `h-10 px-3 text-chat ${field}`,
  bare: "min-w-0 bg-transparent text-body",
};
const area = `px-3 py-2.5 resize-y ${field}`;
const areas = {
  md: `${area} text-ui`,
  // A card's text open for editing, in the type it is read in: a message in body, a skill's file in mono.
  body: `${area} text-body`,
  mono: `${area} font-mono text-code`,
  code: `min-h-[420px] flex-1 resize-y p-3.5 font-mono text-code leading-[1.7] ${field}`,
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
