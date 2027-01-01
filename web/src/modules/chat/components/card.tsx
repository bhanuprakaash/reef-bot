import { useMutation } from "@tanstack/react-query";
import { type ReactNode, useRef, useState } from "react";
import {
  type Bot,
  CardAnswered,
  type Card as CardData,
  CardDiscarded,
  CardDone,
  CardFailed,
  CardFollowup,
  CardJob,
  CardMemory,
  CardPending,
  CardPersona,
  CardReplaced,
  CardSend,
  CardSkill,
  CardStale,
  CardUnsure,
  UndoOpen,
  UndoUndone,
} from "@/api.gen";
import { Button, ghostButton, link, quiet, secondaryButton } from "@/components/button";
import { Crab } from "@/components/crab";
import { Icon, type IconName } from "@/components/icons";
import { SlackLogo } from "@/components/logos";
import { SkillChips } from "@/components/skill-chips";
import { TextArea } from "@/components/text-field";
import { answerCard, said, sendMessage, undoCard } from "@/lib/api-client";
import { Live } from "@/modules/chat/components/live";
import { Needs } from "@/modules/chat/components/needs";
import { jobName, kindLabel } from "@/utils/job";
import { type DiffLine, diffLines } from "@/utils/line-diff";
import { describeSchedule } from "@/utils/schedule";
import { clock, when } from "@/utils/time";

// What each kind's primary button says.
const accept = {
  send: "Send",
  memory: "Approve",
  persona: "Set",
  routine: "Set it",
  followup: "Set",
  skill: "Save it",
  job: "Start",
};
// What has not happened while a card waits. A follow-up to a job says it is not sent, and a routine's
// removal that it is not removed.
const notYet = {
  send: "Not sent yet",
  memory: "Not saved yet",
  persona: "Not set yet",
  routine: "Not set yet",
  followup: "Not set yet",
  skill: "Not saved yet",
  job: "Not started yet",
};
type Tone = "ok" | "closed" | "look" | "bad";
const tones: Record<Tone, { icon: IconName; text: string }> = {
  ok: { icon: "check", text: "text-ok" },
  closed: { icon: "x", text: "text-ink-2" },
  look: { icon: "clock", text: "text-warn" },
  bad: { icon: "x", text: "text-del" },
};

