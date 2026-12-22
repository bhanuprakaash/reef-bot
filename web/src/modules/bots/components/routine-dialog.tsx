import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import type { Bot, Skill, Timer, UpdateRoutine } from "@/api.gen";
import { Button, iconButton, quiet } from "@/components/button";
import { DialogFooter, DialogHeader } from "@/components/dialog-parts";
import { Field } from "@/components/field";
import { Icon } from "@/components/icons";
import { Modal } from "@/components/modal";
import { Segmented } from "@/components/segmented";
import { Switch } from "@/components/switch";
import { TextArea, TextField } from "@/components/text-field";
import { createRoutine, deleteTimer, refused, rule, updateRoutine } from "@/lib/api-client";
import { type RunNow, useRunNow } from "@/modules/bots/hooks/use-run-now";
import { nextSlot, when } from "@/utils/time";

const repeats = [
  { value: "daily", label: "Daily" },
  { value: "weekdays", label: "Weekdays" },
  { value: "weekly", label: "Weekly" },
  { value: "every", label: "Every" },
];
const days = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];
const minutes = [0, 15, 30, 45];
const intervals = [15, 30, 60, 120, 240];

const pad = (n: number) => String(n).padStart(2, "0");
const interval = (m: number) => (m >= 60 && m % 60 === 0 ? `${m / 60} h` : `${m} min`);
const pill =
  "motion-state inline-flex h-7 items-center gap-1.25 rounded-full px-2.75 text-xs tabular-nums";

type Draft = {
  name: string;
  repeat: string;
  day: number;
  hour: number;
  minute: number;
  every: number;
};

// draftOf splits a routine's schedule ("daily HH:MM", "weekdays HH:MM", "fridays HH:MM" or
// "every Nm") into the picker's parts; a new routine starts as Weekdays 9:00.
function draftOf(timer?: Timer): Draft {
  const [word, arg = ""] = (timer?.schedule ?? "weekdays 09:00").split(" ");
  const [hour, minute] = arg.split(":").map(Number);
  const name = timer?.name ?? "";
  const day = days.findIndex((d) => `${d.toLowerCase()}s` === word);
  if (day >= 0) return { name, repeat: "weekly", day, hour, minute, every: 60 };
  return word === "every"
    ? { name, repeat: word, day: 4, hour: 9, minute: 0, every: Number.parseInt(arg, 10) }
    : { name, repeat: word, day: 4, hour, minute, every: 60 };
}

const scheduleOf = (d: Draft) =>
  d.repeat === "every"
    ? `every ${d.every}m`
    : `${d.repeat === "weekly" ? `${days[d.day].toLowerCase()}s` : d.repeat} ${pad(d.hour)}:${pad(d.minute)}`;

function TimePicker({ draft, set }: { draft: Draft; set: (change: Partial<Draft>) => void }) {
  const step = (by: number) => set({ hour: (draft.hour + by + 24) % 24 });
  return (
    <div className="flex items-center gap-3.5">
      <button
        type="button"
        aria-label="Hour earlier"
        className={`${iconButton} size-8`}
        onClick={() => step(-1)}
      >
        <Icon name="chevronLeft" size={15} />
      </button>
      <output
        aria-label="At"
        className="text-2xl leading-none font-medium tracking-tight tabular-nums"
      >
        {draft.hour}:{pad(draft.minute)}
      </output>
      <button
        type="button"
        aria-label="Hour later"
        className={`${iconButton} size-8`}
        onClick={() => step(1)}
      >
        <Icon name="chevronRight" size={15} />
      </button>
      <Segmented
        label="Minute"
        value={String(draft.minute)}
        choices={minutes.map((m) => ({ value: String(m), label: `:${pad(m)}` }))}
        onChange={(m) => set({ minute: Number(m) })}
      />
    </div>
  );
}

