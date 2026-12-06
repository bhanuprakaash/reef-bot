import { useMutation } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { type Bot, type Job, type Skill, type Timer, TimerFollowup, TimerRoutine } from "@/api.gen";
import { secondaryButton } from "@/components/button";
import { RowText, rowClass } from "@/components/settings-ui";
import { Switch } from "@/components/switch";
import { deleteTimer, updateRoutine } from "@/lib/api-client";
import { JobDialog } from "@/modules/bots/components/job-dialog";
import { AllJobsDialog, JobRows } from "@/modules/bots/components/jobs-list";
import { RoutineDialog } from "@/modules/bots/components/routine-dialog";
import { describeSchedule } from "@/utils/schedule";
import { when } from "@/utils/time";

const card = "divide-y divide-line overflow-hidden rounded-xl border border-tile bg-box";

function Section({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="pl-1 text-xs text-label">{label}</span>
      {children}
    </div>
  );
}

function Lists({
  bot,
  routines,
  followups,
  jobs,
  onOpen,
  onJob,
  onAll,
}: {
  bot: Bot;
  routines: Timer[];
  followups: Timer[];
  jobs: Job[];
  onOpen: (routine: number | "new") => void;
  onJob: (job: string) => void;
  onAll: () => void;
}) {
  // The jobs that work or wait, then the last 3 that ended.
  const shown = [
    ...jobs.filter((j) => !j.ended),
    ...jobs
      .filter((j) => j.ended)
      .sort((a, b) => b.ended - a.ended)
      .slice(0, 3),
  ];
  const pause = useMutation({
    mutationFn: (t: Timer) => updateRoutine(bot.id, t.id, { paused: !t.paused }),
  });
  const cancel = useMutation({ mutationFn: (t: Timer) => deleteTimer(bot.id, t.id) });
  const error = pause.error ?? cancel.error;
  return (
    <>
      <Section label="Routines">
        <div className={card}>
          {routines.map((t) => (
            <div key={t.id} className={rowClass}>
              <button
                type="button"
                className="min-w-0 flex-1 text-left"
                onClick={() => onOpen(t.id)}
              >
                <RowText
                  title={<span className={t.paused ? "text-label" : ""}>{t.name}</span>}
                  detail={`${describeSchedule(t.schedule)} · ${
                    t.paused ? "paused" : t.next ? `next ${when(t.next, bot.timezone)}` : ""
                  }`}
                />
              </button>
              <Switch
                aria-label={`${t.name} on`}
                checked={!t.paused}
                onChange={() => pause.mutate(t)}
              />
            </div>
          ))}
          <button
            type="button"
            className="h-11 w-full px-3.5 text-left text-[13px] text-muted"
            onClick={() => onOpen("new")}
          >
            + New routine
          </button>
        </div>
        <span className="px-1 text-xs text-hint">
          Or ask {bot.name} in the chat. Its briefs land there.
        </span>
      </Section>
      <Section label={`Follow-ups ${bot.name} set`}>
        {followups.length > 0 ? (
          <div className={card}>
            {followups.map((t) => (
              <div key={t.id} className={rowClass}>
                <RowText title={t.name} detail={t.next && `${when(t.next, bot.timezone)} · once`} />
                <button
                  type="button"
                  aria-label={`Cancel ${t.name}`}
                  className={secondaryButton}
                  disabled={cancel.isPending}
                  onClick={() => cancel.mutate(t)}
                >
                  Cancel
                </button>
              </div>
            ))}
          </div>
        ) : (
          <p className="rounded-xl border border-tile bg-box p-3.5 text-[13px] text-muted">
            None yet
          </p>
        )}
      </Section>
      <div className="flex flex-col gap-2">
        <div className="flex items-baseline justify-between px-1">
          <span className="text-xs text-label">Coding jobs</span>
          {jobs.length > 0 && (
            <button type="button" className="text-xs text-muted hover:text-ink" onClick={onAll}>
              View all {jobs.length}
            </button>
          )}
        </div>
        {shown.length > 0 ? (
          <JobRows jobs={shown} zone={bot.timezone} onOpen={onJob} />
        ) : (
          <p className="rounded-xl border border-tile bg-box p-3.5 text-[13px] text-muted">
            No jobs yet
          </p>
        )}
        <span className="px-1 text-xs text-hint">
          Running and queued jobs, then the last 3 that ended. Ask {bot.name} in the chat to start
          one.
        </span>
      </div>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error.message}
        </p>
      )}
    </>
  );
}

// routine is the one open in the routine dialog: an id, or "new"; job is the one open in the job
// dialog. An id that is no routine or job here (a follow-up, or one deleted since) opens nothing.
export function WorkTab({
  bot,
  timers,
  jobs,
  skills,
  routine,
  onRoutine,
  job,
  onJob,
}: {
  bot: Bot;
  timers: Timer[];
  jobs: Job[];
  skills: Skill[];
  routine?: number | "new";
  onRoutine: (routine?: number | "new") => void;
  job?: string;
  onJob: (job?: string) => void;
}) {
  const [all, setAll] = useState(false);
  const routines = timers.filter((t) => t.kind === TimerRoutine);
  const open = routines.find((t) => t.id === routine);
  const openJob = jobs.find((j) => j.id === job);
  const back = () => onRoutine(undefined);
  return (
    <>
      <Lists
        bot={bot}
        routines={routines}
        followups={timers.filter((t) => t.kind === TimerFollowup)}
        jobs={jobs}
        onOpen={onRoutine}
        onJob={onJob}
        onAll={() => setAll(true)}
      />
      {(routine === "new" || open) && (
        <RoutineDialog
          key={open?.id ?? "new"}
          bot={bot}
          timer={open}
          skills={skills}
          onClose={back}
        />
      )}
      {all && <AllJobsDialog bot={bot} jobs={jobs} onOpen={onJob} onClose={() => setAll(false)} />}
      {openJob && <JobDialog key={openJob.id} bot={bot} job={openJob} onClose={() => onJob()} />}
    </>
  );
}
