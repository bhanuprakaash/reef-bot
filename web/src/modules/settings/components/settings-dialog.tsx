import { type ReactNode, useState } from "react";
import { Modal } from "@/components/modal";
import { ClaudePage } from "@/modules/settings/components/claude-page";
import { CodingAgent } from "@/modules/settings/components/coding-agent";
import { Connections } from "@/modules/settings/components/connections";
import { General } from "@/modules/settings/components/general";
import { SharedMemory } from "@/modules/settings/components/shared-memory";
import { Usage } from "@/modules/settings/components/usage";

const pages: { name: string; page: () => ReactNode }[] = [
  { name: "General", page: () => <General /> },
  { name: "Claude", page: () => <ClaudePage /> },
  { name: "Connections", page: () => <Connections /> },
  { name: "Coding agent", page: () => <CodingAgent /> },
  { name: "Shared memory", page: () => <SharedMemory /> },
  { name: "Usage", page: () => <Usage /> },
];

// Settings: a list of pages on the left, the open one on the right. It opens on General.
export function SettingsDialog({ onClose }: { onClose: () => void }) {
  const [open, setOpen] = useState(pages[0].name);
  return (
    <Modal
      label="Settings"
      onClose={onClose}
      className="h-[calc(100vh-80px)] max-w-230 overflow-hidden p-0!"
    >
      <nav
        aria-label="Settings sections"
        className="flex w-52.5 flex-none flex-col gap-0.5 border-r border-line px-2.5 py-5"
      >
        <span className="px-3 pb-3 text-[17px] font-medium">Settings</span>
        {pages.map((p) => (
          <button
            key={p.name}
            type="button"
            aria-current={p.name === open ? "page" : undefined}
            onClick={() => setOpen(p.name)}
            className={`rounded-[10px] px-3 py-2 text-left text-sm ${p.name === open ? "bg-selected text-ink" : "text-muted hover:text-ink"}`}
          >
            {p.name}
          </button>
        ))}
      </nav>
      <div className="relative min-w-0 flex-1 overflow-y-auto">
        <button
          type="button"
          aria-label="Close settings"
          onClick={onClose}
          className="absolute top-4.5 right-4.5 flex size-8.5 items-center justify-center rounded-full text-muted hover:bg-field hover:text-ink"
        >
          <svg
            aria-hidden="true"
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
          >
            <path d="M6 6l12 12M18 6L6 18" />
          </svg>
        </button>
        {pages.find((p) => p.name === open)?.page()}
      </div>
    </Modal>
  );
}
