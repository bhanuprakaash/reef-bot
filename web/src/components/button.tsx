import type { ButtonHTMLAttributes } from "react";
import { Icon } from "@/components/icons";

const base =
  "motion-state inline-flex h-8 flex-none items-center justify-center gap-1.5 rounded-lg text-ui whitespace-nowrap";
const filled = `${base} px-3 font-medium disabled:bg-s2 disabled:text-ink-off`;
// A busy light or red button turns grey but keeps its words readable; a busy grey one looks disabled.
const working = "aria-busy:disabled:bg-s4 aria-busy:disabled:text-ink";
const clear = `${base} px-2 disabled:text-ink-off`;
export const primaryButton = `${filled} ${working} bg-ink text-on-light not-disabled:hover:bg-white not-disabled:active:bg-ink-pressed`;
export const secondaryButton = `${filled} bg-s3 text-ink not-disabled:hover:bg-s4 not-disabled:active:bg-s5`;
export const ghostButton = `${clear} text-ink-2 not-disabled:hover:bg-s3 not-disabled:hover:text-ink not-disabled:active:bg-s4`;
export const dangerButton = `${clear} text-del not-disabled:hover:bg-s3 not-disabled:active:bg-s4`;

// dangerSolidButton confirms a deletion: filled in the delete red.
export const dangerSolidButton = `${filled} ${working} bg-del text-on-del not-disabled:hover:bg-del-hover not-disabled:active:bg-del-pressed`;

// iconButton holds one icon; its size (7 or 8) comes from where it is used.
export const iconButton =
  "motion-state flex flex-none items-center justify-center rounded-lg text-ink-2 hover:bg-s3 hover:text-ink active:bg-s4 aria-expanded:bg-s3 aria-expanded:text-ink disabled:text-ink-off";

// row is a clickable line on the window or a panel; selectedRow is the one that is open.
export const row = "motion-state rounded-lg -outline-offset-2 hover:bg-s2 active:bg-s3";
export const selectedRow =
  "motion-state rounded-lg -outline-offset-2 bg-s3 hover:bg-s4 active:bg-s5";

const variants = {
  primary: primaryButton,
  secondary: secondaryButton,
  ghost: ghostButton,
  danger: dangerButton,
  delete: dangerSolidButton,
};

// busy is a button whose work is on its way: it spins and can't be pressed again.
export function Button({
  variant = "primary",
  className = "",
  busy,
  disabled,
  children,
  ...props
}: {
  variant?: keyof typeof variants;
  busy?: boolean;
} & ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      className={`${variants[variant]} ${className}`}
      aria-busy={busy || undefined}
      disabled={disabled || busy}
      {...props}
    >
      {busy && <Icon name="running" size={14} className="motion-safe:animate-spin" />}
      {children}
    </button>
  );
}

// The composer's Send and Stop (pressPrimary) and the chat's scroll-down (pressButton) are round: an
// icon, pressed at .97.
const press = "motion-press flex size-8 flex-none items-center justify-center rounded-full";
export const pressButton = `${press} bg-s3 text-ink hover:bg-s4 active:bg-s5`;
export const pressPrimary = `${press} bg-ink text-on-light not-disabled:hover:bg-white not-disabled:active:bg-ink-pressed disabled:bg-s4 disabled:text-ink-3`;

// refuse turns a refusing control red on hover and keyboard focus only.
export const refuse = "hover:text-danger focus-visible:text-danger";

// link is underlined text in the ink: what it does belongs to the sentence it ends.
export const link =
  "motion-state rounded text-ink underline underline-offset-3 hover:text-white active:opacity-70 disabled:text-ink-off";

// quiet is the one style of a message's inline actions: Undo, Open, Retire, Details.
export const quiet =
  "motion-state rounded text-ui text-ink-2 underline-offset-3 hover:text-ink hover:underline active:opacity-70 disabled:text-ink-off";
