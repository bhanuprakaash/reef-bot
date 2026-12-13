import { useMutation } from "@tanstack/react-query";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { type Bot, CodingCode, CodingExplore, CodingOff, type UpdateBot } from "@/api.gen";
import { Button, dangerButton, dangerSolidButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { Segmented } from "@/components/segmented";
import { Switch } from "@/components/switch";
import { TextArea } from "@/components/text-field";
import { deleteBot, updateBot } from "@/lib/api-client";
import { efforts, ModelMenu } from "@/modules/bots/components/brain-card";
import { GhostAction, SectionHead } from "@/modules/bots/components/profile-parts";
import { saveDraft } from "@/utils/draft";
import { forgetHeldDrafts } from "@/utils/held-draft";
import { saveSeen } from "@/utils/seen";
import { useDraft } from "@/utils/use-draft";

// soft joins a persona's hard-wrapped lines for reading, as markdown would; a blank line or a list
// item still starts its own line. The stored text is unchanged.
const soft = (text: string) => text.replace(/([^\n])\n(?!\n|\s*(?:[-*•]|\d+\.)\s)/g, "$1 ");

// Folded shows a long persona as its first four lines with Show more; a short one shows whole.
function Folded({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  const [long, setLong] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: the text changes what fits
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => setLong(el.scrollHeight > el.clientHeight + 1);
    const seen = new ResizeObserver(measure);
    seen.observe(el);
    measure();
    return () => seen.disconnect();
  }, [text]);
  if (!text) return <p className="text-[15px] leading-[1.65] text-label">Not set yet.</p>;
  const folded = !open && long;
  return (
    <>
      <div
        ref={box}
        className={`flex flex-col gap-2.5 text-[15px] leading-[1.65] ${open ? "" : "max-h-[6.6em] overflow-hidden"} ${folded ? "[mask-image:linear-gradient(to_bottom,black_55%,transparent)]" : ""}`}
      >
        {soft(text)
          .split(/\n{2,}/)
          .map((part, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: paragraphs of one text, in order
            <p key={i} className="whitespace-pre-wrap">
              {part}
            </p>
          ))}
      </div>
      {(long || open) && (
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="motion-state mt-1 text-[13px] text-muted hover:text-ink"
        >
          {open ? "Show less" : "Show more"}
        </button>
      )}
    </>
  );
}

const group = "inline-flex gap-0.5 rounded-lg bg-tilebg p-0.5";
const zones = Intl.supportedValuesOf("timeZone");

const codings = [
  { value: CodingOff, label: "Off" },
  { value: CodingExplore, label: "Explore only" },
  { value: CodingCode, label: "Code and explore" },
];

const allows: Record<string, string> = {
  [CodingOff]: "This bot can't start code or explore jobs.",
  [CodingExplore]: "It can ask questions about a repo. It changes nothing.",
  [CodingCode]:
    "It can ask questions and hand code changes to a job. A verified job is pushed as a draft PR.",
};

function Row({
  label,
  htmlFor,
  children,
}: {
  label: string;
  htmlFor?: string;
  children: ReactNode;
}) {
  const style = "w-30 flex-none text-[13.5px] text-muted";
  return (
    <div className="flex min-h-11 items-center">
      {htmlFor ? (
        <label htmlFor={htmlFor} className={style}>
          {label}
        </label>
      ) : (
        <span className={style}>{label}</span>
      )}
      {children}
    </div>
  );
}

function TimeZone({ bot, onChange }: { bot: Bot; onChange: (zone: string) => void }) {
  const id = useId();
  return (
    <Row label="Time zone" htmlFor={id}>
      <span className="relative inline-flex">
        <select
          id={id}
          value={bot.timezone}
          onChange={(e) => onChange(e.target.value)}
          className="motion-state field-sizing-content h-7 appearance-none rounded-lg bg-button pr-7 pl-2.5 text-[13px] text-ink outline-none hover:bg-segment focus-visible:outline-2 focus-visible:outline-muted"
        >
          {(zones.includes(bot.timezone) ? zones : [bot.timezone, ...zones]).map((zone) => (
            <option key={zone}>{zone}</option>
          ))}
        </select>
        <span className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 text-label">
          <Icon name="chevronDown" size={13} />
        </span>
      </span>
    </Row>
  );
}

