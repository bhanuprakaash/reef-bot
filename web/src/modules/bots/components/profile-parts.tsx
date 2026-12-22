import type { ReactNode } from "react";
import { ghostButton, row } from "@/components/button";
import { Icon, type IconName } from "@/components/icons";

// SectionHead is a profile section's title, with an action at its right edge.
export function SectionHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="mt-5 mb-1 flex h-8 items-center">
      <h2 className="flex-1 text-xs font-medium text-ink-2">{title}</h2>
      {children}
    </div>
  );
}

export function GhostAction({
  icon,
  onClick,
  children,
}: {
  icon: IconName;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button type="button" className={`${ghostButton} h-7!`} onClick={onClick}>
      <Icon name={icon} size={14} />
      {children}
    </button>
  );
}

// ListRow is a file or a skill: a neutral icon, its name in mono, one line under it, and a chevron.
export function ListRow({
  icon,
  name,
  detail,
  onOpen,
}: {
  icon: IconName;
  name: string;
  detail: string;
  onOpen: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onOpen}
      className={`${row} -mx-2 flex min-h-14 w-[calc(100%+16px)] items-center gap-3 px-2 py-2 text-left`}
    >
      <span className="flex w-5 flex-none justify-center text-ink-2">
        <Icon name={icon} size={17} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col leading-snug">
        <span className="truncate font-mono text-13">{name}</span>
        {detail && <span className="truncate text-xs text-ink-2">{detail}</span>}
      </span>
      <span className="flex-none text-ink-3">
        <Icon name="chevronRight" size={15} />
      </span>
    </button>
  );
}

// EmptyRow marks where things will appear: a dashed row with one line and, if any, one action.
export function EmptyRow({
  icon,
  children,
  action,
}: {
  icon: IconName;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="flex h-10 items-center gap-2.5 rounded-lg border border-dashed border-line-2 pr-1.5 pl-2.5 text-13 text-ink-2">
      <Icon name={icon} size={15} />
      <span className="flex-1">{children}</span>
      {action}
    </div>
  );
}
