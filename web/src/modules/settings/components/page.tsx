import type { ReactNode } from "react";
import { Pinned } from "@/components/pinned";

// One Settings page: its title, which stays in place, with an optional tile before it, a pill beside it and an action at the
// right; then its sections.
export function Page({
  title,
  tile,
  pill,
  action,
  children,
}: {
  title: string;
  tile?: ReactNode;
  pill?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <Pinned
      page={title}
      top={
        <div className="mx-auto flex max-w-180 items-center gap-4.5 px-10 pt-8 pb-3">
          {tile}
          <div className="flex min-w-0 items-center gap-2.5">
            <h2 className="text-xl font-medium">{title}</h2>
            {pill}
          </div>
          <span className="flex-1" />
          {action}
        </div>
      }
    >
      <div className="mx-auto max-w-180 px-10 pb-7">{children}</div>
    </Pinned>
  );
}

// PageTile is the 52px tile before a page's title.
export function PageTile({
  className = "bg-s3",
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
    <section className="mt-7 first:mt-3">
      <h3 className="mb-0.5 flex h-8 items-center text-xs font-medium text-ink-2">
        {label}
        {count !== undefined && <span className="ml-1.5 font-normal text-ink-3">{count}</span>}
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
      <span className="w-37.5 flex-none text-13 text-ink-2">{label}</span>
      <span className="flex min-w-0 flex-1 flex-col leading-snug">{children}</span>
      {action}
    </div>
  );
}

// Pill is a state beside a title: a dot and a word, in the state's colour.
export function Pill({ tone, children }: { tone: "ok" | "warn"; children: ReactNode }) {
  return (
    <span
      className={`inline-flex h-6 flex-none items-center gap-1.5 rounded-full px-2.5 text-xs ${tone === "ok" ? "bg-ok/10 text-ok" : "bg-warn/10 text-warn"}`}
    >
      <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
      {children}
    </span>
  );
}

export const mono = "font-mono text-13";
export const sub = "text-xs text-ink-2";
