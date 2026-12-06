import { useState } from "react";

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
        className="flex size-7 items-center justify-center rounded-full text-muted hover:bg-tile hover:text-ink"
      >
        <svg aria-hidden="true" width="16" height="16" viewBox="0 0 24 24" fill="currentColor">
          <circle cx="5" cy="12" r="1.8" />
          <circle cx="12" cy="12" r="1.8" />
          <circle cx="19" cy="12" r="1.8" />
        </svg>
      </button>
      {open && (
        <div
          role="menu"
          className="absolute top-8 right-0 z-10 min-w-36 rounded-xl border border-composer-line bg-popover p-1 shadow-[0_12px_32px_rgba(0,0,0,.45)]"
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
              className="block w-full rounded-lg px-3 py-2 text-left text-[13.5px] hover:bg-tile disabled:opacity-50"
            >
              {item.label}
            </button>
          ))}
        </div>
      )}
    </span>
  );
}
