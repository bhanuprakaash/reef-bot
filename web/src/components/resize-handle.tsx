import { useRef } from "react";
import { SidebarLeast, SidebarMost } from "@/api.gen";
import { clampWidth, usualSidebarWidth } from "@/utils/sidebar-width";

const steps: Record<string, number> = { ArrowLeft: -16, ArrowRight: 16 };

// ResizeHandle is the sidebar's right edge: drag it, or focus it and use the arrow keys. A
// double-click goes back to the usual width. onDone gets the width to keep.
export function ResizeHandle({
  width,
  onWidth,
  onDone,
}: {
  width: number;
  onWidth: (px: number) => void;
  onDone: (px: number) => void;
}) {
  const from = useRef(width);
  const set = (px: number) => {
    onWidth(clampWidth(px));
    onDone(clampWidth(px));
  };
  return (
    // biome-ignore lint/a11y/useSemanticElements: an hr can't be dragged; a focusable separator is the ARIA window splitter
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize sidebar"
      aria-valuenow={width}
      aria-valuemin={SidebarLeast}
      aria-valuemax={SidebarMost}
      tabIndex={0}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        from.current = width;
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        // The sidebar starts at the window's left edge, so the pointer's x is its width.
        if (e.currentTarget.hasPointerCapture(e.pointerId)) onWidth(clampWidth(e.clientX));
      }}
      onLostPointerCapture={() => {
        // Saves wait in line, so the two of a double-click would hold up the width it sets.
        if (width !== from.current) onDone(width);
      }}
      onDoubleClick={() => set(usualSidebarWidth)}
      onKeyDown={(e) => {
        const step = steps[e.key];
        if (!step) return;
        e.preventDefault();
        set(width + step);
      }}
      className="group/resize absolute inset-y-0 -right-1 z-10 flex w-2 touch-none cursor-col-resize justify-center outline-none"
    >
      <span className="motion-state w-0.5 group-hover/resize:bg-s5 group-focus-visible/resize:bg-ink group-active/resize:bg-ink-off" />
    </div>
  );
}
