import { type ReactNode, useLayoutEffect, useRef, useState } from "react";

// Pinned is a page whose top stays in place while what is under it scrolls. A new page starts at
// its own top.
export function Pinned({
  top,
  page,
  children,
}: {
  top: ReactNode;
  page: string;
  children: ReactNode;
}) {
  const box = useRef<HTMLDivElement>(null);
  // The room the scrollbar takes from what scrolls, left beside the top too, so both line up.
  const [gutter, setGutter] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new page is a new box
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => setGutter(el.offsetWidth - el.clientWidth);
    measure();
    const sized = new ResizeObserver(measure);
    sized.observe(el);
    return () => sized.disconnect();
  }, [page]);
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col">
      <div style={{ paddingRight: gutter }} className="flex-none">
        {top}
      </div>
      <div
        key={page}
        ref={box}
        data-scrolls
        className="min-h-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]"
      >
        {children}
      </div>
    </div>
  );
}
