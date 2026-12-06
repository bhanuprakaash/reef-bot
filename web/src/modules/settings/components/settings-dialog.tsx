import { Modal } from "@/components/modal";
import { CodingAgent } from "@/modules/settings/components/coding-agent";

// Settings so far has the one section.
export function SettingsDialog({ onClose }: { onClose: () => void }) {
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
        <span aria-current="page" className="rounded-[10px] bg-selected px-3 py-2 text-sm">
          Coding agent
        </span>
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
        <CodingAgent />
      </div>
    </Modal>
  );
}
