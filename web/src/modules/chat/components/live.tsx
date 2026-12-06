import type { ReactNode } from "react";

// Live wraps an item that arrived after the chat loaded, so it fades in with a rise; an item that
// was there on load or on switching bots renders as it is.
export function Live({ on, children }: { on: boolean; children: ReactNode }) {
  return on ? <div className="motion-enter flex flex-col">{children}</div> : children;
}
