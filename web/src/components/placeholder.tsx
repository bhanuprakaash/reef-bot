import type { ReactNode } from "react";

// Placeholder holds the shape of what is loading, in its place and size, so nothing jumps when it
// arrives. It shows only once loading has taken 300 ms: a quick load never flashes it.
export function Placeholder({
  label,
  className = "",
  children,
}: {
  label: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div role="status" aria-busy="true" aria-label={label} className={`appear-late ${className}`}>
      {children}
    </div>
  );
}

// Block is one shape in it, sized by its class.
export function Block({ className }: { className: string }) {
  return (
    <span
      className={`block flex-none bg-s2 motion-safe:animate-placeholder ${className.includes("rounded") ? "" : "rounded-md"} ${className}`}
    />
  );
}

// Lines is a row's two lines of text, the name and the smaller one under it.
export function Lines({ name, detail }: { name: string; detail: string }) {
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-2">
      <Block className={`h-2.5 ${name}`} />
      <Block className={`h-2 ${detail}`} />
    </span>
  );
}
