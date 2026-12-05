import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import type { Bot, Skill, Timer, UpdateRoutine } from "@/api.gen";
import { Field } from "@/components/field";
import { Segmented } from "@/components/segmented";
import { Switch } from "@/components/switch";
import { TextArea, TextField } from "@/components/text-field";
import { createRoutine, deleteTimer, runRoutine, updateRoutine } from "@/lib/api-client";
import { nextSlot, when } from "@/utils/time";

const repeats = [
  { value: "daily", label: "Daily" },
  { value: "weekdays", label: "Weekdays" },
  { value: "weekly", label: "Weekly" },
  { value: "every", label: "Every" },
];
const days = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];
const minutes = [0, 15, 30, 45];
const presets: [number, number][] = [
  [7, 0],
  [8, 30],
  [9, 0],
  [18, 0],
];
const intervals = [15, 30, 60, 120, 240];

const pad = (n: number) => String(n).padStart(2, "0");
const interval = (m: number) => (m >= 60 && m % 60 === 0 ? `${m / 60} h` : `${m} min`);
const button =
  "h-9 flex-none rounded-[10px] border border-outline px-3.5 text-[13px] text-ink disabled:opacity-50";
const chip = (on: boolean) =>
  `h-9 rounded-[9px] border text-[13px] tabular-nums ${on ? "border-accent bg-accent text-accent-ink" : "border-outline text-ink"}`;
