import { useLayoutEffect, useRef, useState } from "react";

export const tabs = ["General", "Connections", "Memory", "Skills", "Artifacts"] as const;
export type Tab = (typeof tabs)[number];

// ProfileTabs is the tab bar. The underline is one element under the active tab, moved by its
// left and width.
export function ProfileTabs({ tab, onTab }: { tab: Tab; onTab: (tab: Tab) => void }) {
  const buttons = useRef<Partial<Record<Tab, HTMLButtonElement | null>>>({});
  const [line, setLine] = useState({ left: 0, width: 0 });
  useLayoutEffect(() => {
    const button = buttons.current[tab];
    if (!button) return;
    const place = () => setLine({ left: button.offsetLeft, width: button.offsetWidth });
    place();
    const watch = new ResizeObserver(place);
    watch.observe(button);
    return () => watch.disconnect();
  }, [tab]);
  return (
    <div
      role="tablist"
      aria-label="Profile sections"
      className="relative mt-4.5 flex gap-0.5 border-b border-line px-2"
    >
      {tabs.map((t) => (
        <button
          key={t}
          ref={(el) => {
            buttons.current[t] = el;
          }}
          type="button"
          role="tab"
          id={`tab-${t}`}
          aria-selected={t === tab}
          aria-controls="tab-panel"
          onClick={() => onTab(t)}
          className={`motion-state h-9.5 px-3 text-[13.5px] ${t === tab ? "text-ink" : "text-label hover:text-ink"}`}
        >
          {t}
        </button>
      ))}
      <span
        aria-hidden="true"
        data-underline
        className="motion-layout absolute -bottom-px h-0.5 bg-ink"
        style={{ left: line.left, width: line.width }}
      />
    </div>
  );
}
