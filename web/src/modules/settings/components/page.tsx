import type { ReactNode } from "react";

export const box = "divide-y divide-line overflow-hidden rounded-xl bg-box";
export const row = "flex min-h-14 items-center gap-3 px-4 py-3";

// One Settings page: its title and what it is for, then its parts.
export function Page({
  title,
  lead,
  children,
}: {
  title: string;
  lead: string;
  children: ReactNode;
}) {
  return (
    <div className="mx-auto flex max-w-150 flex-col gap-6.5 px-9 pt-8 pb-10">
      <div className="flex flex-col gap-1">
        <h2 className="text-xl font-medium">{title}</h2>
        <p className="text-[13px] text-label">{lead}</p>
      </div>
      {children}
    </div>
  );
}

export function Section({
  label,
  note,
  children,
}: {
  label: string;
  note?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-2">
      <span className="flex items-baseline gap-2 pl-1">
        <span className="text-[12.5px] font-medium text-label">{label}</span>
        {note && <span className="text-xs text-hint">{note}</span>}
      </span>
      {children}
    </div>
  );
}

export function RowText({ title, detail }: { title: ReactNode; detail?: ReactNode }) {
  return (
    <span className="flex min-w-0 flex-1 flex-col leading-snug">
      <span className="text-sm">{title}</span>
      {detail && <span className="truncate text-[12.5px] text-label">{detail}</span>}
    </span>
  );
}
