import type { Bot, Job } from "@/api.gen";
import { secondaryButton } from "@/components/button";
import { CrabTile } from "@/components/crab";
import { Modal } from "@/components/modal";
import { RowText } from "@/components/settings-ui";
import { JobDot, JobTag } from "@/modules/bots/components/job-state";
import { when } from "@/utils/time";

const card = "divide-y divide-line overflow-hidden rounded-xl border border-tile bg-box";

export function JobRows({
  jobs,
  zone,
  onOpen,
}: {
  jobs: Job[];
  zone: string;
  onOpen: (id: string) => void;
}) {
  return (
    <div className={card}>
      {jobs.map((j) => (
        <button
          key={j.id}
          type="button"
          className="flex w-full items-center gap-3 py-3 pr-3 pl-3.5 text-left"
          onClick={() => onOpen(j.id)}
        >
          <JobDot state={j.state} />
          <RowText
            title={<span className="block truncate">{j.goal}</span>}
            detail={`${j.repo} · ${j.kind} · ${when(j.ended || j.created, zone)}`}
          />
          <JobTag state={j.state} />
        </button>
      ))}
    </div>
  );
}

// AllJobsDialog lists every job of the bot, newest first, as the snapshot has them.
export function AllJobsDialog({
  bot,
  jobs,
  onOpen,
  onClose,
}: {
  bot: Bot;
  jobs: Job[];
  onOpen: (id: string) => void;
  onClose: () => void;
}) {
  return (
    <Modal label="All coding jobs" onClose={onClose} className="max-w-98">
      <div className="flex min-h-0 flex-1 flex-col gap-3.5">
        <div className="flex items-center gap-2.5">
          <CrabTile />
          <h2 className="flex-1 text-base">Coding jobs</h2>
          <span className="text-xs text-label">
            {bot.name} · {jobs.length}
          </span>
        </div>
        <div className="min-h-0 overflow-y-auto">
          <JobRows jobs={jobs} zone={bot.timezone} onOpen={onOpen} />
        </div>
        <span className="text-xs text-hint">Newest first. A row opens the job.</span>
        <div className="flex justify-end">
          <button type="button" className={secondaryButton} onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </Modal>
  );
}