// Job and voice: the persona as text with Edit. Edit makes it a focused field that saves 500 ms
// after typing stops and on blur; Done or Escape shows the text again. Leaving the field keeps it
// a field, so a click on another control lands where it was aimed.
function Persona({ bot, onSave }: { bot: Bot; onSave: (text: string) => Promise<unknown> }) {
  const persona = useDraft(bot.persona, onSave);
  const [editing, setEditing] = useState(false);
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (editing) field.current?.focus();
  }, [editing]);
  return (
    <>
      <SectionHead title="Job and voice">
        {editing ? (
          <GhostAction icon="check" onClick={() => setEditing(false)}>
            Done
          </GhostAction>
        ) : (
          <GhostAction icon="pencil" onClick={() => setEditing(true)}>
            Edit
          </GhostAction>
        )}
      </SectionHead>
      {editing ? (
        <TextArea
          ref={field}
          aria-label="Job and voice"
          className="field-sizing-content min-h-24 text-[15px] leading-[1.65]"
          {...persona}
          onKeyDown={(e) => {
            if (e.key !== "Escape") return;
            e.preventDefault();
            e.currentTarget.blur();
            setEditing(false);
          }}
        />
      ) : (
        <Folded text={persona.value} />
      )}
      <p className="mt-2.5 text-[12.5px] text-hint">
        The bot's job and voice. How the platform works is Reef's part.
      </p>
    </>
  );
}

// Delete asks in place, then goes to the first bot.
function Delete({ bot, pending, onDelete }: { bot: Bot; pending: boolean; onDelete: () => void }) {
  const [confirming, setConfirming] = useState(false);
  return (
    <div className="mt-7 border-t border-line pt-3">
      {confirming ? (
        <div className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-sm">Delete {bot.name}?</span>
          <Button variant="secondary" onClick={() => setConfirming(false)}>
            Cancel
          </Button>
          <button type="button" className={dangerSolidButton} disabled={pending} onClick={onDelete}>
            Delete
          </button>
        </div>
      ) : (
        <button
          type="button"
          className={`${dangerButton} -ml-2 gap-1.5 px-2!`}
          onClick={() => setConfirming(true)}
        >
          <Icon name="trash" size={14} />
          Delete {bot.name}
        </button>
      )}
    </div>
  );
}

// ProfileGeneral: the persona, then Model, Effort, Time zone, Coding and Web in one label column,
// then Delete. Every change is one PATCH, with no Save button.
export function ProfileGeneral({ bot }: { bot: Bot }) {
  const navigate = useNavigate();
  const update = useMutation({ mutationFn: (req: UpdateBot) => updateBot(bot.id, req) });
  const remove = useMutation({
    mutationFn: () => deleteBot(bot.id),
    onSuccess: () => {
      saveDraft(bot.id, "");
      forgetHeldDrafts(bot.id);
      saveSeen(bot.id, 0);
      navigate("/");
    },
  });
  const error = update.error ?? remove.error;
  return (
    <>
      <Persona bot={bot} onSave={(persona) => update.mutateAsync({ persona })} />
      <SectionHead title="Settings" />
      <Row label="Model">
        <ModelMenu value={bot.model} onChange={(model) => update.mutate({ model })} below />
      </Row>
      <Row label="Effort">
        <Segmented
          label="Effort"
          value={bot.effort}
          choices={efforts}
          onChange={(effort) => update.mutate({ effort })}
          className={group}
        />
      </Row>
      <TimeZone bot={bot} onChange={(timezone) => update.mutate({ timezone })} />
      <Row label="Coding">
        <Segmented
          label="Coding"
          value={bot.coding}
          choices={codings}
          onChange={(coding) => update.mutate({ coding })}
          className={group}
        />
      </Row>
      <p className="-mt-1 ml-30 text-[12.5px] text-hint">{allows[bot.coding]}</p>
      <p className="mt-1 ml-30 text-[12.5px] text-hint">
        Models and repos are in Settings › Reef agent.
      </p>
      <Row label="Web">
        <Switch aria-label="Web" checked={bot.web} onChange={(web) => update.mutate({ web })} />
      </Row>
      <p className="-mt-1 ml-30 text-[12.5px] text-hint">
        Search the web in its runs and start research jobs. Results count as outside reads.
      </p>
      <Delete bot={bot} pending={remove.isPending} onDelete={() => remove.mutate()} />
      {error && (
        <p role="alert" className="mt-3 text-[12.5px] text-del">
          {error.message}
        </p>
      )}
    </>
  );
}
