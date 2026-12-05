import type { ReactNode } from "react";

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
      className={`m-auto max-h-[calc(100vh-48px)] w-full rounded-[22px] border border-composer-line bg-popover p-6 text-ink open:flex shadow-[0_18px_48px_rgba(0,0,0,.55)] backdrop:bg-scrim ${className}`}
    >
      {children}
    </dialog>
  );
}
