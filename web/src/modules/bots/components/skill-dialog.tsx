import { useMutation } from "@tanstack/react-query";
import { type CSSProperties, type FormEvent, type ReactNode, useId, useState } from "react";
import type { Bot, Skill, Timer } from "@/api.gen";
import { Button } from "@/components/button";
import { colourOf, colourVars } from "@/components/creature";
import { Icon } from "@/components/icons";
import { Modal } from "@/components/modal";
import { TextArea, TextField } from "@/components/text-field";
import { createSkill, deleteSkill, RequestError, refused, updateSkill } from "@/lib/api-client";

const limit = 8000;

function Labelled({
  label,
  hint,
  className = "",
  children,
}: {
  label: string;
  hint: ReactNode;
  className?: string;
  children: (id: string) => ReactNode;
}) {
  const id = useId();
  return (
    <div className={className}>
      <div className="mb-1.5 flex items-baseline">
        <label htmlFor={id} className="flex-1 text-[12.5px] text-muted">
          {label}
        </label>
        <span className="text-xs text-hint">{hint}</span>
      </div>
      {children(id)}
    </div>
  );
}

// SkillDialog makes a skill, or edits one (skill): nothing is written until Create or Save. A
// refusal is the server's rule, shown here with the dialog still open. A chip for each of the
// timers that use the skill opens that routine through onOpenRoutine.
export function SkillDialog({
  bot,
  skill,
  timers,
  onOpenRoutine,
  onClose,
}: {
  bot: Bot;
  skill?: Skill;
  timers: Timer[];
  onOpenRoutine: (timer: Timer) => void;
  onClose: () => void;
}) {
  const [base] = useState(skill);
  const [name, setName] = useState(skill?.name ?? "");
  const [description, setDescription] = useState(skill?.description ?? "");
  const [text, setText] = useState(skill?.text ?? "");
  const count = [...text.trim()].length;
  const [confirming, setConfirming] = useState<"delete" | "rename">();
  const save = useMutation({
    mutationFn: () => {
      const req = { name, description, text };
      return base ? updateSkill(bot.id, base.name, req) : createSkill(bot.id, req);
    },
    onSuccess: onClose,
  });
  const remove = useMutation({
    mutationFn: (skillName: string) => deleteSkill(bot.id, skillName),
    onSuccess: onClose,
  });
  const error = save.error ?? remove.error;
  const title = base ? "Edit skill" : "New skill";
  const using = base ? timers.filter((t) => t.skills.includes(base.name)) : [];

  function submit(e: FormEvent) {
    e.preventDefault();
    if (base && name !== base.name && base.usedBy.length > 0) setConfirming("rename");
    else save.mutate();
  }

  return (
    <Modal label={title} onClose={onClose} className="h-190 max-w-260 p-0!">
      <form onSubmit={submit} className="flex min-h-0 min-w-0 flex-1 flex-col">
        <div className="flex items-center gap-3.5 border-b border-line pt-5.5 pr-16 pb-4.5 pl-7">
          <span
            aria-hidden="true"
            className="flex size-11 flex-none items-center justify-center rounded-xl bg-line text-ink"
          >
            <Icon name="book" size={20} />
          </span>
          <div className="flex min-w-0 flex-col gap-0.5">
            <h1 className={`truncate text-lg font-medium ${base ? "font-mono" : ""}`}>
              {base ? base.name : "New skill"}
            </h1>
            <span className="flex flex-wrap items-center gap-2 text-[12.5px] text-label">
              {bot.name}'s skill
              {using.length > 0 && (
                <>
                  <span aria-hidden="true">·</span>
                  <span className="sr-only">Used by</span>
                  {using.map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      style={
                        { "--bot": colourVars[colourOf(bot.look, bot.colour)] } as CSSProperties
                      }
                      className="motion-state inline-flex h-5.5 items-center gap-1.25 rounded-full bg-(--bot)/12 px-2 text-xs text-(--bot) hover:bg-(--bot)/20"
                      onClick={() => onOpenRoutine(t)}
                    >
                      <Icon name="clock" size={12} />
                      {t.name}
                    </button>
                  ))}
                </>
              )}
            </span>
          </div>
        </div>
        <button
          type="button"
          aria-label="Close"
          className="motion-state absolute top-3.5 right-3.5 flex size-8 items-center justify-center rounded-lg text-muted hover:bg-tilebg hover:text-ink"
          onClick={onClose}
        >
          <Icon name="x" size={16} />
        </button>
        <div className="flex min-h-0 flex-1 flex-col gap-4.5 px-7 py-5.5">
          <div className="grid grid-cols-[260px_minmax(0,1fr)] gap-4">
            <Labelled label="Name" hint="Lowercase and dashes">
              {(id) => (
                <TextField
                  id={id}
                  className="font-mono"
                  placeholder="writing-status-updates"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              )}
            </Labelled>
            <Labelled label="When to use it" hint="The bot reads this to decide">
              {(id) => (
                <TextField
                  id={id}
                  placeholder="What it does, and when the bot should read it"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                />
              )}
            </Labelled>
          </div>
          <Labelled
            label="How to do it"
            hint={
              <span className={`tabular-nums ${count > limit ? "text-danger" : ""}`}>
                {count.toLocaleString("en-US")} / {limit.toLocaleString("en-US")}
              </span>
            }
            className="flex min-h-0 flex-1 flex-col"
          >
            {(id) => (
              <TextArea
                id={id}
                variant="code"
                placeholder="Steps, the format you want, an example"
                className="min-h-0! resize-none! px-4 py-3.5"
                value={text}
                onChange={(e) => setText(e.target.value)}
              />
            )}
          </Labelled>
          {error && (
            <p role="alert" className="text-sm text-danger">
              {save.error instanceof RequestError && refused(save.error)
                ? save.error.reason || error.message
                : error.message}
            </p>
          )}
        </div>
        <div className="border-t border-line px-7 py-3.5">
          {base && confirming ? (
            <div className="motion-fade flex flex-col gap-2.5 rounded-xl bg-del-bg p-3.5">
              <span className="text-sm">
                {confirming === "rename"
                  ? `Rename ${base.name} to ${name}? ${base.usedBy.join(", ")} will follow the new name.`
                  : `Delete ${base.name}?${
                      base.usedBy.length > 0
                        ? ` ${base.usedBy.join(", ")} ${base.usedBy.length > 1 ? "use it; they" : "uses it; it"} will run without it.`
                        : ""
                    }`}
              </span>
              <div className="flex justify-end gap-2">
                <Button variant="secondary" onClick={() => setConfirming(undefined)}>
                  Keep it
                </Button>
                {confirming === "rename" ? (
                  <Button disabled={save.isPending} onClick={() => save.mutate()}>
                    Rename
                  </Button>
                ) : (
                  <Button
                    variant="danger"
                    disabled={remove.isPending}
                    onClick={() => remove.mutate(base.name)}
                  >
                    Delete
                  </Button>
                )}
              </div>
            </div>
          ) : (
            <div className="flex items-center gap-2">
              {base && (
                <Button variant="danger" className="-ml-2" onClick={() => setConfirming("delete")}>
                  <Icon name="trash" size={14} />
                  Delete
                </Button>
              )}
              <span className="flex-1" />
              <Button variant="secondary" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" disabled={save.isPending}>
                {base ? "Save" : "Create"}
              </Button>
            </div>
          )}
        </div>
      </form>
    </Modal>
  );
}
