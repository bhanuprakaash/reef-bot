import { useState } from "react";
import { iconButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { menu, menuItem } from "@/components/popup-menu";

// A three-dots button whose menu holds actions; the menu closes after one is chosen.
export function MoreMenu({
  label,
  items,
}: {
  label: string;
  items: { label: string; onSelect: () => void; disabled?: boolean }[];
}) {
  const [open, setOpen] = useState(false);
  return (
    <span className="relative flex-none">
      <button
        type="button"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={`${iconButton} size-7`}
      >
        <Icon name="more" />
      </button>
      {open && (
        <div role="menu" className={`absolute top-8 right-0 z-10 min-w-36 ${menu}`}>
          {items.map((item) => (
            <button
              key={item.label}
              type="button"
              role="menuitem"
              disabled={item.disabled}
              onClick={() => {
                setOpen(false);
                item.onSelect();
              }}
              className={menuItem}
            >
              {item.label}
            </button>
          ))}
        </div>
      )}
    </span>
  );
}
