import type { ReactNode } from "react";
import { Icon } from "@/components/icons";

// The header and footer every small dialog shares, inside a Modal with p-0!.
export function DialogHeader({
  title,
  sub,
  mono = false,
  onClose,
}: {
  title: string;
  sub?: string;
  mono?: boolean;
  onClose: () => void;
}) {
  return (
    <div className="flex flex-none items-center gap-2.5 border-b border-line pt-4.5 pr-5 pb-3.5 pl-5">
      <div className="flex min-w-0 flex-1 flex-col leading-snug">
        <h2 className={`truncate text-base font-medium ${mono ? "font-mono" : ""}`}>{title}</h2>
        {sub && <span className="truncate text-[12.5px] text-label">{sub}</span>}
      </div>
      <button
        type="button"
        aria-label="Close"
        className="motion-state flex size-7.5 flex-none items-center justify-center rounded-lg text-muted hover:bg-tilebg hover:text-ink"
        onClick={onClose}
      >
        <Icon name="x" size={15} />
      </button>
    </div>
  );
}

export function DialogFooter({
  className = "",
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={`flex flex-none items-center gap-2 border-t border-line px-5 py-3 ${className}`}
    >
      {children}
    </div>
  );
}
