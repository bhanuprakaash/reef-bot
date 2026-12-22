import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import {
  type Bot,
  type Job,
  JobDone,
  JobFailed,
  JobLimited,
  JobNeedsInput,
  JobQueued,
  JobRunning,
  JobStopped,
  JobStuck,
} from "@/api.gen";
import { secondaryButton } from "@/components/button";
import { Crab } from "@/components/crab";
import { Icon } from "@/components/icons";
import { getJob, stopJob } from "@/lib/api-client";
import { stateLabel, took } from "@/utils/job";

const small =
  "motion-state flex h-7 items-center rounded-lg text-[13px] text-ink-2 hover:bg-s3 hover:text-ink";
const note =
  "rounded-xl border border-line-2 bg-s1 px-3 py-2.5 leading-[1.55] whitespace-pre-wrap text-ink/85";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex gap-2.5 py-1.5">
      <dt className="w-17.5 flex-none text-ink-2">{label}</dt>
      <dd className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

// The status line carries the job's colour; the crab beside it never moves.
function status(job: Job, failedChecks: boolean): { text: string; tone: string } {
  switch (job.state) {
    case JobQueued:
      return {
        text: `Queued · ${job.ahead > 0 ? `${job.ahead} ahead` : "next"}`,
        tone: "text-ink-2",
      };
    case JobRunning:
      return { text: "Running", tone: "text-bot-sky" };
    case JobNeedsInput:
      return { text: "Needs your answer", tone: "text-warn" };
    case JobDone:
      return { text: `Done in ${took(job.ended - job.created)}`, tone: "text-ok" };
    case JobFailed:
      return { text: failedChecks ? "Failed · checks" : "Failed", tone: "text-del" };
    case JobStuck:
      return { text: "Stuck · stopped when it went quiet", tone: "text-warn" };
    case JobLimited:
      return { text: "Stopped · hit a limit", tone: "text-del" };
    case JobStopped:
      return { text: "Stopped by you", tone: "text-ink-2" };
    default:
      return { text: stateLabel(job.state), tone: "text-ink-2" };
  }
}

const runs = (n: number) => `${n} run${n === 1 ? "" : "s"}`;

// JobPanel is a job in the side panel: its goal, state and facts, live from the snapshot (read once for a job it lacks), and what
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
  const why = d && d.error !== d.report ? d.error : "";
  const line = status(job, d?.checks.some((c) => c.exit !== 0) ?? false);
  const waiting = job.state === JobQueued;
  const ran = [
    took(job.ended - job.created),
    d && `$${d.usd.toFixed(2)}`,
    d && runs(d.runs),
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
      <div className="mt-3.5 flex items-center gap-3">
        <span className="flex size-10 flex-none items-center justify-center text-brand-claude">
          <Crab size={38} cut="var(--color-s0)" />
        </span>
        <span className="flex min-w-0 flex-1 flex-col leading-[1.35]">
          <span className="truncate text-[15px] font-medium">{job.goal}</span>
          <span className={`text-[12.5px] ${line.tone}`}>{line.text}</span>
        </span>
      </div>
      <p className="mt-2.5 text-[12.5px] text-ink-2">
        {[job.repo, job.kind].filter(Boolean).join(" · ")}
        {d?.branch && !waiting && (
          <>
            {" · "}
            <span className="font-mono">{d.branch}</span>
          </>
        )}
      </p>
      <div className="mt-3 flex flex-1 flex-col gap-2.5 text-[13px]">
        {waiting && (
          <span className="text-ink-2">Starts when a slot frees: at most 3 jobs run at once.</span>
        )}
        {job.state === JobRunning && job.step && (
          <span className="truncate font-mono text-xs text-ink-2">{job.step}</span>
        )}
        {d && (d.checks.length > 0 || why || d.verdict || d.pr || d.push || job.ended > 0) && (
          <dl className="divide-y divide-line border-t border-line">
            {d.checks.length > 0 && (
              <Fact label="Checks">
                <div className="flex flex-col gap-1">
                  {d.checks.map((c) => (
                    <span key={c.command} className={exitTone(c.exit)}>
                      {c.command} · {typeof c.exit === "number" ? `exit ${c.exit}` : "never ran"}
                    </span>
                  ))}
                </div>
              </Fact>
            )}
            {why && (
              <Fact label="Why">
                <span className="text-del">{why}</span>
              </Fact>
            )}
            {d.verdict && (
              <Fact label="Verdict">
                <span className={d.verdict === "pass" ? "text-ok" : "text-del"}>{d.verdict}</span>
              </Fact>
            )}
            {d.pr ? (
              <Fact label="PR">
                <a
                  href={d.pr}
                  target="_blank"
                  rel="noreferrer"
                  className="underline underline-offset-3 hover:text-ink-2"
                >
                  {prName(d.pr)}
                </a>
              </Fact>
            ) : (
              d.push && <Fact label="Push">{d.push}</Fact>
            )}
            {job.ended > 0 && <Fact label="Ran">{ran.join(" · ")}</Fact>}
          </dl>
        )}
        {d?.report && <div className={note}>{d.report}</div>}
        {job.state === JobNeedsInput && (
          <span className="text-ink-2">Answer in the chat; the job picks up from here.</span>
        )}
        {job.state === JobStopped && (
          <span className="text-ink-2">Ask again in the chat to start a new one.</span>
        )}
      </div>
      {error && (
        <p role="alert" className="mt-3 text-sm text-danger">
          {error.message}
        </p>
      )}
      {(waiting || job.state === JobRunning) && (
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

const exitTone = (exit?: number) => (exit === 0 ? "text-ok" : "text-del");

// A PR's number reads "Draft PR #41"; a URL with none shows as it is.
function prName(url: string) {
  const n = url.match(/\/(?:pull|pullrequest)\/(\d+)\/?$/)?.[1];
  return n ? `Draft PR #${n}` : url.replace(/^https?:\/\//, "");
}
