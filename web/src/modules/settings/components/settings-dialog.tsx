import { type ReactNode, useState } from "react";
import { iconButton, row, selectedRow } from "@/components/button";
import { Icon, type IconName } from "@/components/icons";
import { Modal } from "@/components/modal";
import { Backups } from "@/modules/settings/components/backups";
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
  { name: "Reef agent", icon: "code", page: () => <CodingAgent /> },
  { name: "Shared memory", icon: "users", page: () => <SharedMemory /> },
  { name: "Usage", icon: "chart", page: () => <Usage /> },
  { name: "Backups", icon: "clock", page: () => <Backups /> },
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
        className="flex w-58 flex-none flex-col gap-0.5 border-r border-line bg-s0 px-3 py-4"
      >
        <span className="px-2.5 pt-1.5 pb-3.5 text-sm font-medium">Settings</span>
        {pages.map((p) => (
          <button
            key={p.name}
            type="button"
            aria-current={p.name === open ? "page" : undefined}
            onClick={() => setOpen(p.name)}
            className={`flex h-8 items-center gap-2.5 px-2.5 text-left text-sm ${p.name === open ? selectedRow : `${row} text-ink-2 hover:text-ink`}`}
          >
            <Icon name={p.icon} />
            {p.name}
          </button>
        ))}
      </nav>
      <div className="min-h-0 min-w-0 flex-1">{pages.find((p) => p.name === open)?.page()}</div>
      <button
        type="button"
        aria-label="Close settings"
        onClick={onClose}
        className={`${iconButton} absolute top-3.5 right-3.5 size-8`}
      >
        <Icon name="x" />
      </button>
    </Modal>
  );
}
