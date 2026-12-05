import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import type { Bot, Skill } from "@/api.gen";
import { Field } from "@/components/field";
import { Modal } from "@/components/modal";
import { SkillChips } from "@/components/skill-chips";
import { TextArea, TextField } from "@/components/text-field";
import { createSkill, deleteSkill, updateSkill } from "@/lib/api-client";

const button =
  "h-9 flex-none rounded-[10px] border border-outline px-3.5 text-[13px] text-ink disabled:opacity-50";
const limit = 8000;

// SkillDialog makes a skill, or edits one (skill): nothing is written until Create or Save. A
// refusal is the server's rule, shown here with the dialog still open.
export function SkillDialog({
  bot,
  skill,
  onClose,
}: {
  bot: Bot;
  skill?: Skill;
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

  function submit(e: FormEvent) {
    e.preventDefault();
    if (base && name !== base.name && base.usedBy.length > 0) setConfirming("rename");
    else save.mutate();
  }

  return (
    <Modal label={title} onClose={onClose} className="max-w-140">
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col gap-4.5">
        <div className="flex min-h-0 flex-col gap-4.5 overflow-y-auto">
          <div className="flex items-baseline justify-between gap-3">
            <h2 className="text-base">{title}</h2>
            <span className="truncate text-xs text-label">{bot.name}</span>
          </div>
          <div className="flex flex-col gap-2">
            <Field label="Name">
              {(id) => (
                <TextField
                  id={id}
                  className="font-mono"
                  placeholder="writing-status-updates"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              )}
            </Field>
            <span className="pl-1 text-xs text-hint">
              Up to 64 lowercase letters, digits and hyphens. No hyphen at the start or end, or two
              in a row.
            </span>
          </div>
          <Field label="When to use it">
            {(id) => (
              <TextField
                id={id}
                placeholder="What it does, and when the bot should read it"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
            )}
          </Field>
          <div className="flex flex-col gap-2">
            <Field label="How to do it">
              {(id) => (
                <TextArea
                  id={id}
                  rows={11}
                  placeholder="Steps, the format you want, an example"
                  className="resize-none font-mono text-[13px] leading-[1.6]"
                  value={text}
                  onChange={(e) => setText(e.target.value)}
                />
              )}
            </Field>
            <span
              className={`pr-1 text-right text-xs tabular-nums ${count > limit ? "text-danger" : "text-hint"}`}
            >
              {count.toLocaleString("en-US")} / {limit.toLocaleString("en-US")}
            </span>
          </div>
          {base && <SkillChips label="Used by" names={base.usedBy} />}
        </div>
        {error && (
          <p role="alert" className="text-sm text-danger">
            {error.message}
          </p>
        )}
        {base && confirming ? (
          <div className="flex flex-col gap-2.5 rounded-[14px] bg-del-bg p-3.5">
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
              <button type="button" className={button} onClick={() => setConfirming(undefined)}>
                Keep it
              </button>
              {confirming === "rename" ? (
                <button
                  type="button"
                  className="h-9 rounded-[10px] bg-accent px-3.5 text-[13px] font-medium text-accent-ink disabled:opacity-50"
                  disabled={save.isPending}
                  onClick={() => save.mutate()}
                >
                  Rename
                </button>
              ) : (
                <button
                  type="button"
                  className="h-9 rounded-[10px] bg-danger px-3.5 text-[13px] font-medium text-ink disabled:opacity-50"
                  disabled={remove.isPending}
                  onClick={() => remove.mutate(base.name)}
                >
                  Delete
                </button>
              )}
            </div>
          </div>
        ) : (
          <div className="flex items-center gap-2">
            {base && (
              <button
                type="button"
                className="h-9 px-1.5 text-sm text-danger"
                onClick={() => setConfirming("delete")}
              >
                Delete
              </button>
            )}
            <span className="flex-1" />
            <button type="button" className={button} onClick={onClose}>
              Cancel
            </button>
            <button
              type="submit"
              className="h-9 rounded-[10px] bg-accent px-4 text-[13px] font-medium text-accent-ink disabled:opacity-50"
              disabled={save.isPending}
            >
              {base ? "Save" : "Create"}
            </button>
          </div>
        )}
      </form>
    </Modal>
  );
}
