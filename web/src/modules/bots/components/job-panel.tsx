import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import {
  type Bot,
  CodeJobSlots,
  type Job,
  JobDone,
  JobFailed,
  JobLimited,
  JobNeedsInput,
  JobQueued,
  JobRunning,
  JobStopped,
  JobStuck,
  OtherJobSlots,
} from "@/api.gen";
import { Button, iconButton, link } from "@/components/button";
import { Crab } from "@/components/crab";
import { Icon } from "@/components/icons";
import { MarkdownView } from "@/components/markdown-view";
import { models } from "@/components/model-choice";
import { getJob, showNotSaved, stopJob } from "@/lib/api-client";
import { useNow } from "@/modules/bots/hooks/use-now";
import { stateLabel, took } from "@/utils/job";

export const panelBody = "flex min-h-0 flex-1 flex-col overflow-y-auto px-4 pb-5";

// A report's own line breaks stay, so the br a hard one adds would double it.
const report =
  "rounded-xl border border-line-2 bg-s1 px-3 py-2.5 text-ink/85 [overflow-wrap:anywhere] [&_br]:hidden [&_h1]:text-base [&_p]:whitespace-pre-wrap [&_table]:[overflow-wrap:normal]";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex gap-2.5 py-1.5">
      <dt className="w-17.5 flex-none text-ink-2">{label}</dt>
      <dd className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

// The status line carries the job's colour; the crab beside it never moves.
function status(job: Job, now: number, failedChecks: boolean): { text: string; tone: string } {
  switch (job.state) {
    case JobQueued:
      return {
        text: `Queued · ${job.ahead > 0 ? `${job.ahead} ahead` : "next"}`,
        tone: "text-ink-2",
      };
    case JobRunning:
      return { text: `Running · ${took(now - job.started)}`, tone: "text-running" };
    case JobNeedsInput:
      return { text: "Needs your answer", tone: "text-warn" };
    case JobDone:
      return { text: `Done in ${took(job.ended - job.started)}`, tone: "text-ok" };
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
  const show = useMutation({ mutationFn: (run: number) => showNotSaved(bot.id, job.id, run) });
  const d = detail.data;
  const error = detail.error ?? stop.error ?? show.error;
  const why = d && d.error !== d.report ? d.error : "";
  const now = useNow(job.state === JobRunning);
  const line = status(job, now, d?.checks.some((c) => c.exit !== 0) ?? false);
  const waiting = job.state === JobQueued;
  const model = models.find((m) => m.value === d?.model)?.label;
  // A run stopped in the queue ends as it starts: what the job ran is what came before it.
  const unrun = job.state === JobStopped && job.ended === job.started;
  const ranRuns = d && d.runs - (unrun ? 1 : 0);
  const ran = [
    !unrun && took(job.ended - job.started),
    d && `$${d.usd.toFixed(2)}`,
    ranRuns && runs(ranRuns),
  ].filter(Boolean);
  return (
    <section aria-label={`Job ${job.id}`} className="flex min-h-0 flex-1 flex-col">
      <div className="mr-4 ml-2 flex h-8 flex-none items-center">
        <button
          type="button"
          onClick={onBack}
          className={`${iconButton} h-7 gap-1 pr-2 pl-1 text-ui`}
        >
          <Icon name="chevronLeft" size={14} />
          {bot.name}
        </button>
        <span className="flex-1" />
        <button
          type="button"
          aria-label="Close side panel"
          onClick={onClose}
          className={`${iconButton} size-7`}
        >
          <Icon name="x" />
        </button>
      </div>
      <div className={panelBody}>
        <div className="mt-3.5 flex items-center gap-3">
          <span className="flex size-10 flex-none items-center justify-center text-brand-claude">
            <Crab size={38} cut="var(--color-s0)" />
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate text-title">{job.goal}</span>
            <span className={`text-meta ${line.tone}`}>{line.text}</span>
          </span>
        </div>
        <p className="mt-2.5 text-meta text-ink-3">
          {[job.repo, job.kind, model].filter(Boolean).join(" · ")}
          {d?.branch && !waiting && (
            <>
              {" · "}
              <span className="font-mono">{d.branch}</span>
            </>
          )}
        </p>
        <div className="mt-3 flex flex-1 flex-col gap-2.5 text-ui">
          {waiting && (
            <span className="text-ink-2">
              Starts when a slot frees: at most{" "}
              {job.kind === "code"
                ? `${CodeJobSlots} code`
                : `${OtherJobSlots} explore and research`}{" "}
              jobs run at once.
            </span>
          )}
          {job.state === JobRunning && job.step && (
            <span className="truncate font-mono text-code text-ink-2">{job.step}</span>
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
                  <span className={job.state === JobStopped ? "" : "text-del"}>{why}</span>
                </Fact>
              )}
              {d.verdict && (
                <Fact label="Verdict">
                  <span className={d.verdict === "pass" ? "text-ok" : "text-del"}>{d.verdict}</span>
                </Fact>
              )}
              {d.pr && (
                <Fact label="PR">
                  <a href={d.pr} target="_blank" rel="noreferrer" className={link}>
                    {prName(d.pr)}
                  </a>
                </Fact>
              )}
              {d.push && d.push !== d.pr && <Fact label="Push">{d.push}</Fact>}
              {job.ended > 0 && ranRuns !== 0 && (
                <Fact label="Ran">
                  <span className="tabular-nums">{ran.join(" · ")}</span>
                </Fact>
              )}
            </dl>
          )}
          {d?.not_saved.map((n) => (
            <div
              key={n.run}
              className="flex items-center gap-2.5 rounded-xl border border-line-2 bg-s1 px-3 py-2.5"
            >
              <span className="flex min-w-0 flex-1 flex-col">
                <span>Not saved{d.runs > 1 && ` · run ${n.run}`}</span>
                <span className="truncate text-meta text-ink-3">{n.files.join(", ")}</span>
              </span>
              <Button
                variant="secondary"
                busy={show.isPending && show.variables === n.run}
                onClick={() => show.mutate(n.run)}
              >
                Show in Finder
              </Button>
            </div>
          ))}
          {d?.report && (
            <div className={report}>
              <MarkdownView text={d.report} />
            </div>
          )}
          {job.state === JobNeedsInput && (
            <span className="text-ink-2">Answer in the chat; the job picks up from here.</span>
          )}
          {job.state === JobStopped && (
            <span className="text-ink-2">Ask again in the chat to start a new one.</span>
          )}
        </div>
        {error && (
          <p role="alert" className="mt-3 text-ui text-del">
            {error.message}
          </p>
        )}
        {(waiting || job.state === JobRunning) && (
          <Button
            variant="secondary"
            className="mt-4 self-start"
            busy={stop.isPending}
            onClick={() => stop.mutate()}
          >
            {!stop.isPending && <Icon name="stop" size={16} />}
            Stop job
          </Button>
        )}
      </div>
    </section>
  );
}

const exitTone = (exit?: number) => (exit === 0 ? "text-ok" : "text-del");

// A PR's number reads "Draft PR #41"; a URL with none shows as it is.
function prName(url: string) {
  const n = url.match(/\/(?:pull|pullrequest)\/(\d+)\/?$/)?.[1];
  return n ? `Draft PR #${n}` : url.replace(/^https?:\/\//, "");
}
