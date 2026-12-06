import type { ReactNode } from "react";

// A connection as a card: its logo, name and what it reads; then who provides it on the left and
// whatever the page needs on the right (its state and Check again in Settings, a switch on a
// bot's profile).
export function ConnectionCard({
  name,
  logo,
  reads,
  from,
  children,
}: {
  name: string;
  logo: ReactNode;
  reads: string;
  from: string;
  children?: ReactNode;
}) {
  return (
    <section aria-label={name} className="flex flex-col gap-3.5 rounded-xl bg-card p-4">
      <div className="flex items-center gap-3">
        <span
          aria-hidden="true"
          className="flex size-11 flex-none items-center justify-center rounded-xl bg-tilebg text-white"
        >
          {logo}
        </span>
        <span className="flex min-w-0 flex-1 flex-col leading-snug">
          <span className="text-[15px]">{name}</span>
          <span className="text-[12.5px] text-label">{reads}</span>
        </span>
      </div>
      <div className="flex min-h-7 items-center gap-2 border-t border-line pt-3">
        <span className="flex-none text-[12.5px] whitespace-nowrap text-hint">{from}</span>
        <span className="flex min-w-0 flex-1 items-center justify-end gap-2 text-right">
          {children}
        </span>
      </div>
    </section>
  );
}
