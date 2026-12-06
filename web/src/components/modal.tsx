import { type ReactNode, useRef } from "react";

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
  // A click that starts and ends outside the box closes it; a drag out of a field doesn't.
  const downOutside = useRef(false);
  const outside = (el: HTMLDialogElement, x: number, y: number) => {
    const r = el.getBoundingClientRect();
    return x < r.left || x > r.right || y < r.top || y > r.bottom;
  };
  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: Escape already closes a native dialog; this is the backdrop's click
    <dialog
      ref={(el) => {
        if (el && !el.open) el.showModal();
      }}
      aria-label={label}
      onClose={onClose}
      onPointerDown={(e) => {
        downOutside.current =
          e.target === e.currentTarget && outside(e.currentTarget, e.clientX, e.clientY);
      }}
      onClick={(e) => {
        if (
          downOutside.current &&
          e.target === e.currentTarget &&
          outside(e.currentTarget, e.clientX, e.clientY)
        )
          e.currentTarget.close();
        downOutside.current = false;
      }}
      className={`modal m-auto max-h-[calc(100vh-48px)] w-full rounded-2xl border border-button bg-dialog p-6 text-ink open:flex shadow-[0_24px_80px_rgba(0,0,0,.6),inset_0_1px_0_rgb(255_255_255/.04)] backdrop:bg-scrim ${className}`}
    >
      {children}
    </dialog>
  );
}
