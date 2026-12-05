import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import type { Bot, Job, JobCheck } from "@/api.gen";
import { CrabTile } from "@/components/crab";
import { Modal } from "@/components/modal";
import { outlineButton } from "@/components/settings-ui";
import { getJob, stopJob } from "@/lib/api-client";
import { JobTag } from "@/modules/bots/components/job-state";
import { took } from "@/utils/job";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex gap-3 px-3.5 py-2.25">
      <dt className="w-24 flex-none text-muted">{label}</dt>
      <dd className="min-w-0 flex-1">{children}</dd>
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

// JobDialog shows the job: its row, live from the snapshot, and what the job holds once it has
// ended. Stop is there while the job works or waits.
export function JobDialog({ bot, job, onClose }: { bot: Bot; job: Job; onClose: () => void }) {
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
    <Modal label={`Job ${job.id}`} onClose={onClose} className="max-w-98">
      <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-3.5">
        <div className="flex items-center gap-2.5">
          <CrabTile />
          <h2 className="flex-1 text-base">Job {job.id}</h2>
          <JobTag state={job.state} />
        </div>
        <div className="flex min-h-0 flex-col gap-3.5 overflow-y-auto">
          <p className="text-[15px] [overflow-wrap:anywhere]">{job.goal}</p>
          <dl className="divide-y divide-line overflow-hidden rounded-[14px] border border-composer-line bg-field text-[13px]">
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
            <div className="flex flex-col gap-1.5">
              <span className="pl-1 text-xs text-label">Report</span>
              <div className="rounded-[14px] border border-composer-line bg-field px-3.5 py-3 text-[13px] leading-[1.55] whitespace-pre-wrap text-ink/85 [overflow-wrap:anywhere]">
                {d.report}
              </div>
            </div>
          ) : (
            <span className="text-xs text-hint">
              The report, checks and verdict show here once the job ends.
            </span>
          )}
        </div>
        {error && (
          <p role="alert" className="text-sm text-danger">
            {error.message}
          </p>
        )}
        <div className="flex justify-end gap-2">
          {!job.ended && (
            <button
              type="button"
              className={`${outlineButton} border-danger/40 text-del`}
              disabled={stop.isPending}
              onClick={() => stop.mutate()}
            >
              Stop job
            </button>
          )}
          <button type="button" className={outlineButton} onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </Modal>
  );
}
