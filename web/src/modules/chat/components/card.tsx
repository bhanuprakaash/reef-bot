import { useMutation } from "@tanstack/react-query";
import { type ReactNode, useRef, useState } from "react";
import {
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
} from "@/api.gen";
import { ghostButton, primaryButton, secondaryButton } from "@/components/button";
import { Crab } from "@/components/crab";
import { Icon, type IconName } from "@/components/icons";
import { SlackLogo } from "@/components/logos";
import { SkillChips } from "@/components/skill-chips";
import { TextArea } from "@/components/text-field";
import { answerCard, said, sendMessage } from "@/lib/api-client";
import { Live } from "@/modules/chat/components/live";
import { kindLabel } from "@/utils/job";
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
type Tone = "ok" | "closed" | "look" | "bad";
const tones: Record<Tone, { icon: IconName; text: string }> = {
  ok: { icon: "check", text: "text-ok" },
  closed: { icon: "x", text: "text-muted" },
  look: { icon: "clock", text: "text-warn" },
  bad: { icon: "x", text: "text-del" },
};

// How an ended card ends: one line of words and the tone it is drawn in.
function outcome(card: CardData, zone: string): { tone: Tone; words: string } | undefined {
  const edited = card.final && card.final !== card.text;
  const at = card.ended ? clock(card.ended, zone) : "";
  switch (card.state) {
    case CardDone: {
      const ok = (words: string) => ({ tone: "ok" as const, words });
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
      if (job?.job) return ok(`Sent to ${kindLabel(job.kind)} ${job.job}`);
      if (job) return ok(`Started ${kindLabel(job.kind)} ${job.started ?? ""}`.trim());
      switch (card.kind) {
        case CardSend:
          return ok(
            edited ? `Edited and sent · ${at}` : `Sent to ${card.label || card.channel} · ${at}`,
          );
        case CardMemory:
          return ok(`${lead ? "Edited and saved to" : "Saved to"} ${card.file}`);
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
              ? "May have been saved — check me.md"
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
    <div className={`flex gap-2.5 px-3 py-2 ${first ? "" : "border-t border-tile"}`}>
      <span className="w-16 flex-none text-label">{label}</span>
      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</span>
    </div>
  );
}

const body = "px-3 py-2.5 leading-[1.55] whitespace-pre-wrap [overflow-wrap:anywhere]";

// What a routine or follow-up card sets.
function Proposal({ card, zone }: { card: CardData; zone: string }) {
  const r = card.routine;
  const f = card.followup;
  const name = r?.renameTo ? (
    <>
      <s className="text-hint">{r.name}</s> → {r.renameTo}
    </>
  ) : (
    r?.name
  );
  const schedule = r?.old && r.old.schedule !== r.schedule && (
    <>
      <s className="text-hint">{describeSchedule(r.old.schedule)}</s> →{" "}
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
            <span className="text-label">Instruction unchanged.</span>
          ) : (
            `“${shown}”`
          )}
        </Line>
      )}
      {(skills.length > 0 || removed.length > 0) && (
        <div className="border-t border-tile px-3 py-2">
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
  const line = "flex gap-2 px-3 py-px font-mono text-[12.5px]";
  return (
    <div className="flex flex-col border-t border-tile py-2">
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
          <div key={i} className={`${line} text-muted`}>
            <span aria-hidden="true"> </span>
            <span className="whitespace-pre-wrap">{text || " "}</span>
          </div>
        ),
      )}
    </div>
  );
}

// The head of a card: what it is, and where it stands.
function Head({ icon, title, stand }: { icon: ReactNode; title: ReactNode; stand: string }) {
  return (
    <div className="flex min-h-5.5 items-center gap-2 px-0.5">
      <span className="flex flex-none">{icon}</span>
      <span className="min-w-0 flex-1 text-sm">{title}</span>
      {stand && (
        <span className="flex h-5.5 flex-none items-center rounded-full border border-segment px-2.25 text-xs text-muted">
          {stand}
        </span>
      )}
    </div>
  );
}

