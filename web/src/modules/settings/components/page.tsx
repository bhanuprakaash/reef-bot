import type { ReactNode } from "react";

// One Settings page: its title and one line on what it is for, with an optional tile before the
// title, a pill beside it and an action at the right; then its sections.
export function Page({
  title,
  lead,
  tile,
  pill,
  action,
  children,
}: {
  title: string;
  lead: string;
  tile?: ReactNode;
  pill?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="mx-auto max-w-160 px-10 pt-8 pb-7">
      <div className="flex items-center gap-4.5">
        {tile}
        <div className="flex min-w-0 flex-col gap-0.5">
          <div className="flex items-center gap-2.5">
            <h2 className="text-xl font-medium">{title}</h2>
            {pill}
          </div>
          <p className="text-[13px] text-label">{lead}</p>
        </div>
        <span className="flex-1" />
        {action}
      </div>
      {children}
    </div>
  );
}

// PageTile is the 52px tile before a page's title.
export function PageTile({
  className = "bg-box",
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <span className={`flex size-13 flex-none items-center justify-center rounded-xl ${className}`}>
      {children}
    </span>
  );
}

export function Section({
  label,
  count,
  children,
}: {
  label: string;
  count?: number;
  children: ReactNode;
}) {
  return (
    <section>
      <h3 className="mt-7 mb-0.5 flex h-7.5 items-center text-[12.5px] font-medium text-label">
        {label}
        {count !== undefined && <span className="ml-1.5 font-normal text-hint">{count}</span>}
      </h3>
      {children}
    </section>
  );
}

// Rows are a group with no box: hairlines between its rows.
export const rows = "divide-y divide-line";

// Row is a label column, the value, and the control at the right.
export function Row({
  label,
  action,
  children,
}: {
  label: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="flex min-h-13 items-center gap-3 py-1.5">
      <span className="w-37.5 flex-none text-[13.5px] text-muted">{label}</span>
      <span className="flex min-w-0 flex-1 flex-col leading-snug">{children}</span>
      {action}
    </div>
  );
}

// Pill is a state beside a title: a dot and a word, in the state's colour.
export function Pill({ tone, children }: { tone: "ok" | "warn"; children: ReactNode }) {
  return (
    <span
      className={`inline-flex h-6 flex-none items-center gap-1.5 rounded-full px-2.5 text-[12.5px] ${tone === "ok" ? "bg-ok/10 text-ok" : "bg-warn/10 text-warn"}`}
    >
      <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
      {children}
    </span>
  );
}

export const mono = "font-mono text-[13px]";
export const sub = "text-[12.5px] text-label";
