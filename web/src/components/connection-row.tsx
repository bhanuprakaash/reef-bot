import type { ReactNode } from "react";

// The connections as one list; every row has the same height, whatever its state.
export function ConnectionList({ children }: { children: ReactNode }) {
  return <div className="mt-3 rounded-xl border border-line-2 bg-s1 empty:hidden">{children}</div>;
}

// A connection in the list: its logo, its name and what it reads, then its state, if there is one to
// tell. children are its controls, at the right. below opens under the row, for a step the
// owner is in the middle of.
export function ConnectionRow({
  name,
  logo,
  reads,
  state,
  tone = "text-ink-2",
  children,
  below,
}: {
  name: string;
  logo: ReactNode;
  reads: string;
  state?: ReactNode;
  tone?: string;
  children?: ReactNode;
  below?: ReactNode;
}) {
  return (
    <section aria-label={name} className="group">
      <div className="flex h-16 items-center gap-3 border-t border-line px-3.5 group-first:border-t-0">
        <span
          aria-hidden="true"
          className="flex size-9 flex-none items-center justify-center rounded-lg bg-s3 text-white"
        >
          {logo}
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex min-w-0 items-baseline gap-2">
            <span className="flex-none text-sm/5">{name}</span>
            <span className="truncate text-xs/5 text-ink-3">{reads}</span>
          </span>
          {state && <span className={`truncate text-xs/4.5 ${tone}`}>{state}</span>}
        </span>
        <span className="flex flex-none items-center gap-2">{children}</span>
      </div>
      {below && <div className="border-t border-line py-3.5 pr-3.5 pl-15.5">{below}</div>}
    </section>
  );
}
