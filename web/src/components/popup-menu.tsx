import { useEffect, useRef } from "react";
import { Icon, type IconName } from "@/components/icons";

export const menu = "rounded-xl border border-line-2 bg-s2 p-1";
export const menuItem =
  "motion-state flex h-8 w-full items-center gap-2 rounded-lg px-2 text-left text-13 not-disabled:hover:bg-s3 not-disabled:active:bg-s4 disabled:text-ink-off";

export type PopupItem = {
  label: string;
  icon: IconName;
  onSelect: () => void;
  danger?: boolean;
};

// The menu of a row's ⋯ button or right-click: positioned by its parent, closed by a choice, a
// click elsewhere or Escape.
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
  useEffect(() => {
    // The row that holds the menu keeps it: its button toggles it, a right-click keeps it open.
    const away = (e: MouseEvent) => {
      if (!box.current?.parentElement?.contains(e.target as Node)) onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      onClose();
    };
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", onKey);
    };
  }, [onClose]);
  return (
    <div ref={box} role="menu" aria-label={label} className={`absolute z-20 ${menu} ${className}`}>
      {items.map((item) => (
        <button
          key={item.label}
          type="button"
          role="menuitem"
          onClick={() => {
            onClose();
            item.onSelect();
          }}
          className={`${menuItem} ${item.danger ? "text-del" : ""}`}
        >
          <Icon name={item.icon} size={14} />
          {item.label}
        </button>
      ))}
    </div>
  );
}