function Follows({
  available,
  skills,
  onChange,
}: {
  available: Skill[];
  skills: string[];
  onChange: (skills: string[]) => void;
}) {
  const [adding, setAdding] = useState(false);
  const rest = available.filter((s) => !skills.includes(s.name));
  const chip = `${pill} text-ink-2 hover:bg-s4 hover:text-ink active:bg-s5`;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="w-16 text-xs text-ink-2">Follows</span>
      {skills.map((name) => (
        <button
          key={name}
          type="button"
          aria-pressed
          className={`${chip} bg-s3`}
          onClick={() => onChange(skills.filter((n) => n !== name))}
        >
          <Icon name="book" size={12} />
          {name}
        </button>
      ))}
      {adding &&
        rest.map((s) => (
          <button
            key={s.name}
            type="button"
            aria-pressed={false}
            className={`${chip} border border-dashed border-line-2`}
            onClick={() => {
              onChange([...skills, s.name]);
              setAdding(false);
            }}
          >
            {s.name}
          </button>
        ))}
      {rest.length > 0 && (
        <button
          type="button"
          aria-expanded={adding}
          className={`${quiet} text-xs`}
          onClick={() => setAdding(!adding)}
        >
          + skill
        </button>
      )}
    </div>
  );
}

const ended: Record<string, string> = {
  told: "Done. Its message is in the chat.",
  quiet: "Done. It had nothing to tell you.",
  failed: "It failed. The chat says why.",
  waiting: "Claude's limit is reached. It runs when the limit resets.",
};

// RunStatus says what Run now is doing, and how the run it started ended.
function RunStatus({ run, zone }: { run: RunNow; zone: string }) {
  const words = run.running
    ? "Running now. You can close this."
    : (ended[run.outcome] ??
      (run.retryAt && `Claude can't run it yet. It tries again ${when(run.retryAt, zone)}.`));
  return (
    <p role="status" className="text-ink-2 empty:hidden">
      {words}
    </p>
  );
}

