import type { ReactNode } from "react";

// A connection as a card: its logo, name and one line under the name; status sits beside the name,
// aside at the header's right (a switch); children stack under the header, left-aligned, so long states and
// buttons get the card's full width.
export function ConnectionCard({
  name,
  logo,
  detail,
  status,
  aside,
  children,
}: {
  name: string;
  logo: ReactNode;
  detail: string;
  status?: ReactNode;
  aside?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <section
      aria-label={name}
      className="flex flex-col gap-3 rounded-xl border border-line-2 bg-s1 p-4"
    >
      <div className="flex items-center gap-3">
        <span
          aria-hidden="true"
          className="flex size-11 flex-none items-center justify-center rounded-xl bg-s3 text-white"
        >
          {logo}
        </span>
        <span className="flex min-w-0 flex-1 flex-col leading-snug">
          <span className="flex items-center gap-2.5">
            <span className="text-[15px]">{name}</span>
            {status}
          </span>
          <span className="text-[12.5px] text-ink-2">{detail}</span>
        </span>
        {aside}
      </div>
      {children}
    </section>
  );
}

// CardBody is the part under a card's header: a rule, then rows stacked left.
export function CardBody({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-col items-start gap-2.5 border-t border-line pt-3 text-[12.5px] leading-snug">
      {children}
    </div>
  );
}
