import { useEffect, useRef } from "react";
import { Icon, type IconName } from "@/components/icons";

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
  const menu = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // The row that holds the menu keeps it: its button toggles it, a right-click keeps it open.
    const away = (e: MouseEvent) => {
      if (!menu.current?.parentElement?.contains(e.target as Node)) onClose();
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
    <div
      ref={menu}
      role="menu"
      aria-label={label}
      className={`absolute z-20 rounded-xl border border-tile bg-popover p-1 shadow-[0_12px_32px_rgba(0,0,0,.45)] ${className}`}
    >
      {items.map((item) => (
        <button
          key={item.label}
          type="button"
          role="menuitem"
          onClick={() => {
            onClose();
            item.onSelect();
          }}
          className={`motion-state flex h-8 w-full items-center gap-2 rounded-lg px-2.5 text-left text-[13px] hover:bg-button ${item.danger ? "text-del" : ""}`}
        >
          <Icon name={item.icon} size={14} />
          {item.label}
        </button>
      ))}
    </div>
  );
}