// RoutineDialog makes a routine, or edits one (timer): nothing is written until Create or Save.
export function RoutineDialog({
  bot,
  timer,
  skills: available,
  onClose,
}: {
  bot: Bot;
  timer?: Timer;
  skills: Skill[];
  onClose: () => void;
}) {
  const [base] = useState(timer);
  const [draft, setDraft] = useState(() => draftOf(timer));
  const [prompt, setPrompt] = useState(timer?.prompt ?? "");
  const [paused, setPaused] = useState(timer?.paused ?? false);
  const [skills, setSkills] = useState(timer?.skills ?? []);
  const [confirming, setConfirming] = useState(false);
  const set = (change: Partial<Draft>) => setDraft({ ...draft, ...change });
  const schedule = scheduleOf(draft);
  const save = useMutation({
    mutationFn: () => {
      if (!base)
        return createRoutine(bot.id, { name: draft.name, schedule, prompt, paused, skills });
      const req: UpdateRoutine = {};
      if (draft.name !== base.name) req.name = draft.name;
      if (schedule !== base.schedule) req.schedule = schedule;
      if (prompt !== base.prompt) req.prompt = prompt;
      if (paused !== base.paused) req.paused = paused;
      if (skills.join() !== base.skills.join()) req.skills = skills;
      return updateRoutine(bot.id, base.id, req);
    },
    onSuccess: onClose,
  });
  const run = useRunNow(bot.id, timer);
  const remove = useMutation({
    mutationFn: (id: number) => deleteTimer(bot.id, id),
    onSuccess: onClose,
  });
  const error = save.error ?? run.error ?? remove.error;
  const runs =
    draft.repeat === "every"
      ? `Runs every ${interval(draft.every)}`
      : `Runs ${{ daily: "every day", weekdays: "Mon to Fri", weekly: `every ${days[draft.day]}` }[draft.repeat]} at ${draft.hour}:${pad(draft.minute)}`;
  const allowed =
    draft.repeat === "weekdays"
      ? [1, 2, 3, 4, 5]
      : draft.repeat === "weekly"
        ? [(draft.day + 1) % 7]
        : undefined;
  const next = paused
    ? ""
    : draft.repeat === "every"
      ? ` · next in ${interval(draft.every)}`
      : ` · next ${when(nextSlot(draft.hour, draft.minute, allowed, bot.timezone), bot.timezone)}`;
  const title = timer ? "Edit routine" : "New routine";

  function submit(e: FormEvent) {
    e.preventDefault();
    save.mutate();
  }

  return (
    <Modal label={title} onClose={onClose} className="max-w-140 p-0!">
      <form onSubmit={submit} className="flex min-h-0 min-w-0 flex-1 flex-col">
        <DialogHeader title={title} sub={bot.name} onClose={onClose} />
        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 pt-4.5 pb-1">
          <Field label="Name">
            {(id) => (
              <TextField
                id={id}
                placeholder="Name the routine"
                value={draft.name}
                onChange={(e) => set({ name: e.target.value })}
              />
            )}
          </Field>
          <Field label="What to do">
            {(id) => (
              <TextArea
                id={id}
                rows={3}
                placeholder={`What should ${bot.name} do each time?`}
                className="resize-none leading-[1.55]"
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
              />
            )}
          </Field>
          <div className="flex flex-col gap-2.5">
            <span className="text-xs text-ink-2">When</span>
            {/* One height for both, so the dialog keeps its size when Repeat changes. */}
            <div className="flex h-8.5 items-center">
              {draft.repeat === "every" ? (
                <Segmented
                  label="Every"
                  value={String(draft.every)}
                  choices={intervals.map((m) => ({
                    value: String(m),
                    label: m >= 60 ? `${m / 60}h` : `${m}m`,
                  }))}
                  onChange={(m) => set({ every: Number(m) })}
                />
              ) : (
                <TimePicker draft={draft} set={set} />
              )}
            </div>
            <div className="flex items-center gap-3">
              <Segmented
                label="Repeat"
                value={draft.repeat}
                choices={repeats}
                onChange={(repeat) => set({ repeat })}
              />
              {draft.repeat === "weekly" && (
                <Segmented
                  label="Day"
                  value={String(draft.day)}
                  choices={days.map((d, i) => ({
                    value: String(i),
                    label: d,
                    content: d[0],
                  }))}
                  onChange={(d) => set({ day: Number(d) })}
                />
              )}
            </div>
            <span className="text-xs text-ink-2">
              {runs}
              {next}
            </span>
          </div>
          {available.length > 0 && (
            <Follows available={available} skills={skills} onChange={setSkills} />
          )}
          {timer && (
            <div className="flex items-center gap-3 border-t border-line pt-3">
              <span className="flex flex-1 flex-col leading-snug">
                <span>Active</span>
                <span className="text-xs text-ink-2">
                  Off pauses it; nothing runs until you turn it back on.
                </span>
              </span>
              <Switch aria-label="Active" checked={!paused} onChange={(on) => setPaused(!on)} />
            </div>
          )}
        </div>
        {/* The line keeps its room while empty, so the dialog doesn't jump when it has words. */}
        <div className="min-h-6 flex-none px-5 pb-1.5 text-xs">
          {error && (
            <p role="alert" className="text-del">
              {rule(save.error) ??
                (refused(save.error)
                  ? "Couldn't save the routine. It needs a name, an instruction and a schedule."
                  : error.message)}
            </p>
          )}
          {!error && <RunStatus zone={bot.timezone} run={run} />}
        </div>
        {timer && confirming ? (
          <DialogFooter className="bg-del/6">
            <span className="min-w-0 flex-1 truncate text-13 text-del">
              Delete {timer.name}? It stops running.
            </span>
            <Button variant="secondary" onClick={() => setConfirming(false)}>
              Cancel
            </Button>
            <Button
              variant="delete"
              busy={remove.isPending}
              onClick={() => remove.mutate(timer.id)}
            >
              Delete
            </Button>
          </DialogFooter>
        ) : (
          <DialogFooter>
            {timer && (
              <Button variant="danger" className="-ml-2" onClick={() => setConfirming(true)}>
                <Icon name="trash" size={14} />
                Delete
              </Button>
            )}
            <span className="flex-1" />
            {timer && (
              <Button variant="secondary" busy={run.running} onClick={run.start}>
                {run.running ? "Running…" : "Run now"}
              </Button>
            )}
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" busy={save.isPending}>
              {timer ? "Save" : "Create"}
            </Button>
          </DialogFooter>
        )}
      </form>
    </Modal>
  );
}
