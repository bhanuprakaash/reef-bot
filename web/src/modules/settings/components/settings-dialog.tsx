import { type ReactNode, useState } from "react";
import { Icon, type IconName } from "@/components/icons";
import { Modal } from "@/components/modal";
import { ClaudePage } from "@/modules/settings/components/claude-page";
import { CodingAgent } from "@/modules/settings/components/coding-agent";
import { Connections } from "@/modules/settings/components/connections";
import { General } from "@/modules/settings/components/general";
import { SharedMemory } from "@/modules/settings/components/shared-memory";
import { Usage } from "@/modules/settings/components/usage";

const pages: { name: string; icon: IconName; page: () => ReactNode }[] = [
  { name: "General", icon: "sliders", page: () => <General /> },
  { name: "Claude", icon: "spark", page: () => <ClaudePage /> },
  { name: "Connections", icon: "plug", page: () => <Connections /> },
  { name: "Reef coding agent", icon: "code", page: () => <CodingAgent /> },
  { name: "Shared memory", icon: "users", page: () => <SharedMemory /> },
  { name: "Usage", icon: "chart", page: () => <Usage /> },
];

// Settings: a list of pages on the left, the open one on the right. It opens on the page it is
// given.
export function SettingsDialog({ page, onClose }: { page: string; onClose: () => void }) {
  const [open, setOpen] = useState(page);
  return (
    <Modal
      label="Settings"
      onClose={onClose}
      className="h-190 max-w-[min(1040px,calc(100vw-48px))] overflow-hidden p-0!"
    >
      <nav
        aria-label="Settings sections"
        className="flex w-58 flex-none flex-col gap-0.5 border-r border-line bg-nav px-3 py-4"
      >
        <span className="px-2.5 pt-1.5 pb-3.5 text-[15px] font-medium">Settings</span>
        {pages.map((p) => (
          <button
            key={p.name}
            type="button"
            aria-current={p.name === open ? "page" : undefined}
            onClick={() => setOpen(p.name)}
            className={`motion-state flex h-8.5 items-center gap-2.5 rounded-lg px-2.5 text-left text-sm ${p.name === open ? "bg-selected text-ink" : "text-muted hover:bg-selected/60 hover:text-ink"}`}
          >
            <Icon name={p.icon} />
            {p.name}
          </button>
        ))}
      </nav>
      <div className="min-w-0 flex-1 overflow-y-auto">
        {pages.find((p) => p.name === open)?.page()}
      </div>
      <button
        type="button"
        aria-label="Close settings"
        onClick={onClose}
        className="motion-state absolute top-3.5 right-3.5 flex size-8 items-center justify-center rounded-lg text-muted hover:bg-tilebg hover:text-ink"
      >
        <Icon name="x" />
      </button>
    </Modal>
  );
}
