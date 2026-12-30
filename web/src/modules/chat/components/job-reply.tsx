import type { JobBadge } from "@/api.gen";
import { Crab } from "@/components/crab";
import { badge, botBubble } from "@/modules/chat/components/bubble";
import { BotText } from "@/modules/chat/components/markdown";
import { jobName, stateLabel } from "@/utils/job";

// A bot's reply to jobs that ended: a badge per job with its goal, centred in the bot's colour, each
// opening its job in the side panel, then the bubble.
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
      <div className="flex max-w-full flex-wrap justify-center gap-1.5 self-center">
        {jobs.map((j) => (
          <button
            key={j.id}
            type="button"
            aria-label={`Open job ${j.goal || jobName(j.kind)}, ${stateLabel(j.state)}`}
            onClick={() => onOpen(j.id)}
            className={`${badge} max-w-110 min-w-0`}
          >
            <Crab size={14} cut="color-mix(in srgb, var(--bot) 12%, var(--color-s0))" />
            <span className="min-w-0 truncate first-letter:uppercase">
              {j.goal || jobName(j.kind)}
            </span>
            <span className="flex-none">· {stateLabel(j.state)}</span>
          </button>
        ))}
      </div>
      <div className={botBubble}>
        <BotText text={text} />
      </div>
    </div>
  );
}
