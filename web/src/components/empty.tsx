import type { ReactNode } from "react";
import { Button } from "@/components/button";
import { Icon, type IconName } from "@/components/icons";
import { said } from "@/lib/api-client";

// Empty is what a view shows in place of a list with nothing in it: what will appear here and,
// where there is one, the way to start (children).
export function Empty({
  icon,
  title,
  detail,
  children,
}: {
  icon: IconName;
  title: string;
  detail: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center gap-1 px-6 py-12 text-center">
      <span className="mb-2 flex size-10 items-center justify-center rounded-xl border border-line-2 bg-s1 text-ink-2">
        <Icon name={icon} />
      </span>
      <span className="text-sm font-medium [overflow-wrap:anywhere]">{title}</span>
      <span className="max-w-75 text-13 text-ink-2">{detail}</span>
      {children && <span className="mt-3">{children}</span>}
    </div>
  );
}

// NotLoaded is the same frame for a view that couldn't load: why, and Try again.
export function NotLoaded({
  what,
  error,
  busy,
  onRetry,
}: {
  what: string;
  error: unknown;
  busy: boolean;
  onRetry: () => void;
}) {
  return (
    <div role="alert">
      <Empty icon="info" title={`Couldn't load ${what}`} detail={said(error)}>
        <Button variant="secondary" busy={busy} onClick={onRetry}>
          Try again
        </Button>
      </Empty>
    </div>
  );
}