// Stack is what a card on screen knows of the pending me.md changes stacked with it: which one it
// is, and how to step to another or answer them all.
type Stack = {
  at: number;
  of: number;
  step: (by: number) => void;
  all: (accept: boolean) => void;
};

function Card({
  botId,
  botName,
  zone,
  card,
  stack,
  held,
}: {
  botId: number;
  botName: string;
  zone: string;
  card: CardData;
  stack?: Stack;
  // held: an Approve all or Discard all is still answering this card.
  held?: boolean;
}) {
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
  const stand = wait || (editing ? "Editing" : pending ? "Needs your OK" : "");

  const icon = job ? (
    <span className="text-brand-claude">
      <Crab size={16} cut="var(--color-card)" />
    </span>
  ) : timer ? (
    <Icon name={card.followup ? "timer" : "clock"} className="text-(--bot)" />
  ) : sk ? (
    <Icon name="book" className="text-muted" />
  ) : card.kind === CardSend ? (
    <SlackLogo size={16} />
  ) : card.kind === CardMemory ? (
    <Icon name="file" className="text-muted" />
  ) : (
    <Icon name="user" className="text-muted" />
  );
  const title = job ? (
    job.job ? (
      `Follow-up to ${kindLabel(job.kind)} ${job.job}`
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
    <>
      {botName} wants to {card.old ? "change" : "add to"}{" "}
      <span className="font-mono">{card.file}</span>
    </>
  ) : (
    "Job and voice"
  );

  const editor = (
    <div className="border-t border-tile p-2">
      <TextArea
        aria-label="Card text"
        rows={4}
        className="rounded-lg border border-segment bg-field px-2.5 py-2 font-mono text-[12.5px] leading-5"
        value={edit}
        onChange={(e) => setEdit(e.target.value)}
      />
    </div>
  );

  if (ended) {
    return (
      <>
        <div
          data-card
          data-state={card.state}
          className={`flex min-h-9 max-w-full items-center gap-2 self-center px-0.5 text-[13px] ${endedAtMount ? "" : "motion-fade"} ${tones[ended.tone].text}`}
        >
          <Icon name={tones[ended.tone].icon} size={14} />
          <span className="min-w-0">{ended.words}</span>
          {card.state === CardStale && (
            <button
              type="button"
              disabled={redraft.isPending || redraft.isSuccess}
              onClick={() => redraft.mutate()}
              className="motion-state ml-auto flex-none text-[12.5px] text-ink underline underline-offset-3 hover:text-white disabled:opacity-50"
            >
              Redraft
            </button>
          )}
        </div>
        {redraft.error && (
          <small role="alert" className="self-center text-[12.5px] text-del">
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
      className="flex w-110 max-w-full flex-col gap-2.5 self-start rounded-2xl border border-composer-line bg-card p-3 text-sm"
    >
      <Head icon={icon} title={title} stand={stand} />
      <div className="rounded-lg bg-selected text-[13.5px]">
        {timer ? (
          <>
            <Proposal card={card} zone={zone} />
            {editing && editor}
          </>
        ) : sk ? (
          <>
            <Line label="When" first>
              {oldDescription(sk.old) && oldDescription(sk.old) !== sk.description && (
                <>
                  <s className="text-hint">{oldDescription(sk.old)}</s>{" "}
                </>
              )}
              {sk.description}
            </Line>
            {editing ? editor : <SkillText card={card} shown={shown} />}
          </>
        ) : card.kind === CardSend ? (
          <>
            <Line label="To" first>
              {card.label ? (
                <>
                  {card.label} · <span className="font-mono">{card.channel}</span>
                </>
              ) : (
                <span className="font-mono">{card.channel}</span>
              )}
              {card.replyTo && " in a thread"}
            </Line>
            {editing ? editor : <p className={`${body} border-t border-tile`}>{shown}</p>}
          </>
        ) : (
          <>
            {job?.repo && (
              <Line label="Repo" first>
                {job.repo} · <span className="font-mono">{job.path}</span>
              </Line>
            )}
            {editing ? (
              editor
            ) : card.kind === CardPersona ? (
              <p className={body}>
                <Added text={shown} old={card.old ?? ""} />
              </p>
            ) : (
              <p className={`${body} ${job?.repo ? "border-t border-tile" : ""}`}>{shown}</p>
            )}
            {card.kind === CardMemory && card.old && (
              <p className="border-t border-tile px-3 py-2 text-[12.5px] text-label">
                Replaces: <s className="text-hint">{card.old}</s>
              </p>
            )}
          </>
        )}
      </div>
      {answer.isError && (
        <small role="alert" className="text-[12.5px] text-del">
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
            <Icon name="chevronLeft" size={15} />
            Back
          </button>
          <span className="text-[13px] text-muted">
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
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            className={primaryButton}
            disabled={busy || asked || edit?.trim() === ""}
            onClick={() => answer.mutate({ accept: true, text: edit })}
          >
            {wait || (job?.job ? "Send" : accept[card.kind as keyof typeof accept])}
          </button>
          {!asked &&
            (editing ? (
              <button
                type="button"
                className={secondaryButton}
                disabled={busy}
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
                    disabled={busy}
                    onClick={() => setEdit(card.text)}
                  >
                    {r || sk ? "Edit first" : "Edit"}
                  </button>
                )}
                <button
                  type="button"
                  className={secondaryButton}
                  disabled={busy}
                  onClick={() => answer.mutate({ accept: false })}
                >
                  Discard
                </button>
              </>
            ))}
        </div>
      ) : null}
    </article>
  );
}

// The me.md changes still waiting for the owner's answer stack as one card.
const stacked = (c: CardData) => c.kind === CardMemory && c.state === CardPending;

// Stacked shows one of the pending me.md changes and steps through the rest.
function Stacked({
  botId,
  botName,
  zone,
  pending,
  all,
  held,
}: {
  botId: number;
  botName: string;
  zone: string;
  pending: CardData[];
  all: (accept: boolean) => void;
  held: boolean;
}) {
  const [at, setAt] = useState(0);
  const now = Math.min(at, pending.length - 1);
  return (
    <Card
      key={pending[now].id}
      botId={botId}
      botName={botName}
      zone={zone}
      card={pending[now]}
      held={held}
      stack={{ at: now, of: pending.length, step: (by) => setAt(now + by), all }}
    />
  );
}

// Cards are the cards in order: each its own card or outcome line, except that two or more pending
// me.md changes after the same message stack as one where the first of them is. live says a card
// arrived after the chat loaded. Approve all and Discard all answer a stack's changes one after
// another, in order, each waiting for the one before. Their state lives here, one per stack by its
// message, not in the stack: the stack goes once one change is left, while that change's answer is
// still on its way.
export function Cards({
  botId,
  botName,
  zone,
  cards,
  live,
}: {
  botId: number;
  botName: string;
  zone: string;
  cards: CardData[];
  live: (id: number) => boolean;
}) {
  const [alls, setAlls] = useState<Record<string, { ids: number[]; busy: boolean; error: string }>>(
    {},
  );
  async function answerAll(after: string, ids: number[], accept: boolean) {
    const set = (busy: boolean, error = "") =>
      setAlls((a) => ({ ...a, [after]: { ids, busy, error } }));
    set(true);
    try {
      for (const id of ids) await answerCard(botId, id, { accept });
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
        <small role="alert" className="text-[12.5px] text-del">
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
          <Card botId={botId} botName={botName} zone={zone} card={c} held={allOf(c)?.busy} />
          {stacked(c) && failed(c)}
        </Live>
      );
    return (
      c === pending[0] && (
        <Live key={`stack ${c.after}`} on={pending.some((p) => live(p.id))}>
          <Stacked
            botId={botId}
            botName={botName}
            zone={zone}
            pending={pending}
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