const pill = (on: boolean) =>
  `h-7 rounded-full border px-2.5 text-xs tabular-nums ${on ? "border-bot-sky text-bot-sky" : "border-outline text-muted"}`;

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
    <div className="flex flex-col gap-2.5 rounded-[14px] border border-tile bg-box p-3">
      <div className="flex items-center gap-2.5">
        <button
          type="button"
          aria-label="Hour earlier"
          className="h-11 w-9 rounded-[10px] border border-outline text-lg text-muted"
          onClick={() => step(-1)}
        >
          ‹
        </button>
        <output
          aria-label="At"
          className="flex-1 text-center text-[34px] font-medium tracking-tight tabular-nums"
        >
          {pad(draft.hour)}
          <span className="text-hint">:</span>
          {pad(draft.minute)}
        </output>
        <button
          type="button"
          aria-label="Hour later"
          className="h-11 w-9 rounded-[10px] border border-outline text-lg text-muted"
          onClick={() => step(1)}
        >
          ›
        </button>
      </div>
      <div role="radiogroup" aria-label="Minute" className="grid grid-cols-4 gap-1.5">
        {minutes.map((m) => (
          // biome-ignore lint/a11y/useSemanticElements: a styled chip in a radio group
          <button
            key={m}
            type="button"
            role="radio"
            aria-checked={draft.minute === m}
            className={chip(draft.minute === m)}
            onClick={() => set({ minute: m })}
          >
            :{pad(m)}
          </button>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
        <span className="mr-0.5 text-xs text-hint">Quick</span>
        {presets.map(([h, m]) => (
          <button
            key={`${h}:${m}`}
            type="button"
            className={pill(draft.hour === h && draft.minute === m)}
            onClick={() => set({ hour: h, minute: m })}
          >
            {h}:{pad(m)}
          </button>
        ))}
      </div>
    </div>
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
  const run = useMutation({ mutationFn: (id: number) => runRoutine(bot.id, id) });
  const remove = useMutation({
    mutationFn: (id: number) => deleteTimer(bot.id, id),
    onSuccess: onClose,
  });
  const error = save.error ?? run.error ?? remove.error;
  const runs =
    draft.repeat === "every"
      ? `Runs every ${interval(draft.every)}`
      : `Runs ${{ daily: "every day", weekdays: "Mon to Fri", weekly: `every ${days[draft.day]}` }[draft.repeat]} at ${pad(draft.hour)}:${pad(draft.minute)}`;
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

  function submit(e: FormEvent) {
    e.preventDefault();
    save.mutate();
  }

  return (
    <dialog
      ref={(el) => {
        if (el && !el.open) el.showModal();
      }}
      aria-label={timer ? "Edit routine" : "New routine"}
      onClose={onClose}
      className="m-auto max-h-[calc(100vh-48px)] w-full max-w-md rounded-[22px] border border-composer-line bg-popover p-6 text-ink open:flex shadow-[0_18px_48px_rgba(0,0,0,.55)] backdrop:bg-scrim"
    >
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col gap-5">
        <div className="flex min-h-0 flex-col gap-5 overflow-y-auto">
          <div className="flex items-baseline justify-between gap-3">
            <h2 className="text-base">{timer ? "Edit routine" : "New routine"}</h2>
            <span className="truncate text-xs text-label">
              {bot.name} · {bot.timezone}
            </span>
          </div>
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
          <div className="flex flex-col gap-2">
            <span className="pl-1 text-xs text-label">When</span>
            <Segmented
              label="Repeat"
              value={draft.repeat}
              choices={repeats}
              onChange={(repeat) => set({ repeat })}
              className="grid grid-cols-4 gap-0.5 rounded-xl border border-tile bg-box p-0.5"
              choiceClass={(on) =>
                `h-8 rounded-[9px] text-[13px] ${on ? "bg-segment text-ink" : "text-muted"}`
              }
            />
            {draft.repeat === "every" ? (
              <div
                role="radiogroup"
                aria-label="Every"
                className="grid grid-cols-5 gap-1.5 rounded-[14px] border border-tile bg-box p-3"
              >
                {intervals.map((m) => (
                  // biome-ignore lint/a11y/useSemanticElements: a styled chip in a radio group
                  <button
                    key={m}
                    type="button"
                    role="radio"
                    aria-checked={draft.every === m}
                    className={chip(draft.every === m)}
                    onClick={() => set({ every: m })}
                  >
                    {m >= 60 ? `${m / 60} h` : `${m} m`}
                  </button>
                ))}
              </div>
            ) : (
              <>
                {draft.repeat === "weekly" && (
                  <div
                    role="radiogroup"
                    aria-label="Day"
                    className="grid grid-cols-7 gap-1.5 rounded-[14px] border border-tile bg-box p-3"
                  >
                    {days.map((d, i) => (
                      // biome-ignore lint/a11y/useSemanticElements: a styled chip in a radio group
                      <button
                        key={d}
                        type="button"
                        role="radio"
                        aria-checked={draft.day === i}
                        aria-label={d}
                        className={chip(draft.day === i)}
                        onClick={() => set({ day: i })}
                      >
                        {d.slice(0, 3)}
                      </button>
                    ))}
                  </div>
                )}
                <TimePicker draft={draft} set={set} />
              </>
            )}
            <span className="pl-1 text-xs text-muted">
              {runs}
              {next}
            </span>
          </div>
          <Field label="What to do">
            {(id) => (
              <TextArea
                id={id}
                rows={4}
                placeholder="Tell the bot what to check and what to tell you"
                className="resize-none text-sm leading-[1.55]"
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
              />
            )}
          </Field>
          {available.length > 0 && (
            <div className="flex flex-col gap-2">
              <span className="pl-1 text-xs text-label">Follows skills</span>
              <div className="flex flex-wrap gap-1.5">
                {available.map((s) => {
                  const on = skills.includes(s.name);
                  return (
                    <button
                      key={s.name}
                      type="button"
                      aria-pressed={on}
                      className={`h-7.5 rounded-full border px-3 text-[13px] ${on ? "border-claude/50 bg-claude-bg text-claude" : "border-outline text-muted"}`}
                      onClick={() =>
                        setSkills(on ? skills.filter((n) => n !== s.name) : [...skills, s.name])
                      }
                    >
                      {s.name}
                    </button>
                  );
                })}
              </div>
            </div>
          )}
          {timer && (
            <div className="flex h-12 items-center gap-2.5 rounded-[14px] border border-tile bg-box px-3.5 text-sm">
              <span className="flex-1 text-muted">Paused</span>
              <Switch aria-label="Paused" checked={paused} onChange={setPaused} />
            </div>
          )}
        </div>
        {error && (
          <p role="alert" className="text-sm text-danger">
            {error.message}
          </p>
        )}
        {timer && confirming ? (
          <div className="flex items-center gap-2">
            <span className="min-w-0 flex-1 truncate text-sm">Delete {timer.name}?</span>
            <button type="button" className={button} onClick={() => setConfirming(false)}>
              Cancel
            </button>
            <button
              type="button"
              className="h-9 rounded-full bg-danger px-4 text-[13px] text-ink disabled:opacity-50"
              disabled={remove.isPending}
              onClick={() => remove.mutate(timer.id)}
            >
              Delete
            </button>
          </div>
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            {timer && (
              <button
                type="button"
                className="h-9 px-1.5 text-sm text-danger"
                onClick={() => setConfirming(true)}
              >
                Delete
              </button>
            )}
            <span className="flex-1" />
            {timer && (
              <button
                type="button"
                className={button}
                disabled={run.isPending}
                onClick={() => run.mutate(timer.id)}
              >
                Run now
              </button>
            )}
            <button type="button" className={button} onClick={onClose}>
              Cancel
            </button>
            <button
              type="submit"
              className="h-9 rounded-[10px] bg-accent px-4 text-[13px] font-medium text-accent-ink disabled:opacity-50"
              disabled={save.isPending}
            >
              {timer ? "Save" : "Create"}
            </button>
          </div>
        )}
      </form>
    </dialog>
  );
}
