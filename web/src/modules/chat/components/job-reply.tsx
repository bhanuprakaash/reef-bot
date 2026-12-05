import type { CSSProperties } from "react";
import type { JobBadge } from "@/api.gen";
import { Crab } from "@/components/crab";
import { badge, botBubble } from "@/modules/chat/components/bubble";
import { stateLabel } from "@/utils/job";

// A bot's reply to jobs that ended: a badge per job in the crab's clay, each opening its job in
// Work, then the bubble.
export function JobReply({
  jobs,
  text,
  onOpen,
}: {
  jobs: JobBadge[];
  text: string;
  onOpen: (job: string) => void;
}) {
  return (
    <div data-from="bot" className="flex flex-col items-center gap-2">
      {jobs.map((j) => (
        <button
          key={j.id}
          type="button"
          aria-label={`Open job ${j.id}`}
          onClick={() => onOpen(j.id)}
          style={{ "--bot": "var(--color-brand-claude)" } as CSSProperties}
          className={badge}
        >
          <Crab size={16} cut="var(--color-claude-bg)" />
          Job {j.id} · {stateLabel(j.state)}
        </button>
      ))}
      <p className={botBubble}>{text}</p>
    </div>
  );
}
