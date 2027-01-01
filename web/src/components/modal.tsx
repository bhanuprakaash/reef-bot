import { type ReactNode, useEffect, useRef } from "react";

// The one dialog shell: a native <dialog> (Escape, focus and the backdrop come with it). It takes the
// focus itself as it opens: left to the browser that is Close, which WebKit then draws with the focus
// ring. Tab goes on to the first control, ring and all.
export function Modal({
  label,
  onClose,
  className = "max-w-md",
  held = false,
  children,
}: {
  label: string;
  onClose: () => void;
  className?: string;
  // Escape and the backdrop leave it open.
  held?: boolean;
  children: ReactNode;
}) {
  // A click that starts and ends outside the box closes it; a drag out of a field doesn't.
  const downOutside = useRef(false);
  const outside = (el: HTMLDialogElement, x: number, y: number) => {
    const r = el.getBoundingClientRect();
    return x < r.left || x > r.right || y < r.top || y > r.bottom;
  };
  // The key is refused, not the dialog's cancel, which a second Escape in a row gets past; and at the
  // window, since a button that becomes disabled drops the focus out of the dialog.
  useEffect(() => {
    if (!held) return;
    const keep = (e: KeyboardEvent) => e.key === "Escape" && e.preventDefault();
    window.addEventListener("keydown", keep);
    return () => window.removeEventListener("keydown", keep);
  }, [held]);
  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: Escape already closes a native dialog; this is the backdrop's click
    <dialog
      ref={(el) => {
        if (!el || el.open) return;
        el.showModal();
        el.focus();
      }}
      tabIndex={-1}
      aria-label={label}
      // A field saves as it loses the focus. WebKit takes the field away without a blur when Escape
      // closes the dialog, and what was typed would be lost.
      onCancel={() => (document.activeElement as HTMLElement).blur()}
      // React also sends a dialog the close of one opened from inside it.
      onClose={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
      onPointerDown={(e) => {
        downOutside.current =
          e.target === e.currentTarget && outside(e.currentTarget, e.clientX, e.clientY);
      }}
      onClick={(e) => {
        if (
          !held &&
          downOutside.current &&
          e.target === e.currentTarget &&
          outside(e.currentTarget, e.clientX, e.clientY)
        )
          e.currentTarget.close();
        downOutside.current = false;
      }}
      className={`modal m-auto max-h-[calc(100vh-48px)] w-full rounded-2xl border border-line-2 bg-s1 p-6 text-ink outline-none open:flex backdrop:bg-scrim ${className}`}
    >
      {children}
    </dialog>
  );
}
