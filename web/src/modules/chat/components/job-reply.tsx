import type { CSSProperties } from "react";
import type { JobBadge } from "@/api.gen";
import { Crab } from "@/components/crab";
import { badge, botBubble } from "@/modules/chat/components/bubble";
import { BotText } from "@/modules/chat/components/markdown";
import { kindLabel, stateLabel } from "@/utils/job";

// A bot's reply to jobs that ended: a badge per job in the crab's clay, each opening its job in the
// side panel, then the bubble.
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
    <div data-from="bot" className="flex flex-col gap-1.5">
      <div className="flex gap-1.5 self-start">
        {jobs.map((j) => (
          <button
            key={j.id}
            type="button"
            aria-label={`Open job ${j.id}`}
            onClick={() => onOpen(j.id)}
            style={{ "--bot": "var(--color-brand-claude)" } as CSSProperties}
            className={badge}
          >
            <Crab size={14} cut="var(--color-crab-bg)" />
            {kindLabel(j.kind)} {j.id} · {stateLabel(j.state)}
          </button>
        ))}
      </div>
      <div className={botBubble}>
        <BotText text={text} />
      </div>
    </div>
  );
}
