import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Icon, type IconName } from "@/components/icons";

export const menu = "rounded-xl border border-line-2 bg-s2 p-1";
export const menuItem =
  "motion-state flex h-8 w-full items-center gap-2 rounded-lg px-2 text-left text-ui not-disabled:hover:bg-s3 not-disabled:active:bg-s4 disabled:text-ink-off";

export type PopupItem = {
  label: string;
  icon?: IconName;
  onSelect: () => void;
  danger?: boolean;
  disabled?: boolean;
  // A choice that is on or off: it shows a tick when on, and choosing it leaves the menu open.
  checked?: boolean;
};

// useDismiss closes an open menu on a click elsewhere, the focus moving elsewhere or Escape. holder is
// what keeps it open: the menu and its button. It listens on the document, as the Mac's WebKit doesn't
// focus a button that is clicked, so a menu's own keys and blur never come.
export function useDismiss(
  open: boolean,
  holder: () => Element | null | undefined,
  onClose: () => void,
) {
  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => {
      if (!holder()?.contains(e.target as Node)) onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      onClose();
    };
    document.addEventListener("mousedown", away);
    document.addEventListener("focusin", away);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("focusin", away);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, holder, onClose]);
}

// The menu of a ⋯ button, a row's right-click or a list of choices: positioned by its parent, closed
// by a choice, a click elsewhere, the focus moving elsewhere or Escape.
export function PopupMenu({
  label,
  items,
  onClose,
  className,
}: {
  label: string;
  items: PopupItem[];
  onClose: () => void;
  className: string;
}) {
  const box = useRef<HTMLDivElement>(null);
  // up opens the menu above its button, when below it the menu would run past the end of what
  // scrolls it (a dialog's page, the sidebar) or of the window.
  const [up, setUp] = useState(false);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    let end = innerHeight;
    for (let p = el.parentElement; p; p = p.parentElement) {
      if (getComputedStyle(p).overflowY !== "visible")
        end = Math.min(end, p.getBoundingClientRect().bottom);
    }
    const { bottom, height } = el.getBoundingClientRect();
    const above = el.parentElement?.getBoundingClientRect().top ?? 0;
    setUp(bottom > end && above > height);
  }, []);
  // The row that holds the menu keeps it: its button toggles it, a right-click keeps it open.
  useDismiss(true, () => box.current?.parentElement, onClose);
  return (
    <div
      ref={box}
      role="menu"
      aria-label={label}
      className={`absolute z-20 ${menu} ${className} ${up ? "top-auto! bottom-full mb-1" : ""}`}
    >
      {items.map((item) => (
        <button
          key={item.label}
          type="button"
          {...(item.checked === undefined
            ? { role: "menuitem" }
            : { role: "menuitemcheckbox", "aria-checked": item.checked })}
          disabled={item.disabled}
          onClick={() => {
            if (item.checked === undefined) onClose();
            item.onSelect();
          }}
          className={`${menuItem} ${item.danger ? "text-del" : ""}`}
        >
          {item.icon && <Icon name={item.icon} size={14} />}
          {item.label}
          {item.checked && <Icon name="check" size={14} className="ml-auto" />}
        </button>
      ))}
    </div>
  );
}
