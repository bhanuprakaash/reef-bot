import { useState } from "react";
import { Icon } from "@/components/icons";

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
        className="motion-state flex size-7 items-center justify-center rounded-lg text-muted hover:bg-button hover:text-ink"
      >
        <Icon name="more" />
      </button>
      {open && (
        <div
          role="menu"
          className="absolute top-8 right-0 z-10 min-w-36 rounded-lg border border-button bg-dialog p-1 shadow-[0_12px_32px_rgba(0,0,0,.45)]"
        >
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
              className="motion-state block w-full rounded-md px-3 py-1.5 text-left text-[13px] hover:bg-button disabled:opacity-50"
            >
              {item.label}
            </button>
          ))}
        </div>
      )}
    </span>
  );
}
