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
import { iconButton, quiet, row, secondaryButton } from "@/components/button";
import { NotLoaded } from "@/components/empty";
import { Icon, type IconName } from "@/components/icons";
import { Block, Lines, Placeholder } from "@/components/placeholder";
import { PopupMenu } from "@/components/popup-menu";
import { deleteTimer, getJob, getJobs, stopJob } from "@/lib/api-client";
import { BotCreature, botVars } from "@/modules/bots/components/bot-creature";
import { JobPanel, panelBody } from "@/modules/bots/components/job-panel";
import { JobTag } from "@/modules/bots/components/job-state";
import { useNow } from "@/modules/bots/hooks/use-now";
import { artifactPath, artifactsTab, fromChat, kindIcon, shownName } from "@/utils/artifact";
import { took } from "@/utils/job";
import { describeSchedule } from "@/utils/schedule";
import { past, stamp, when } from "@/utils/time";

const line = `${row} flex h-8 w-full items-center gap-2 px-2 text-left text-ui`;
const back = `${iconButton} h-7 gap-1 pr-2 pl-1 text-ui`;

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
      <div className="mx-0.5 mt-6 mb-1.5 flex h-7 items-center">
        <h2 className="flex-1 text-ui font-medium text-ink-2">
          {title}
          {count ? <span className="ml-1.5 text-meta font-normal text-ink-3">{count}</span> : null}
        </h2>
        {action}
      </div>
      {children}
    </section>
  );
}

// Icon of a row: 16px wide, so the names line up.
function RowIcon({ name, className }: { name: IconName; className: string }) {
  return (
    <span className="flex w-4 flex-none justify-center">
      <Icon name={name} className={className} />
    </span>
  );
}

// A job's step is what it does and to what, "Read docs/design.md": the first word in words, the
// rest in mono. A research job's is a sentence, so all of it is words.
function Step({ step, kind }: { step: string; kind: string }) {
  if (kind === "research") return <span className="tide">{step}</span>;
  const [verb, ...rest] = step.split(" ");
  return (
    <>
      <span className="tide">{verb}</span>{" "}
      <span className="font-mono text-code">{rest.join(" ")}</span>
    </>
  );
}

