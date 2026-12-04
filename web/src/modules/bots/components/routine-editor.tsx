import { useMutation } from "@tanstack/react-query";
import { type ChangeEvent, type FocusEvent, type ReactNode, useState } from "react";
import type { Bot, NewRoutine, Timer, UpdateRoutine } from "@/api.gen";
import { Field } from "@/components/field";
import { Segmented } from "@/components/segmented";
import { outlineButton, solidButton } from "@/components/settings-ui";
import { Switch } from "@/components/switch";
import { TextArea, TextField } from "@/components/text-field";
import { createRoutine, deleteTimer, runRoutine, updateRoutine } from "@/lib/api-client";
import { choice, Row } from "@/modules/bots/components/brain-card";
import { useDraft } from "@/modules/bots/hooks/use-draft";
import { formatSchedule, parseSchedule } from "@/utils/schedule";
import { when } from "@/utils/time";

const repeats = [
  { value: "daily", label: "Daily" },
  { value: "weekdays", label: "Weekdays" },
  { value: "every", label: "Every" },
];

type Input = HTMLInputElement | HTMLTextAreaElement;
type Text = {
  value: string;
  onChange: (e: ChangeEvent<Input>) => void;
  onBlur?: (e: FocusEvent<Input>) => void;
};

const inputClass =
  "h-8 rounded-[9px] border border-tile bg-bg px-2.5 text-center focus:border-muted";

function Form({
  title,
  status,
  onBack,
  zone,
  name,
  prompt,
  at,
  every,
  repeat,
  onRepeat,
  paused,
  onPaused,
  next,
  error,
  children,
}: {
  title: string;
  status: string;
  onBack: () => void;
  zone: string;
  name: Text;
  prompt: Text;
  at: Text;
  every: Text;
  repeat: string;
  onRepeat: (repeat: string) => void;
  paused: boolean;
  onPaused: (paused: boolean) => void;
  next?: number;
  error?: string;
  children: ReactNode;
}) {
  return (
    <section aria-label="Routine" className="flex flex-col gap-4.5">
      <div className="flex items-center gap-2">
        <button
          type="button"
          aria-label="Back to routines"
          onClick={onBack}
          className="flex size-8.5 flex-none items-center justify-center rounded-[10px] text-muted hover:bg-field hover:text-ink"
        >
          <svg
            aria-hidden="true"
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
          >
            <path d="M15 6l-6 6 6 6" />
          </svg>
        </button>
        <h2 className="min-w-0 flex-1 truncate text-[15px] font-normal">{title}</h2>
        <span className="text-[13px] text-label">{status}</span>
      </div>
      <Field label="Name">{(id) => <TextField id={id} {...name} />}</Field>
      <div className="flex flex-col gap-2">
        <span className="pl-1 text-xs text-label">Schedule</span>
        <div className="divide-y divide-line overflow-hidden rounded-[14px] border border-tile bg-box">
          <Row title="Repeat">
            <Segmented
              label="Repeat"
              value={repeat}
              choices={repeats}
              onChange={onRepeat}
              className="flex rounded-[9px] bg-bg p-0.5"
              choiceClass={choice}
            />
          </Row>
          {repeat === "every" ? (
            <Row title="Every">
              <TextField
                size="bare"
                width="w-16"
                aria-label="Every"
                inputMode="numeric"
                className={inputClass}
                {...every}
              />
              <span className="text-[13px] text-muted">minutes</span>
            </Row>
          ) : (
            <Row title="At">
              <TextField size="bare" width="w-18" aria-label="At" className={inputClass} {...at} />
              <span className="text-xs text-label">{zone}</span>
            </Row>
          )}
        </div>
        {error && (
          <p role="alert" className="pl-1 text-xs text-danger">
            {error}
          </p>
        )}
        {next !== undefined && (
          <span className="pl-1 text-xs text-hint">Next: {when(next, zone)}</span>
        )}
      </div>
      <Field label="What to do">
        {(id) => (
          <div className="flex flex-col rounded-[14px] border border-tile bg-box focus-within:border-segment">
            <TextArea
              id={id}
              variant="bare"
              rows={5}
              className="px-3.5 pt-3 pb-1 text-sm leading-[1.55]"
              {...prompt}
            />
            <span className="px-3.5 pb-2.5 text-[11px] text-hint">
              The routine's instruction, in your words.
            </span>
          </div>
        )}
      </Field>
      <div className="divide-y divide-line overflow-hidden rounded-[14px] border border-tile bg-box">
        <Row title="Paused">
          <Switch aria-label="Paused" checked={paused} onChange={onPaused} />
        </Row>
      </div>
      {children}
    </section>
  );
}

