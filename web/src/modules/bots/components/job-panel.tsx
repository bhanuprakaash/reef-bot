import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import type { Bot, Job, JobCheck } from "@/api.gen";
import { secondaryButton } from "@/components/button";
import { CrabTile } from "@/components/crab";
import { Icon } from "@/components/icons";
import { getJob, stopJob } from "@/lib/api-client";
import { JobTag } from "@/modules/bots/components/job-state";
import { took } from "@/utils/job";

const small =
  "motion-state flex h-7 items-center rounded-lg text-[13px] text-muted hover:bg-tilebg hover:text-ink";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex gap-3 px-3.5 py-2">
      <dt className="w-22 flex-none text-muted">{label}</dt>
      <dd className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

function Check({ check }: { check: JobCheck }) {
  return (
    <div className="flex justify-between gap-3">
      <span className="min-w-0 truncate font-mono text-xs">{check.command}</span>
      <span className={check.exit === 0 ? "text-ok" : "text-del"}>
        {check.exit === null ? "never ran" : `exit ${check.exit}`}
      </span>
    </div>
  );
}

// JobPanel is a job in the side panel: its goal, state and facts, live from the snapshot, and what
// the job holds once it has ended. Stop is there while the job works or waits.
export function JobPanel({
  bot,
  job,
  onBack,
  onClose,
}: {
  bot: Bot;
  job: Job;
  onBack: () => void;
  onClose: () => void;
}) {
  // A new state of the job reads it again.
  const detail = useQuery({
    queryKey: ["job", bot.id, job.id, job.state],
    queryFn: () => getJob(bot.id, job.id),
    placeholderData: keepPreviousData,
  });
  const stop = useMutation({ mutationFn: () => stopJob(bot.id, job.id) });
  const d = detail.data;
  const error = detail.error ?? stop.error;
  const ran = [
    job.ended ? took(job.ended - job.created) : "",
    d && `$${d.usd.toFixed(2)}`,
    d && d.runs > 1 ? `${d.runs} runs` : "",
  ].filter(Boolean);
  return (
    <section aria-label={`Job ${job.id}`} className="flex min-h-0 flex-1 flex-col">
      <div className="-ml-2 flex h-7.5 items-center">
        <button type="button" onClick={onBack} className={`${small} gap-1 pr-2 pl-1`}>
          <Icon name="chevronLeft" size={15} />
          {bot.name}
        </button>
        <span className="flex-1" />
        <button
          type="button"
          aria-label="Close side panel"
          onClick={onClose}
          className={`${small} size-7.5 justify-center`}
        >
          <Icon name="x" size={15} />
        </button>
      </div>
      <div className="mt-3.5 flex items-start gap-3">
        <CrabTile />
        <span className="flex min-w-0 flex-1 flex-col gap-1 leading-[1.35]">
          <span className="text-[15px] font-medium [overflow-wrap:anywhere]">{job.goal}</span>
          <span className="flex items-center gap-2">
            <JobTag state={job.state} />
            <span className="text-[12.5px] text-label">Job {job.id}</span>
          </span>
        </span>
      </div>
      <dl className="mt-4 divide-y divide-line overflow-hidden rounded-xl bg-box text-[13px]">
        <Fact label="Repo">
          {job.repo} · {job.kind}
        </Fact>
        {d && (
          <Fact label="Branch">
            <span className="font-mono text-xs">{d.branch}</span>
          </Fact>
        )}
        {d && d.checks.length > 0 && (
          <Fact label="Checks">
            <div className="flex flex-col gap-1">
              {d.checks.map((c) => (
                <Check key={c.command} check={c} />
              ))}
            </div>
          </Fact>
        )}
        {d?.verdict && <Fact label="Verdict">{d.verdict}</Fact>}
        {d?.pr ? (
          <Fact label="Pull request">
            <a
              href={d.pr}
              target="_blank"
              rel="noreferrer"
              className="block truncate underline hover:text-muted"
            >
              {d.pr.replace(/^https?:\/\//, "")}
            </a>
          </Fact>
        ) : (
          d?.push && <Fact label="Push">{d.push}</Fact>
        )}
        {ran.length > 0 && <Fact label="Ran">{ran.join(" · ")}</Fact>}
      </dl>
      {d?.report ? (
        <div className="mt-4 flex flex-col gap-1.5">
          <h2 className="px-0.5 text-[12.5px] font-medium text-label">Report</h2>
          <div className="rounded-xl bg-box px-3.5 py-3 text-[13px] leading-[1.55] whitespace-pre-wrap text-ink/85 [overflow-wrap:anywhere]">
            {d.report}
          </div>
        </div>
      ) : (
        <p className="mt-4 px-0.5 text-[12.5px] text-hint">
          The report, checks and verdict show here once the job ends.
        </p>
      )}
      {error && (
        <p role="alert" className="mt-3 text-sm text-danger">
          {error.message}
        </p>
      )}
      {!job.ended && (
        <button
          type="button"
          className={`${secondaryButton} mt-4 self-start`}
          disabled={stop.isPending}
          onClick={() => stop.mutate()}
        >
          <Icon name="stop" size={16} />
          Stop job
        </button>
      )}
    </section>
  );
}
