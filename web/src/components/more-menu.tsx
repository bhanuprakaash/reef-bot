import { useState } from "react";
import { iconButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { type PopupItem, PopupMenu } from "@/components/popup-menu";

// A three-dots button whose menu holds actions; the menu closes after one is chosen.
export function MoreMenu({ label, items }: { label: string; items: PopupItem[] }) {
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
        <PopupMenu
          label={label}
          items={items}
          onClose={() => setOpen(false)}
          className="top-8 right-0 min-w-36"
        />
      )}
    </span>
  );
}
