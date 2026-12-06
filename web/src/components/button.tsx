import type { ButtonHTMLAttributes } from "react";

const base =
  "motion-state inline-flex h-7.5 flex-none items-center justify-center gap-1.5 rounded-lg px-3 text-[13px] disabled:opacity-50";
export const primaryButton = `${base} bg-accent text-accent-ink hover:bg-white`;
export const secondaryButton = `${base} bg-button text-ink hover:bg-segment`;
export const ghostButton = `${base} px-2 text-muted hover:bg-button hover:text-ink`;
export const dangerButton = `${base} px-2 text-del hover:bg-del-bg`;

// dangerSolidButton confirms a deletion: filled in the delete red.
export const dangerSolidButton = `${base} bg-del px-3.5 font-medium text-bg hover:bg-del/85`;

const variants = {
  primary: primaryButton,
  secondary: secondaryButton,
  ghost: ghostButton,
  danger: dangerButton,
};

export function Button({
  variant = "primary",
  className = "",
  ...props
}: { variant?: keyof typeof variants } & ButtonHTMLAttributes<HTMLButtonElement>) {
  return <button type="button" className={`${variants[variant]} ${className}`} {...props} />;
}

// roundButton is the composer's Send and Stop and the side panel's pills: round, pressed at .97.
export const roundButton =
  "motion-press flex size-7.5 flex-none items-center justify-center rounded-full disabled:opacity-50";

// refuse turns a refusing control red on hover and keyboard focus only.
export const refuse = "hover:text-danger focus-visible:text-danger";

// quiet is the one style of a message's inline actions: Undo, Open, Retire, Details.
export const quiet = "motion-state text-[13px] text-muted hover:text-ink disabled:opacity-50";
