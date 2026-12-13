import { useInfiniteQuery, useMutation, useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { Link } from "react-router";
import {
  type Artifact,
  type Bot,
  type Job,
  JobQueued,
  JobRunning,
  type Timer,
  TimerFollowup,
  TimerRoutine,
} from "@/api.gen";
import { Icon, type IconName } from "@/components/icons";
import { PopupMenu } from "@/components/popup-menu";
import { deleteTimer, getJob, getJobs, stopJob } from "@/lib/api-client";
import { BotCreature, botVars } from "@/modules/bots/components/bot-creature";
import { JobPanel } from "@/modules/bots/components/job-panel";
import { JobTag } from "@/modules/bots/components/job-state";
import { artifactPath, artifactsTab, kindIcon } from "@/utils/artifact";
import { describeSchedule } from "@/utils/schedule";
import { past, stamp, when } from "@/utils/time";

const focus =
  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-bot-sky";
const ghost =
  "motion-state flex flex-none items-center justify-center rounded-lg text-label hover:bg-tilebg hover:text-ink";
const row =
  "motion-state flex h-8.5 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-[13.5px] hover:bg-field";
const pill =
  "motion-press inline-flex h-7 items-center gap-1.5 rounded-full bg-selected px-3 text-[12.5px] hover:bg-button";

function Section({
  title,
  count,
  action,
  children,
}: {
  title: string;
  count?: number;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section aria-label={title}>
      <div className="mx-0.5 mt-5.5 mb-1.5 flex h-7 items-center">
        <h2 className="flex-1 text-[12.5px] font-medium text-label">
          {title}
          {count ? (
            <span className="ml-1.5 font-normal text-hint tabular-nums">{count}</span>
          ) : null}
        </h2>
        {action}
      </div>
      {children}
    </section>
  );
}

// Icon tile of a row: 16px wide, so the names line up.
function RowIcon({ name, className }: { name: IconName; className: string }) {
  return (
    <span className="flex w-4 flex-none justify-center">
      <Icon name={name} size={15} className={className} />
    </span>
  );
}

function Now({ bot, jobs, onJob }: { bot: Bot; jobs: Job[]; onJob: (id: string) => void }) {
  const stop = useMutation({ mutationFn: (id: string) => stopJob(bot.id, id) });
  return (
    <Section title="Now">
      <div className="divide-y divide-line rounded-xl bg-card">
        {jobs.map((j) => (
          <div key={j.id} className="group flex items-center gap-1 pr-2.5">
            <button
              type="button"
              aria-label={`Open job ${j.goal}`}
              onClick={() => onJob(j.id)}
              className={`motion-state flex min-w-0 flex-1 items-center gap-3 rounded-xl py-2.5 pr-1 pl-3.5 text-left hover:bg-field ${focus}`}
            >
              <span
                aria-hidden="true"
                data-pulse
                className="size-2 flex-none rounded-full bg-(--bot) text-(--bot) motion-safe:animate-ring"
              />
              <span className="flex min-w-0 flex-1 flex-col leading-[1.35]">
                <span className="truncate">{j.goal}</span>
                {j.step && <span className="truncate font-mono text-xs text-label">{j.step}</span>}
              </span>
            </button>
            <button
              type="button"
              aria-label={`Stop job ${j.goal}`}
              disabled={stop.isPending}
              onClick={() => stop.mutate(j.id)}
              className={`motion-state flex size-7 flex-none items-center justify-center rounded-lg bg-button text-ink hover:bg-segment ${focus}`}
            >
              <Icon name="stop" size={22} />
            </button>
          </div>
        ))}
      </div>
      {stop.error && (
        <p role="alert" className="px-2.5 text-xs text-danger">
          {stop.error.message}
        </p>
      )}
    </Section>
  );
}

function Followup({ bot, timer }: { bot: Bot; timer: Timer }) {
  const [menu, setMenu] = useState(false);
  const cancel = useMutation({ mutationFn: () => deleteTimer(bot.id, timer.id) });
  return (
    <div className="group relative">
      <div className={`${row} cursor-default`}>
        <RowIcon name="timer" className="text-muted" />
        <span className="min-w-0 flex-1 truncate">{timer.name}</span>
        <span className="flex-none text-xs text-label group-focus-within:opacity-0 group-hover:opacity-0">
          {timer.next ? when(timer.next, bot.timezone) : ""}
        </span>
      </div>
      <button
        type="button"
        aria-label={`More for ${timer.name}`}
        aria-haspopup="menu"
        aria-expanded={menu}
        onClick={() => setMenu(!menu)}
        className={`${ghost} absolute top-1.5 right-2 size-5.5 text-muted opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 ${focus}`}
      >
        <Icon name="more" />
      </button>
      {menu && (
        <PopupMenu
          label={`${timer.name} menu`}
          onClose={() => setMenu(false)}
          className="top-8.5 right-1 w-37.5"
          items={[
            { label: "Cancel follow-up", icon: "x", danger: true, onSelect: () => cancel.mutate() },
          ]}
        />
      )}
      {cancel.error && (
        <p role="alert" className="px-2.5 text-xs text-danger">
          {cancel.error.message}
        </p>
      )}
    </div>
  );
}

function JobsList({
  bot,
  jobs,
  count,
  onJob,
  onBack,
  onClose,
}: {
  bot: Bot;
  jobs: Job[];
  count: number;
  onJob: (id: string) => void;
  onBack: () => void;
  onClose: () => void;
}) {
  const pages = useInfiniteQuery({
    queryKey: ["jobs", bot.id],
    queryFn: ({ pageParam }) => getJobs(bot.id, pageParam),
    initialPageParam: "",
    getNextPageParam: (page) => (page.more ? page.jobs.at(-1)?.id : undefined),
  });
  // The snapshot is live and the pages are not: its version of a job wins, and a job of it newer
  // than the pages' oldest, a queued or running one the pages never read, joins them.
  const loaded = pages.data?.pages.flatMap((page) => page.jobs) ?? [];
  const oldest = loaded.at(-1)?.created ?? 0;
  const live = new Map(jobs.map((j) => [j.id, j]));
  const rows = [
    ...jobs.filter(
      (j) => !loaded.some((l) => l.id === j.id) && (!pages.hasNextPage || j.created >= oldest),
    ),
    ...loaded,
  ]
    .map((j) => live.get(j.id) ?? j)
    .sort((a, b) => b.created - a.created);
  return (
    <section aria-label="All jobs" className="flex min-h-0 flex-1 flex-col">
      <div className="-ml-2 flex h-7.5 items-center">
        <button
          type="button"
          onClick={onBack}
          className={`${ghost} h-7 gap-1 pr-2 pl-1 text-[13px] text-muted`}
        >
          <Icon name="chevronLeft" size={15} />
          {bot.name}
        </button>
        <span className="flex-1" />
        <button
          type="button"
          aria-label="Close side panel"
          onClick={onClose}
          className={`${ghost} size-7.5`}
        >
          <Icon name="x" size={15} />
        </button>
      </div>
      <Section title="Jobs" count={count}>
        <div className="-mx-2.5 flex flex-col">
          {rows.map((j) => (
            <button
              key={j.id}
              type="button"
              onClick={() => onJob(j.id)}
              className={`${row} h-auto py-1.5`}
            >
              <RowIcon name="code" className="text-muted" />
              <span className="flex min-w-0 flex-1 flex-col leading-[1.35]">
                <span className="truncate">{j.goal}</span>
                <span className="truncate text-xs text-label">
                  {[j.repo, j.kind, stamp(j.ended || j.created)].filter(Boolean).join(" · ")}
                </span>
              </span>
              <JobTag state={j.state} />
            </button>
          ))}
          {pages.hasNextPage && (
            <button
              type="button"
              disabled={pages.isFetchingNextPage}
              onClick={() => pages.fetchNextPage()}
              className={`${row} text-label ${focus}`}
            >
              Show more
            </button>
          )}
        </div>
        {pages.error && (
          <p role="alert" className="px-2.5 text-xs text-danger">
            {pages.error.message}
          </p>
        )}
      </Section>
    </section>
  );
}

// The side panel: the open bot's creature and name, then what it is doing and has set up. A job
// opens in it, with Back to the panel; View all jobs pages through every job.
export function SidePanel({
  bot,
  timers,
  jobs,
  jobCount,
  artifacts,
  job,
  all,
  onJob,
  onAll,
  onRoutine,
  onClose,
}: {
  bot: Bot;
  timers: Timer[];
  jobs: Job[];
  jobCount: number;
  artifacts: Artifact[];
  job?: string;
  all: boolean;
  onJob: (id?: string) => void;
  onAll: (on: boolean) => void;
  onRoutine: (routine: number | "new") => void;
  onClose: () => void;
}) {
  const inSnapshot = jobs.find((j) => j.id === job);
  // A job the snapshot lacks, an old one, is read when it is opened.
  const fetched = useQuery({
    queryKey: ["job-row", bot.id, job],
    queryFn: () => getJob(bot.id, job ?? ""),
    enabled: job !== undefined && !inSnapshot,
  });
  const open = inSnapshot ?? fetched.data?.job;
  const running = jobs.filter((j) => j.state === JobRunning);
  const queued = jobs.filter((j) => j.state === JobQueued);
  const routines = timers.filter((t) => t.kind === TimerRoutine);
  const followups = timers.filter((t) => t.kind === TimerFollowup);
  const profile = `/bots/${bot.id}/profile`;
  return (
    <aside
      aria-label={`${bot.name}'s work`}
      style={botVars(bot)}
      className="motion-slide flex w-80 flex-none flex-col overflow-y-auto border-l border-line bg-bg px-4 pt-2.5 pb-5"
    >
      {open ? (
        <JobPanel
          key={open.id}
          bot={bot}
          job={open}
          onBack={() => onJob(undefined)}
          onClose={onClose}
        />
      ) : all ? (
        <JobsList
          bot={bot}
          jobs={jobs}
          count={jobCount}
          onJob={onJob}
          onBack={() => onAll(false)}
          onClose={onClose}
        />
      ) : (
        <>
          <div className="flex h-7.5 justify-end">
            <button
              type="button"
              aria-label="Close side panel"
              onClick={onClose}
              className={`${ghost} size-7.5 ${focus}`}
            >
              <Icon name="x" size={15} />
            </button>
          </div>
          <div className="flex flex-col items-center pt-1 pb-0.5 text-center">
            <span className="p-1.5">
              <BotCreature bot={bot} size={76} />
            </span>
            <Link to={profile} className={`mt-1.5 rounded-lg text-[17px] font-medium ${focus}`}>
              {bot.name}
            </Link>
            <div className="mt-3.5 flex gap-1.5">
              <Link to={profile} className={`${pill} ${focus}`}>
                <Icon name="user" size={13} />
                Profile
              </Link>
              <button type="button" onClick={() => onRoutine("new")} className={`${pill} ${focus}`}>
                <Icon name="plus" size={13} />
                Routine
              </button>
            </div>
          </div>
          {running.length > 0 && <Now bot={bot} jobs={running} onJob={onJob} />}
          {jobCount > 0 && (
            <button
              type="button"
              onClick={() => onAll(true)}
              className={`motion-state mx-0.5 block self-start rounded text-[12.5px] text-muted hover:text-ink ${running.length === 0 ? "mt-5.5" : "mt-2"} ${focus}`}
            >
              View all jobs ({jobCount}) →
            </button>
          )}
          <Section
            title="Routines"
            count={routines.length}
            action={
              routines.length > 0 && (
                <button
                  type="button"
                  aria-label="New routine"
                  onClick={() => onRoutine("new")}
                  className={`${ghost} size-6.5 ${focus}`}
                >
                  <Icon name="plus" size={15} />
                </button>
              )
            }
          >
            {routines.length > 0 ? (
              <div className="-mx-2.5 flex flex-col">
                {routines.map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => onRoutine(t.id)}
                    className={`${row} ${focus} ${t.paused ? "text-label" : ""}`}
                  >
                    <RowIcon
                      name={t.paused ? "pause" : "clock"}
                      className={t.paused ? "text-hint" : "text-(--bot)"}
                    />
                    <span className="min-w-0 flex-1 truncate">{t.name}</span>
                    {t.last_outcome && t.last_outcome_at && (
                      <span
                        className={`min-w-0 truncate text-xs ${t.last_outcome === "failed" ? "text-danger" : "text-hint"}`}
                      >
                        {t.last_outcome[0].toUpperCase()}
                        {t.last_outcome.slice(1)}{" "}
                        {past(t.last_outcome_at, bot.timezone).replace("today ", "")}
                      </span>
                    )}
                    <span className="flex-none text-xs text-label">
                      {t.paused ? "Paused" : describeSchedule(t.schedule)}
                    </span>
                  </button>
                ))}
              </div>
            ) : (
              <div className="flex h-10 items-center gap-2.5 rounded-lg border border-dashed border-tile px-2.5 text-[13px] text-label">
                <Icon name="clock" size={15} />
                <span className="flex-1">No routines yet</span>
                <button
                  type="button"
                  onClick={() => onRoutine("new")}
                  className={`rounded text-ink ${focus}`}
                >
                  + New routine
                </button>
              </div>
            )}
          </Section>
          <Section title="Up next" count={queued.length + followups.length}>
            {queued.length + followups.length > 0 ? (
              <div className="-mx-2.5 flex flex-col">
                {queued.map((j) => (
                  <button
                    key={j.id}
                    type="button"
                    onClick={() => onJob(j.id)}
                    className={`${row} ${focus}`}
                  >
                    <RowIcon name="code" className="text-muted" />
                    <span className="min-w-0 flex-1 truncate">{j.goal}</span>
                    <span className="flex-none text-xs text-label">Queued</span>
                  </button>
                ))}
                {followups.map((t) => (
                  <Followup key={t.id} bot={bot} timer={t} />
                ))}
              </div>
            ) : (
              <p className="px-0.5 text-[12.5px] text-hint">
                Nothing scheduled. Ask {bot.name} in the chat to remind you of something.
              </p>
            )}
          </Section>
          {artifacts.length > 0 && (
            <Section
              title="Artifacts"
              action={
                <Link
                  to={artifactsTab(bot.id)}
                  className={`motion-state rounded text-[12.5px] text-muted hover:text-ink ${focus}`}
                >
                  View all
                </Link>
              }
            >
              <div className="-mx-2.5 flex flex-col">
                {artifacts.slice(0, 3).map((a) => (
                  <Link
                    key={a.name}
                    to={artifactPath(bot.id, a.name)}
                    className={`${row} ${focus}`}
                  >
                    <RowIcon name={kindIcon(a.kind)} className="text-muted" />
                    <span className="min-w-0 flex-1 truncate">{a.name}</span>
                    <span className="flex-none text-xs text-label">
                      {past(a.updated, bot.timezone)}
                    </span>
                  </Link>
                ))}
              </div>
            </Section>
          )}
        </>
      )}
    </aside>
  );
}
