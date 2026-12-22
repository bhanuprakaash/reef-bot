import { type KeyboardEvent, useLayoutEffect, useRef, useState } from "react";

export const tabs = ["General", "Connections", "Memory", "Skills", "Artifacts"] as const;
export type Tab = (typeof tabs)[number];

// ProfileTabs is the tab bar. The underline is one element under the active tab, moved by its
// left and width. Tab stops at the open tab; Left, Right, Home and End move between them and open
// the one they reach.
export function ProfileTabs({ tab, onTab }: { tab: Tab; onTab: (tab: Tab) => void }) {
  const buttons = useRef<Partial<Record<Tab, HTMLButtonElement | null>>>({});
  const [line, setLine] = useState({ left: 0, width: 0 });
  useLayoutEffect(() => {
    const button = buttons.current[tab];
    if (!button) return;
    // Tabs are fractions of a pixel wide, which offsetWidth rounds.
    const place = () => {
      const bar = button.parentElement?.getBoundingClientRect();
      const { left, width } = button.getBoundingClientRect();
      setLine({ left: left - (bar?.left ?? 0), width });
    };
    place();
    const watch = new ResizeObserver(place);
    watch.observe(button);
    return () => watch.disconnect();
  }, [tab]);
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
    const at = tabs.indexOf(tab);
    const to = {
      ArrowLeft: at - 1,
      ArrowRight: at + 1,
      Home: 0,
      End: tabs.length - 1,
    }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    const next = tabs[(to + tabs.length) % tabs.length];
    onTab(next);
    buttons.current[next]?.focus();
  };
  return (
    <div
      role="tablist"
      aria-label="Profile sections"
      onKeyDown={onKeyDown}
      className="relative mt-1 flex border-b border-line"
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
          tabIndex={t === tab ? 0 : -1}
          onClick={() => onTab(t)}
          className={`motion-state h-10 rounded-t-lg px-3 text-13 -outline-offset-4 hover:bg-s2 active:bg-s3 ${t === tab ? "font-medium text-ink" : "text-ink-2 hover:text-ink"}`}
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
