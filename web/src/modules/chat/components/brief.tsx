import type { CSSProperties, ReactNode } from "react";
import { type Brief as BriefData, TimerRoutine } from "@/api.gen";
import { botBubble } from "@/modules/chat/components/bubble";
import { clock } from "@/utils/time";

function Icon({
  size,
  className,
  children,
}: {
  size: number;
  className?: string;
  children: ReactNode;
}) {
  return (
    <svg
      aria-hidden="true"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
    >
      {children}
    </svg>
  );
}

// A timer run's message: a badge in the bot's colour that opens the timer in Work, then the
// bubble with the status lines above its text, or the error box of a run that couldn't run.
export function Brief({
  brief,
  text,
  zone,
  colour,
  onOpen,
}: {
  brief: BriefData;
  text: string;
  zone: string;
  colour: string;
  onOpen: (timer: number) => void;
}) {
  return (
    <div data-from="bot" className="flex flex-col items-center gap-2">
      <button
        type="button"
        aria-label={brief.kind === TimerRoutine ? `Open ${brief.name} routine` : "Open Work"}
        onClick={() => onOpen(brief.timer)}
        style={{ "--bot": colour } as CSSProperties}
        className="inline-flex h-6.5 items-center gap-1.5 rounded-full border border-(--bot)/50 bg-(--bot)/15 pr-2.5 pl-2 text-xs font-medium text-(--bot)"
      >
        <Icon size={12}>
          <path d="M17 2l4 4-4 4" />
          <path d="M3 11V9a3 3 0 0 1 3-3h15" />
          <path d="M7 22l-4-4 4-4" />
          <path d="M21 13v2a3 3 0 0 1-3 3H3" />
        </Icon>
        {brief.name} · {clock(brief.ran, zone)}
      </button>
      {brief.error ? (
        <div
          role="alert"
          className="flex max-w-155 items-start gap-2.5 self-start rounded-2xl border border-danger/40 bg-card px-4 py-3 text-sm text-del"
        >
          <Icon size={16} className="mt-0.5 flex-none">
            <circle cx="12" cy="12" r="9" />
            <path d="M12 8v5M12 16.5v.01" />
          </Icon>
          <span>{brief.error}</span>
        </div>
      ) : (
        <div className={`${botBubble} flex flex-col gap-2`}>
          {brief.lines.map((line) => (
            <span key={line} className="text-[13px] text-muted">
              {line}
            </span>
          ))}
          <span>{text}</span>
        </div>
      )}
    </div>
  );
}
