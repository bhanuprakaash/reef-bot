import type { ReactNode } from "react";

// The one dialog shell: a native <dialog> (Escape, focus and the backdrop come with it).
export function Modal({
  label,
  onClose,
  className = "max-w-md",
  children,
}: {
  label: string;
  onClose: () => void;
  className?: string;
  children: ReactNode;
}) {
  return (
    <dialog
      ref={(el) => {
        if (el && !el.open) el.showModal();
      }}
      aria-label={label}
      onClose={onClose}
      className={`modal m-auto max-h-[calc(100vh-48px)] w-full rounded-2xl border border-button bg-dialog p-6 text-ink open:flex shadow-[0_24px_80px_rgba(0,0,0,.6),inset_0_1px_0_rgb(255_255_255/.04)] backdrop:bg-scrim ${className}`}
    >
      {children}
    </dialog>
  );
}
