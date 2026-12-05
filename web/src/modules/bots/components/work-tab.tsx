import { useMutation } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { type Bot, type Timer, TimerFollowup, TimerRoutine } from "@/api.gen";
import { outlineButton, RowText, rowClass } from "@/components/settings-ui";
import { Switch } from "@/components/switch";
import { deleteTimer, updateRoutine } from "@/lib/api-client";
import { NewRoutineEditor, RoutineEditor } from "@/modules/bots/components/routine-editor";
import { describeSchedule } from "@/utils/schedule";
import { when } from "@/utils/time";

const card = "divide-y divide-line overflow-hidden rounded-[14px] border border-tile bg-box";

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
  onOpen,
}: {
  bot: Bot;
  routines: Timer[];
  followups: Timer[];
  onOpen: (routine: number | "new") => void;
}) {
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
                  className={outlineButton}
                  disabled={cancel.isPending}
                  onClick={() => cancel.mutate(t)}
                >
                  Cancel
                </button>
              </div>
            ))}
          </div>
        ) : (
          <p className="rounded-[14px] border border-tile bg-box p-3.5 text-[13px] text-muted">
            None yet
          </p>
        )}
      </Section>
      <Section label="Coding jobs">
        <p className="rounded-[14px] border border-tile bg-box p-3.5 text-[13px] text-muted">
          Coming soon
        </p>
      </Section>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error.message}
        </p>
      )}
    </>
  );
}

// routine is the one open in the editor, a modal over the lists: an id, or "new". An id that is no
// routine here (a follow-up, or one deleted since) opens nothing.
export function WorkTab({
  bot,
  timers,
  routine,
  onRoutine,
}: {
  bot: Bot;
  timers: Timer[];
  routine?: number | "new";
  onRoutine: (routine?: number | "new") => void;
}) {
  const routines = timers.filter((t) => t.kind === TimerRoutine);
  const open = routines.find((t) => t.id === routine);
  const back = () => onRoutine(undefined);
  return (
    <>
      <Lists
        bot={bot}
        routines={routines}
        followups={timers.filter((t) => t.kind === TimerFollowup)}
        onOpen={onRoutine}
      />
      {(routine === "new" || open) && (
        <dialog
          ref={(el) => {
            if (el && !el.open) el.showModal();
          }}
          aria-label="Routine"
          onClose={back}
          className="m-auto max-h-[calc(100vh-48px)] w-full max-w-md overflow-y-auto rounded-[22px] border border-composer-line bg-popover p-6 text-ink shadow-[0_18px_48px_rgba(0,0,0,.55)] backdrop:bg-scrim"
        >
          {open ? (
            <RoutineEditor key={open.id} bot={bot} timer={open} onBack={back} />
          ) : (
            <NewRoutineEditor bot={bot} onBack={back} onCreated={onRoutine} />
          )}
        </dialog>
      )}
    </>
  );
}
