import type { ReactNode } from "react";
import { ghostButton } from "@/components/button";
import { Icon, type IconName } from "@/components/icons";

// SectionHead is a profile section's title, with an action at its right edge.
export function SectionHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="mt-5 mb-1 flex h-7.5 items-center">
      <h2 className="flex-1 text-[12.5px] font-medium text-label">{title}</h2>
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
    <button type="button" className={`${ghostButton} h-7! px-2!`} onClick={onClick}>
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
      className="motion-state -mx-1.5 flex min-h-14 w-[calc(100%+12px)] items-center gap-3 rounded-lg px-1.5 py-2 text-left hover:bg-field"
    >
      <span className="flex w-5 flex-none justify-center text-muted">
        <Icon name={icon} size={17} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col leading-snug">
        <span className="truncate font-mono text-[13.5px]">{name}</span>
        {detail && <span className="truncate text-[12.5px] text-label">{detail}</span>}
      </span>
      <span className="flex-none text-hint">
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
    <div className="flex h-10 items-center gap-2.5 rounded-lg border border-dashed border-tile px-2.5 text-[13px] text-label">
      <Icon name={icon} size={15} />
      <span className="flex-1">{children}</span>
      {action}
    </div>
  );
}