// An existing routine saves each field on change, like Profile; the stream brings the saved
// routine back.
export function RoutineEditor({
  bot,
  timer,
  onBack,
}: {
  bot: Bot;
  timer: Timer;
  onBack: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const update = useMutation({
    mutationFn: (req: UpdateRoutine) => updateRoutine(bot.id, timer.id, req),
  });
  const run = useMutation({ mutationFn: () => runRoutine(bot.id, timer.id) });
  const remove = useMutation({
    mutationFn: () => deleteTimer(bot.id, timer.id),
    onSuccess: onBack,
  });
  const { repeat, at, every } = parseSchedule(timer.schedule);
  const save = (req: UpdateRoutine) => update.mutateAsync(req);
  const fields = {
    name: useDraft(timer.name, (name) => save({ name })),
    prompt: useDraft(timer.prompt, (prompt) => save({ prompt })),
    at: useDraft(at, (text) => save({ schedule: formatSchedule(repeat, text) })),
    every: useDraft(every, (text) => save({ schedule: formatSchedule("every", text) })),
  };
  const error = run.error ?? remove.error;
  return (
    <Form
      title={timer.name}
      status={update.isPending ? "Saving…" : update.isSuccess ? "Saved" : ""}
      onBack={onBack}
      zone={bot.timezone}
      {...fields}
      repeat={repeat}
      onRepeat={(r) => save({ schedule: formatSchedule(r, r === "every" ? every : at) })}
      paused={timer.paused}
      onPaused={(paused) => save({ paused })}
      next={timer.next}
      error={update.error?.message}
    >
      {confirming ? (
        <div className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-sm">Delete {timer.name}?</span>
          <button type="button" className={outlineButton} onClick={() => setConfirming(false)}>
            Cancel
          </button>
          <button
            type="button"
            className={solidButton}
            disabled={remove.isPending}
            onClick={() => remove.mutate()}
          >
            Delete
          </button>
        </div>
      ) : (
        <div className="flex gap-2">
          <button
            type="button"
            className={solidButton}
            disabled={run.isPending}
            onClick={() => run.mutate()}
          >
            Run now
          </button>
          <button type="button" className={outlineButton} onClick={() => setConfirming(true)}>
            Delete routine
          </button>
        </div>
      )}
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error.message}
        </p>
      )}
    </Form>
  );
}

// A new routine writes nothing until Create routine.
export function NewRoutineEditor({
  bot,
  onBack,
  onCreated,
}: {
  bot: Bot;
  onBack: () => void;
  onCreated: (id: number) => void;
}) {
  const [draft, setDraft] = useState<NewRoutine>({
    name: "",
    schedule: "weekdays 09:00",
    prompt: "",
    paused: false,
  });
  const create = useMutation({
    mutationFn: () => createRoutine(bot.id, draft),
    onSuccess: (timer) => onCreated(timer.id),
  });
  const { repeat, at, every } = parseSchedule(draft.schedule);
  const set = (change: Partial<NewRoutine>) => setDraft({ ...draft, ...change });
  const text = (key: "name" | "prompt"): Text => ({
    value: draft[key],
    onChange: (e) => set({ [key]: e.target.value }),
  });
  return (
    <Form
      title="New routine"
      status=""
      onBack={onBack}
      zone={bot.timezone}
      name={text("name")}
      prompt={text("prompt")}
      at={{ value: at, onChange: (e) => set({ schedule: formatSchedule(repeat, e.target.value) }) }}
      every={{
        value: every,
        onChange: (e) => set({ schedule: formatSchedule("every", e.target.value) }),
      }}
      repeat={repeat}
      onRepeat={(r) => set({ schedule: formatSchedule(r, r === "every" ? every : at) })}
      paused={draft.paused}
      onPaused={(paused) => set({ paused })}
      error={create.error?.message}
    >
      <div className="flex gap-2">
        <button
          type="button"
          className={solidButton}
          disabled={create.isPending}
          onClick={() => create.mutate()}
        >
          Create routine
        </button>
      </div>
    </Form>
  );
}