function Now({ bot, jobs, onJob }: { bot: Bot; jobs: Job[]; onJob: (id: string) => void }) {
  const stop = useMutation({ mutationFn: (id: string) => stopJob(bot.id, id) });
  const now = useNow(true);
  return (
    <Section title="Now">
      <div className="flex flex-col gap-2">
        {jobs.map((j) => (
          <div
            key={j.id}
            className="motion-state relative rounded-xl border border-line-2 bg-s1 p-3 hover:bg-s2 active:bg-s3"
          >
            <div className="flex min-h-7 items-center gap-2">
              <Icon name="running" size={16} className="text-running motion-safe:animate-spin" />
              <button
                type="button"
                aria-label={`Open job ${j.goal}`}
                onClick={() => onJob(j.id)}
                className="min-w-0 flex-1 truncate text-left text-title after:absolute after:inset-0 after:rounded-xl focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-ink"
              >
                {j.goal}
              </button>
              <button
                type="button"
                aria-label={`Stop job ${j.goal}`}
                disabled={stop.isPending}
                onClick={() => stop.mutate(j.id)}
                className={`${iconButton} relative z-1 size-7`}
              >
                <Icon name="stop" />
              </button>
            </div>
            {j.step && (
              <p className="mt-0.5 ml-6 truncate text-ui text-ink-2">
                {stop.isPending && stop.variables === j.id ? (
                  "Stopping…"
                ) : (
                  <Step step={j.step} kind={j.kind} />
                )}
              </p>
            )}
            <p className="mt-2 ml-6 flex gap-2 text-meta text-ink-3">
              <span className="min-w-0 flex-1 truncate">
                {[j.repo, j.kind].filter(Boolean).join(" · ")}
              </span>
              <span>{took(now - j.started)}</span>
            </p>
          </div>
        ))}
      </div>
      {stop.error && (
        <p role="alert" className="mt-1.5 text-ui text-del">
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
      <div className={`${line} cursor-default`}>
        <RowIcon name="timer" className="text-ink-2" />
        <span className="min-w-0 flex-1 truncate">{timer.name}</span>
        <span className="flex-none text-meta text-ink-3 group-focus-within:opacity-0 group-hover:opacity-0">
          {timer.next ? when(timer.next, bot.timezone) : "Due"}
        </span>
      </div>
      <button
        type="button"
        aria-label={`More for ${timer.name}`}
        aria-haspopup="menu"
        aria-expanded={menu}
        onClick={() => setMenu(!menu)}
        className={`${iconButton} absolute top-1 right-1 size-6 opacity-0 hover:bg-s4 aria-expanded:opacity-100 group-focus-within:opacity-100 group-hover:opacity-100`}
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
        <p role="alert" className="px-2 text-ui text-del">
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
      <div className="mr-4 ml-2 flex h-8 flex-none items-center">
        <button type="button" onClick={onBack} className={back}>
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
        <Section title="Jobs" count={count}>
          <div className="-mx-2 flex flex-col">
            {rows.map((j) => (
              <button
                key={j.id}
                type="button"
                onClick={() => onJob(j.id)}
                className={`${line} h-auto! py-1.5`}
              >
                <RowIcon name="code" className="text-ink-2" />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate">{j.goal}</span>
                  <span className="truncate text-meta text-ink-3">
                    {[j.repo, j.kind, stamp(j.ended || j.created)].filter(Boolean).join(" · ")}
                  </span>
                </span>
                <JobTag state={j.state} />
              </button>
            ))}
            {pages.isPending && rows.length === 0 && (
              <Placeholder label="Loading jobs" className="divide-y divide-line px-2">
                {["w-[62%]", "w-[48%]", "w-[70%]", "w-[54%]"].map((name) => (
                  <span key={name} className="flex h-14 items-center gap-3">
                    <Block className="size-5 rounded-full" />
                    <Lines name={name} detail="w-[38%]" />
                    <Block className="h-2 w-12" />
                  </span>
                ))}
              </Placeholder>
            )}
            {pages.hasNextPage && (
              <button
                type="button"
                disabled={pages.isFetchingNextPage}
                onClick={() => pages.fetchNextPage()}
                className={`${line} text-ink-2 disabled:text-ink-off`}
              >
                Show more
              </button>
            )}
          </div>
          {pages.error && (
            <NotLoaded
              what="the jobs"
              error={pages.error}
              busy={pages.isFetching}
              onRetry={() => pages.refetch()}
            />
          )}
        </Section>
      </div>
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
  loaded,
  slides,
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
  loaded: boolean; // false until the bot's work is known: only the bot itself shows
  slides: boolean;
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
  return (
    <aside
      aria-label={`${bot.name}'s work`}
      style={botVars(bot)}
      className={`${slides ? "motion-slide" : ""} flex w-80 flex-none flex-col border-l border-line bg-s0 pt-3`}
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
          <header className="mr-2.5 ml-2 flex flex-none items-start gap-2">
            <Link
              to={`/bots/${bot.id}/profile`}
              aria-label={`${bot.name}, view profile`}
              className={`${row} flex min-w-0 flex-1 items-center gap-3 rounded-xl p-2`}
            >
              <BotCreature bot={bot} size={40} follows />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-title">{bot.name}</span>
                <span className="flex items-center gap-0.5 text-meta text-ink-2">
                  View profile
                  <Icon name="chevronRight" size={12} />
                </span>
              </span>
            </Link>
            <button
              type="button"
              aria-label="Close side panel"
              onClick={onClose}
              className={`${iconButton} mt-0.5 size-7`}
            >
              <Icon name="x" />
            </button>
          </header>
          {loaded && (
            <div className={panelBody}>
              {running.length > 0 && <Now bot={bot} jobs={running} onJob={onJob} />}
              {jobCount > 0 && (
                <button
                  type="button"
                  onClick={() => onAll(true)}
                  className={`${quiet} mx-0.5 self-start text-meta! ${running.length === 0 ? "mt-6" : "mt-2"}`}
                >
                  View all jobs ({jobCount}) →
                </button>
              )}
              <Section
                title="Routines"
                count={routines.length}
                action={
                  <button
                    type="button"
                    aria-label="New routine"
                    onClick={() => onRoutine("new")}
                    className={`${iconButton} -mr-2 size-7`}
                  >
                    <Icon name="plus" />
                  </button>
                }
              >
                {routines.length > 0 ? (
                  <div className="-mx-2 flex flex-col">
                    {routines.map((t) => (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() => onRoutine(t.id)}
                        className={`${line} h-12! ${t.paused ? "text-ink-2" : ""}`}
                      >
                        {t.running ? (
                          <RowIcon
                            name="running"
                            className="text-running motion-safe:animate-spin"
                          />
                        ) : (
                          <RowIcon
                            name={t.paused ? "pause" : "clock"}
                            className={t.paused ? "text-ink-3" : "text-(--bot)"}
                          />
                        )}
                        <span className="flex min-w-0 flex-1 flex-col">
                          <span className="truncate">{t.name}</span>
                          <span className="flex min-w-0 gap-1 text-meta text-ink-3">
                            <span className="flex-none">
                              {t.running
                                ? "Running"
                                : t.paused
                                  ? "Paused"
                                  : describeSchedule(t.schedule)}
                            </span>
                            {!t.running && t.last_outcome && t.last_outcome_at && (
                              <>
                                <span aria-hidden="true">·</span>
                                <span
                                  className={`truncate ${t.last_outcome === "failed" ? "text-del" : ""}`}
                                >
                                  {t.last_outcome[0].toUpperCase()}
                                  {t.last_outcome.slice(1)}{" "}
                                  {past(t.last_outcome_at, bot.timezone).replace("today ", "")}
                                </span>
                              </>
                            )}
                          </span>
                        </span>
                      </button>
                    ))}
                  </div>
                ) : (
                  <div className="flex h-10 items-center gap-2.5 rounded-lg border border-dashed border-line-2 pr-1.5 pl-2.5 text-ui text-ink-2">
                    <Icon name="clock" />
                    <span className="flex-1">No routines yet</span>
                    <button
                      type="button"
                      onClick={() => onRoutine("new")}
                      className={`${secondaryButton} h-7! px-2.5!`}
                    >
                      + New routine
                    </button>
                  </div>
                )}
              </Section>
              <Section title="Up next" count={queued.length + followups.length}>
                {queued.length + followups.length > 0 ? (
                  <div className="-mx-2 flex flex-col">
                    {queued.map((j) => (
                      <button key={j.id} type="button" onClick={() => onJob(j.id)} className={line}>
                        <RowIcon name="code" className="text-ink-2" />
                        <span className="min-w-0 flex-1 truncate">{j.goal}</span>
                        <span className="flex-none text-meta text-ink-3">Queued</span>
                      </button>
                    ))}
                    {followups.map((t) => (
                      <Followup key={t.id} bot={bot} timer={t} />
                    ))}
                  </div>
                ) : (
                  <p className="px-0.5 text-meta text-ink-3">
                    Nothing scheduled. Ask {bot.name} in the chat to remind you of something.
                  </p>
                )}
              </Section>
              {artifacts.length > 0 && (
                <Section
                  title="Artifacts"
                  action={
                    <Link to={artifactsTab(bot.id)} className={`${quiet} text-meta!`}>
                      View all
                    </Link>
                  }
                >
                  <div className="-mx-2 flex flex-col">
                    {artifacts.slice(0, 3).map((a) => (
                      <Link
                        key={a.name}
                        to={artifactPath(bot.id, a.name)}
                        state={fromChat}
                        className={line}
                      >
                        <RowIcon name={kindIcon(a.kind)} className="text-ink-2" />
                        <span className="min-w-0 flex-1 truncate">{shownName(a.name)}</span>
                        <span className="flex-none text-meta text-ink-3">
                          {past(a.updated, bot.timezone)}
                        </span>
                      </Link>
                    ))}
                  </div>
                </Section>
              )}
            </div>
          )}
        </>
      )}
    </aside>
  );
}