// A name as two are compared: without case, a leading # or @ and surrounding space.
const plain = (name: string) => name.trim().replace(/^[#@]/, "").trim().toLowerCase();

// The names in Slack's name for an id, as plain gives them: a DM's has everyone in it, "; " between.
const names = (name: string) => name.split("; ").map(plain);

// The bot may add to a name, as in "#eng, in reply to Priya", but "Sam Lee" is not Slack's "Sam".
const isNamed = (label: string, name: string) =>
  names(name).some(
    (n) => plain(label).startsWith(n) && /^\s*($|[,(:])/.test(plain(label).slice(n.length)),
  );

type Outcome = { tone: Tone; words: string };

// How an ended card ends: one line of words and the tone it is drawn in.
function outcome(card: CardData, zone: string): Outcome | undefined {
  const edited = card.final && card.final !== card.text;
  const at = card.ended ? clock(card.ended, zone) : "";
  switch (card.state) {
    case CardDone: {
      const ok = (words: string): Outcome =>
        card.undo === UndoUndone
          ? { tone: "closed", words: `Undone: ${words}` }
          : { tone: "ok", words };
      if (card.routine) {
        const r = card.routine;
        return ok(
          r.remove
            ? `Routine removed: ${r.name}`
            : `Routine set: ${r.renameTo ?? r.name} · ${describeSchedule(r.schedule).toLowerCase()}${r.paused ? " · paused" : ""}`,
        );
      }
      if (card.followup) return ok(`Follow-up set: ${when(card.followup.at, zone)}`);
      const lead = edited ? "Edited and " : "";
      const job = card.job;
      if (job?.job)
        return ok(job.goal ? `Sent to: ${job.goal}` : `Sent to the ${jobName(job.kind)}`);
      if (job) return ok(`Started: ${card.text}`);
      switch (card.kind) {
        case CardSend:
          return ok(
            edited
              ? `Edited and sent · ${at}`
              : `Sent to ${card.name || card.label || card.channel} · ${at}`,
          );
        case CardMemory: {
          // With an Undo there was no click, so the line has to say what was written.
          if (!card.undo) return ok(lead ? "Edited and remembered" : "Remembered");
          const text = card.final || card.text;
          return ok(
            text.trim() ? `Remembered: ${text}` : `Forgot: ${card.old?.replace(/^- /, "")}`,
          );
        }
        case CardSkill:
          return ok(`${lead ? "Edited and saved skill" : "Saved skill"} ${card.skill?.name}`);
        default:
          return ok("Job and voice set");
      }
    }
    case CardDiscarded:
      return { tone: "closed", words: "Discarded" };
    case CardReplaced:
      return { tone: "closed", words: "Replaced by a newer card" };
    case CardStale:
      return { tone: "look", words: "Stale — redraft?" };
    case CardUnsure:
      return {
        tone: "look",
        words:
          card.kind === CardSend
            ? "May have been sent — check Slack"
            : card.kind === CardMemory
              ? "May have been saved — check Shared memory in Settings"
              : card.kind === CardPersona
                ? "May have been set — check the persona"
                : card.kind === CardSkill
                  ? "May have been saved — check the skill"
                  : card.kind === CardJob
                    ? "May have started — check the side panel"
                    : "May have been set — check the side panel",
      };
    case CardFailed:
      return { tone: "bad", words: `Not done — ${card.result}` };
    default:
      return undefined;
  }
}

// Added is a persona card's text with what it adds to the persona it changes highlighted: each
// sentence or line the old persona lacks. A card with no old persona highlights nothing.
function Added({ text, old }: { text: string; old: string }) {
  if (!old) return text;
  const parts = text.match(/[^.!?\n]+[.!?]*[ \t]*|\n+/g) ?? [text];
  return parts.map((part, i) =>
    part.trim() && !old.includes(part.trim()) ? (
      // biome-ignore lint/suspicious/noArrayIndexKey: parts of one text, in order
      <mark key={i} className="rounded-xs bg-ok/14 px-0.5 text-ok-soft">
        {part}
      </mark>
    ) : (
      // biome-ignore lint/suspicious/noArrayIndexKey: parts of one text, in order
      <span key={i}>{part}</span>
    ),
  );
}

// The description in a SKILL.md's frontmatter, "" when there is none.
function oldDescription(file: string): string {
  const front = file.match(/^---\r?\n([\s\S]*?)\r?\n---[ \t]*(?:\r?\n|$)/)?.[1] ?? "";
  const raw = front.match(/^description:[ \t]*(.*)$/m)?.[1]?.trim() ?? "";
  try {
    return raw.startsWith('"') ? JSON.parse(raw) : raw;
  } catch {
    return raw;
  }
}

// A labelled row of a card's field, under a hairline unless it is the first.
function Line({ label, first, children }: { label: string; first?: boolean; children: ReactNode }) {
  return (
    <div className={`flex gap-2.5 px-3 py-2 ${first ? "" : "border-t border-line"}`}>
      <span className="w-16 flex-none text-ink-2">{label}</span>
      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</span>
    </div>
  );
}

const body = "px-3 py-2.5 text-body whitespace-pre-wrap [overflow-wrap:anywhere]";

// What a routine or follow-up card sets.
function Proposal({ card, zone }: { card: CardData; zone: string }) {
  const r = card.routine;
  const f = card.followup;
  const name = r?.renameTo ? (
    <>
      <s className="text-ink-3">{r.name}</s> → {r.renameTo}
    </>
  ) : (
    r?.name
  );
  const schedule = r?.old && r.old.schedule !== r.schedule && (
    <>
      <s className="text-ink-3">{describeSchedule(r.old.schedule)}</s> →{" "}
    </>
  );
  const shown = card.final || card.text;
  const skills = (!r?.remove && (r?.skills ?? f?.skills)) || [];
  const removed =
    r?.old && !r.remove ? (r.old.skills ?? []).filter((n) => !r.skills?.includes(n)) : [];
  return (
    <>
      {r && (
        <Line label="Name" first>
          {name}
        </Line>
      )}
      {r && !r.remove && (
        <Line label="When">
          {schedule}
          {describeSchedule(r.schedule)}
          {r.paused ? " · paused" : !r.old && r.next ? ` · first run ${when(r.next, zone)}` : ""}
        </Line>
      )}
      {f && (
        <Line label="When" first>
          {when(f.at, zone)} · once
        </Line>
      )}
      {!r?.remove && (
        <Line label="Does">
          {r?.old?.prompt === shown ? (
            <span className="text-ink-2">Instruction unchanged.</span>
          ) : (
            <span className="text-body">“{shown}”</span>
          )}
        </Line>
      )}
      {(skills.length > 0 || removed.length > 0) && (
        <div className="border-t border-line px-3 py-2">
          <SkillChips label="Follows" names={skills} removed={removed} />
        </div>
      )}
    </>
  );
}

// A skill card's whole text; in a change, the lines it drops and adds are marked.
function SkillText({ card, shown }: { card: CardData; shown: string }) {
  const old = card.skill?.old.replace(/^---\r?\n[\s\S]*?\r?\n---[ \t]*(\r?\n|$)/, "").trim();
  const lines: DiffLine[] = old
    ? diffLines(old, shown.trim())
    : shown.split("\n").map((text) => ({ text }));
  const line = "flex gap-2 px-3 py-px font-mono text-code";
  return (
    <div className="flex flex-col border-t border-line py-2">
      {lines.map(({ text, mark }, i) =>
        mark === "del" ? (
          // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
          <div key={i} className={`${line} bg-del/7 text-del`}>
            <span aria-hidden="true">−</span>
            <del className="whitespace-pre-wrap">{text}</del>
          </div>
        ) : mark === "add" ? (
          // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
          <div key={i} className={`${line} bg-ok/7 text-ok`}>
            <span aria-hidden="true">+</span>
            <ins className="whitespace-pre-wrap no-underline">{text}</ins>
          </div>
        ) : (
          // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
          <div key={i} className={`${line} text-ink-2`}>
            <span aria-hidden="true"> </span>
            <span className="whitespace-pre-wrap">{text || " "}</span>
          </div>
        ),
      )}
    </div>
  );
}

// The box of what a card sets. editor, while the owner edits, takes the place of the text.
function Fields({ card, zone, editor }: { card: CardData; zone: string; editor?: ReactNode }) {
  const shown = card.final || card.text;
  const sk = card.skill;
  const job = card.job;
  const limits = [job?.minutes && `${job.minutes} min`, job?.usd && `$${job.usd}`]
    .filter(Boolean)
    .join(" · ");
  return (
    <div className="overflow-hidden rounded-lg border border-line bg-s2 text-ui">
      {card.routine || card.followup ? (
        <>
          <Proposal card={card} zone={zone} />
          {editor}
        </>
      ) : sk ? (
        <>
          <Line label="When" first>
            {oldDescription(sk.old) && oldDescription(sk.old) !== sk.description && (
              <>
                <s className="text-ink-3">{oldDescription(sk.old)}</s>{" "}
              </>
            )}
            {sk.description}
          </Line>
          {editor ?? <SkillText card={card} shown={shown} />}
        </>
      ) : card.kind === CardSend ? (
        <>
          <Line label="To" first>
            {card.name || card.label ? (
              <>
                {card.name || card.label} · <span className="font-mono">{card.channel}</span>
              </>
            ) : (
              <span className="font-mono">{card.channel}</span>
            )}
            {card.replyTo && " in a thread"}
            {card.name && card.label && !isNamed(card.label, card.name) && (
              <span className="block text-warn">The bot wrote “{card.label}”</span>
            )}
            {!card.name && card.label && plain(card.label) !== plain(card.channel ?? "") && (
              <span className="block text-warn">
                Slack hasn’t shown Reef a name for this id, so the name isn’t checked
              </span>
            )}
          </Line>
          {editor ?? <p className={`${body} border-t border-line`}>{shown}</p>}
        </>
      ) : (
        <>
          {job?.goal && (
            <Line label="Goal" first>
              <span className="line-clamp-2">{job.goal}</span>
            </Line>
          )}
          {job?.repo && (
            <Line label="Repo" first>
              {job.repo} · <span className="font-mono">{job.path}</span>
            </Line>
          )}
          {editor ??
            (card.kind === CardPersona ? (
              <p className={body}>
                <Added text={shown} old={card.old ?? ""} />
              </p>
            ) : (
              shown && (
                <p className={`${body} ${job?.repo || job?.goal ? "border-t border-line" : ""}`}>
                  {shown}
                </p>
              )
            ))}
          {card.kind === CardMemory && card.old && (
            <p className="px-3 py-2 text-meta text-ink-2 not-first:border-t not-first:border-line">
              Replaces: <s className="text-ink-3">{card.old}</s>
            </p>
          )}
          {job?.ref && (
            <Line label="From">
              <span className="font-mono">{job.ref}</span>
            </Line>
          )}
          {job?.check && (
            <Line label="Checks">
              <span className="whitespace-pre-wrap font-mono">{job.check.join("\n")}</span>
            </Line>
          )}
          {limits && <Line label="Limits">{limits}</Line>}
        </>
      )}
    </div>
  );
}

const outcomeLine =
  "flex min-h-9 max-w-full items-center gap-2 self-center px-0.5 text-ui tabular-nums";

// What opens under a card at the end of the chat would open out of sight.
const reveal = (el: HTMLElement | null) => el?.scrollIntoView({ block: "nearest" });

// A card that applied with no click: its line, its box on Show, and Undo. A refused Undo says why,
// with the text before, the bot's and the one now.
function Applied({
  botId,
  zone,
  card,
  ended,
  fade,
  needs,
}: {
  botId: number;
  zone: string;
  card: CardData;
  ended: Outcome;
  fade: boolean;
  needs: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const undo = useMutation({ mutationFn: () => undoCard(botId, card.id) });
  const refused = card.undo === UndoOpen && undo.data?.why ? undo.data : undefined;
  return (
    <div data-card data-state={card.state} className="flex flex-col items-center gap-1.5">
      <div className={`${outcomeLine} ${fade ? "motion-fade" : ""} ${tones[ended.tone].text}`}>
        <Icon name={tones[ended.tone].icon} size={14} />
        <span className="min-w-0 max-w-110 truncate">{ended.words}</span>
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className={`${quiet} flex-none`}
        >
          {open ? "Hide" : "Show"}
        </button>
        {card.undo === UndoOpen && (
          <button
            type="button"
            disabled={undo.isPending}
            onClick={() => undo.mutate()}
            className={`${quiet} flex-none`}
          >
            Undo
          </button>
        )}
      </div>
      {undo.error && (
        <small role="alert" className="text-ui text-del">
          Couldn't undo: {undo.error.message}
        </small>
      )}
      {refused && (
        <div ref={reveal} className="flex w-110 max-w-full flex-col gap-1.5">
          <small role="alert" className="text-ui text-del">
            Couldn't undo: {refused.why}.
          </small>
          <div className="overflow-hidden rounded-lg border border-line bg-s2 text-ui">
            {[
              ["Before", refused.before],
              ["What the bot saved", refused.after],
              ["Now", refused.now],
            ].map(([label, text]) => (
              <section key={label} aria-label={label} className="border-line not-first:border-t">
                <h4 className="px-3 pt-2 text-ink-2">{label}</h4>
                <p className={`${body} max-h-40 overflow-y-auto pt-1!`}>
                  {text || <span className="text-ink-2">None</span>}
                </p>
              </section>
            ))}
          </div>
        </div>
      )}
      {open && (
        <div ref={reveal} className="w-110 max-w-full">
          <Fields card={card} zone={zone} />
        </div>
      )}
      {needs && <div className="w-110 max-w-full empty:hidden">{needs}</div>}
    </div>
  );
}

// The head of a card: what it is, and where it stands.
function Head({
  icon,
  title,
  stand,
  editing,
  asks,
}: {
  icon: ReactNode;
  title: ReactNode;
  stand: string;
  editing: boolean;
  // asks: the card waits for the owner's OK.
  asks: boolean;
}) {
  return (
    <div className="flex min-h-6 items-center gap-2 px-0.5">
      <span className="flex flex-none">{icon}</span>
      <span className="min-w-0 flex-1 text-title">{title}</span>
      {stand && (
        <span
          className={`flex h-6 flex-none items-center gap-1.5 text-meta ${asks ? "text-warn" : "text-ink-2"} ${editing ? "rounded-full border border-line-2 px-2" : ""}`}
        >
          {asks && <span aria-hidden="true" className="size-1.5 rounded-full bg-warn" />}
          {stand}
        </span>
      )}
    </div>
  );
}

// Stack is what a card on screen knows of the pending memory changes stacked with it: which one it
// is, and how to step to another or answer them all.
type Stack = {
  at: number;
  of: number;
  step: (by: number) => void;
  all: (accept: boolean) => void;
};

function Card({
  bot,
  card,
  stack,
  held,
  onSettings,
}: {
  bot: Bot;
  card: CardData;
  stack?: Stack;
  // held: an Approve all or Discard all is still answering this card.
  held?: boolean;
  onSettings: (page: string) => void;
}) {
  const { id: botId, timezone: zone } = bot;
  // The owner's edit, while the text is open for editing.
  const [edit, setEdit] = useState<string>();
  const answer = useMutation({
    mutationFn: (req: { accept: boolean; text?: string }) => answerCard(botId, card.id, req),
  });
  const redraft = useMutation({
    mutationFn: () => sendMessage(botId, { id: crypto.randomUUID(), text: "Redraft it." }),
  });
  const pending = card.state === CardPending;
  const asked = card.state === CardAnswered;
  const timer = card.routine || card.followup;
  const shown = card.final || card.text;
  const busy = answer.isPending || answer.isSuccess || held;
  const editing = pending && edit !== undefined;
  const ended = !pending && !asked ? outcome(card, zone) : undefined;
  // A card that ended before the chat showed it keeps its line still; one that ends here fades in.
  const endedAtMount = useRef(ended !== undefined).current;
  const r = card.routine;
  const sk = card.skill;
  const job = card.job;
  const wait = asked
    ? card.kind === CardSend || job?.job
      ? "Sending…"
      : job
        ? "Starting…"
        : "Saving…"
    : "";
  const todo = job?.job
    ? notYet.send
    : r?.remove
      ? "Not removed yet"
      : notYet[card.kind as keyof typeof notYet];
  const stand = wait || (editing ? "Editing" : pending ? todo : "");

  const icon = job ? (
    <span className="text-brand-claude">
      <Crab size={16} cut="var(--color-s1)" />
    </span>
  ) : timer ? (
    <Icon name={card.followup ? "timer" : "clock"} className="text-(--bot)" />
  ) : sk ? (
    <Icon name="book" className="text-ink-2" />
  ) : card.kind === CardSend ? (
    <SlackLogo size={16} />
  ) : card.kind === CardMemory ? (
    <Icon name="file" className="text-ink-2" />
  ) : (
    <Icon name="user" className="text-ink-2" />
  );
  const title = job ? (
    job.job ? (
      `More work for a ${jobName(job.kind)}`
    ) : (
      `${kindLabel(job.kind)} job`
    )
  ) : r ? (
    r.remove ? (
      "Remove routine"
    ) : !r.old ? (
      "New routine"
    ) : r.paused && !r.old.paused ? (
      "Pause routine"
    ) : (
      "Change routine"
    )
  ) : card.followup ? (
    "Follow-up"
  ) : sk ? (
    <>
      {sk.old ? "Change skill" : "New skill"} · <span className="font-mono">{sk.name}</span>
    </>
  ) : card.kind === CardSend ? (
    "Slack message"
  ) : card.kind === CardMemory ? (
    `Wants to ${card.old ? "change what it remembers" : "remember this"}`
  ) : (
    "Job and voice"
  );

  // Once set, a persona card tells of what its job lacks only while that job is still the bot's. A
  // routine card does only if it was set with no click and can still be undone.
  const needs = card.needs &&
    (!ended ||
      (r && card.undo === UndoOpen) ||
      (card.state === CardDone && shown.trim() === bot.persona.trim())) && (
      <Needs bot={bot} needs={card.needs} onSettings={onSettings} />
    );
  const editor = editing ? (
    <div className="border-t border-line p-2">
      <TextArea
        variant={sk ? "mono" : "body"}
        aria-label="Card text"
        rows={4}
        value={edit}
        onChange={(e) => setEdit(e.target.value)}
      />
    </div>
  ) : undefined;

  if (ended && card.undo) {
    return (
      <Applied
        botId={botId}
        zone={zone}
        card={card}
        ended={ended}
        fade={!endedAtMount}
        needs={needs}
      />
    );
  }

  if (ended) {
    return (
      <>
        <div
          data-card
          data-state={card.state}
          className={`${outcomeLine} ${endedAtMount ? "" : "motion-fade"} ${tones[ended.tone].text}`}
        >
          <Icon name={tones[ended.tone].icon} size={14} />
          <span
            className={
              card.job && card.state === CardDone ? "min-w-0 max-w-110 truncate" : "min-w-0"
            }
          >
            {ended.words}
          </span>
          {card.state === CardStale && (
            <button
              type="button"
              disabled={redraft.isPending || redraft.isSuccess}
              onClick={() => redraft.mutate()}
              className={`${link} ml-auto flex-none`}
            >
              Redraft
            </button>
          )}
        </div>
        {card.state === CardReplaced && edit !== undefined && edit !== shown && (
          <div className="flex w-110 max-w-full flex-col gap-1 self-center">
            <small className="text-meta text-ink-3">Your edit, not sent</small>
            <p className="whitespace-pre-wrap text-body text-ink-2 select-text [overflow-wrap:anywhere]">
              {edit}
            </p>
          </div>
        )}
        {needs && <div className="w-110 max-w-full self-center empty:hidden">{needs}</div>}
        {redraft.error && (
          <small role="alert" className="self-center text-ui text-del">
            {redraft.error.message}
          </small>
        )}
      </>
    );
  }

  return (
    <article
      data-card
      data-state={card.state}
      className="flex w-110 max-w-full flex-col gap-2 self-start rounded-2xl border border-line-2 bg-s1 p-3 text-body"
    >
      <Head
        icon={icon}
        title={title}
        stand={stand}
        editing={editing && !wait}
        asks={pending && !editing && !wait}
      />
      <Fields card={card} zone={zone} editor={editor} />
      {needs}
      {answer.isError && (
        <small role="alert" className="text-ui text-del">
          Couldn't {card.kind === CardSend ? "send" : "do that"}: {answer.error.message}
        </small>
      )}
      {stack && (
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            className={ghostButton}
            disabled={busy || editing || stack.at === 0}
            onClick={() => stack.step(-1)}
          >
            <Icon name="chevronLeft" size={14} />
            Back
          </button>
          <span className="text-ui text-ink-2 tabular-nums">
            {stack.at + 1} of {stack.of}
          </span>
          <button
            type="button"
            className={ghostButton}
            disabled={busy || editing || stack.at === stack.of - 1}
            onClick={() => stack.step(1)}
          >
            Next
            <Icon name="chevronRight" size={14} />
          </button>
          <span className="flex-1" />
          <button
            type="button"
            className={ghostButton}
            disabled={busy || editing}
            onClick={() => stack.all(true)}
          >
            Approve all
          </button>
          <button
            type="button"
            className={ghostButton}
            disabled={busy || editing}
            onClick={() => stack.all(false)}
          >
            Discard all
          </button>
        </div>
      )}
      {pending || asked ? (
        <div className="flex items-center gap-2">
          <Button
            busy={asked}
            disabled={busy || edit?.trim() === ""}
            onClick={() => answer.mutate({ accept: true, text: edit })}
          >
            {wait || (job?.job ? "Send" : accept[card.kind as keyof typeof accept])}
          </Button>
          {editing ? (
            <button
              type="button"
              className={secondaryButton}
              disabled={busy || asked}
              onClick={() => setEdit(undefined)}
            >
              Cancel
            </button>
          ) : (
            <>
              {card.kind !== CardFollowup && !job && !r?.remove && (
                <button
                  type="button"
                  className={secondaryButton}
                  disabled={busy || asked}
                  onClick={() => setEdit(card.text)}
                >
                  {r || sk ? "Edit first" : "Edit"}
                </button>
              )}
              <button
                type="button"
                className={secondaryButton}
                disabled={busy || asked}
                onClick={() => answer.mutate({ accept: false })}
              >
                Discard
              </button>
            </>
          )}
        </div>
      ) : null}
    </article>
  );
}

// The memory changes still waiting for the owner's answer stack as one card.
const stacked = (c: CardData) => c.kind === CardMemory && c.state === CardPending;

// Stacked shows one of the pending memory changes and steps through the rest.
function Stacked({
  bot,
  pending,
  all,
  held,
  onSettings,
}: {
  bot: Bot;
  pending: CardData[];
  all: (accept: boolean) => void;
  held: boolean;
  onSettings: (page: string) => void;
}) {
  const [at, setAt] = useState(0);
  const now = Math.min(at, pending.length - 1);
  return (
    <Card
      key={pending[now].id}
      bot={bot}
      card={pending[now]}
      held={held}
      onSettings={onSettings}
      stack={{ at: now, of: pending.length, step: (by) => setAt(now + by), all }}
    />
  );
}

// Cards are the cards in order: each its own card or outcome line, except that two or more pending
// memory changes after the same message stack as one where the first of them is. live says a card
// arrived after the chat loaded. Approve all and Discard all answer a stack's changes one after
// another, in order, each waiting for the one before. Their state lives here, one per stack by its
// message, not in the stack: the stack goes once one change is left, while that change's answer is
// still on its way.
export function Cards({
  bot,
  cards,
  live,
  onSettings,
}: {
  bot: Bot;
  cards: CardData[];
  live: (id: number) => boolean;
  onSettings: (page: string) => void;
}) {
  const [alls, setAlls] = useState<Record<string, { ids: number[]; busy: boolean; error: string }>>(
    {},
  );
  async function answerAll(after: string, ids: number[], accept: boolean) {
    const set = (busy: boolean, error = "") =>
      setAlls((a) => ({ ...a, [after]: { ids, busy, error } }));
    set(true);
    try {
      for (const id of ids) await answerCard(bot.id, id, { accept });
      set(false);
    } catch (err) {
      set(false, said(err));
    }
  }
  const allOf = (c: CardData) => {
    const all = alls[c.after];
    return all?.ids.includes(c.id) ? all : undefined;
  };
  const failed = (c: CardData) => {
    const error = allOf(c)?.error;
    return (
      error && (
        <small role="alert" className="text-ui text-del">
          Couldn't do that: {error}
        </small>
      )
    );
  };
  return cards.map((c) => {
    const pending = stacked(c) ? cards.filter((k) => stacked(k) && k.after === c.after) : [];
    if (pending.length < 2)
      return (
        <Live key={c.id} on={live(c.id)}>
          <Card bot={bot} card={c} held={allOf(c)?.busy} onSettings={onSettings} />
          {stacked(c) && failed(c)}
        </Live>
      );
    return (
      c === pending[0] && (
        <Live key={`stack ${c.after}`} on={pending.some((p) => live(p.id))}>
          <Stacked
            bot={bot}
            pending={pending}
            onSettings={onSettings}
            all={(accept) =>
              answerAll(
                c.after,
                pending.map((p) => p.id),
                accept,
              )
            }
            held={pending.some((p) => allOf(p)?.busy)}
          />
          {pending.map((p) => failed(p)).find(Boolean)}
        </Live>
      )
    );
  });
}
