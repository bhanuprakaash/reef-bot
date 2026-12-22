import type { ReactNode } from "react";
import { Creature } from "@/components/creature";

export function SectionHead({
  title,
  lead,
  children,
}: {
  title: string;
  lead: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex items-end gap-3">
      <div className="flex-1">
        <h2 className="text-xl font-medium">{title}</h2>
        <p className="mt-1 text-[13px] text-ink-2">{lead}</p>
      </div>
      {children}
    </div>
  );
}

export function Box({ children }: { children: ReactNode }) {
  return (
    <div className="divide-y divide-line overflow-hidden rounded-xl border border-line-2 bg-s1">
      {children}
    </div>
  );
}

export function Tile({
  className = "bg-s3",
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <span
      aria-hidden="true"
      className={`flex size-9 flex-none items-center justify-center rounded-lg ${className}`}
    >
      {children}
    </span>
  );
}

export function RowText({
  title,
  detail,
  mono,
  monoTitle,
  children,
}: {
  title: ReactNode;
  detail?: ReactNode;
  mono?: boolean;
  monoTitle?: boolean;
  children?: ReactNode;
}) {
  return (
    <span className="min-w-0 flex-1">
      <b className={`block text-[14px] font-normal ${monoTitle ? "font-mono text-[13px]" : ""}`}>
        {title}
      </b>
      {detail !== undefined && detail !== "" && (
        <i
          className={`block truncate text-[12.5px] not-italic text-ink-2 ${mono ? "font-mono" : ""}`}
        >
          {detail}
        </i>
      )}
      {children}
    </span>
  );
}

export const rowClass = "flex items-center gap-3 py-3 pl-3.5 pr-3";

export function Tag({
  tone = "plain",
  children,
}: {
  tone?: "ok" | "warn" | "bad" | "plain";
  children: ReactNode;
}) {
  const colours = {
    ok: "bg-ok-bg text-ok",
    warn: "bg-warn-bg text-warn",
    bad: "bg-del-bg text-del",
    plain: "bg-s3 text-ink-2",
  };
  return (
    <span className={`flex-none rounded-full px-[9px] py-0.5 text-xs ${colours[tone]}`}>
      {children}
    </span>
  );
}

type Bot = { id: number; name: string; look: string; colour: string };

export function UsedBy({ bots }: { bots: Bot[] }) {
  return (
    <span
      role="img"
      aria-label={`Used by ${bots.map((b) => b.name).join(", ")}`}
      className="mr-1 flex flex-none"
    >
      {bots.map((b) => (
        <span key={b.id} className="-ml-1.5 rounded-full bg-s1">
          <Creature look={b.look} colour={b.colour} size={24} />
        </span>
      ))}
    </span>
  );
}
