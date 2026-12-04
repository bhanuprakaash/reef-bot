import { type ReactNode, useId } from "react";

export function Field({ label, children }: { label: string; children: (id: string) => ReactNode }) {
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <label htmlFor={id} className="pl-1 text-xs text-label">
        {label}
      </label>
      {children(id)}
    </div>
  );
}
