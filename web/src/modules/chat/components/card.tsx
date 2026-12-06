import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import {
  CardAnswered,
  type Card as CardData,
  CardDiscarded,
  CardDone,
  CardFailed,
  CardFollowup,
  CardMemory,
  CardPending,
  CardPersona,
  CardReplaced,
  CardSend,
  CardSkill,
  CardStale,
  CardUnsure,
} from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { SkillChips } from "@/components/skill-chips";
import { TextArea } from "@/components/text-field";
import { answerCard } from "@/lib/api-client";
import { type DiffLine, diffLines } from "@/utils/line-diff";
import { describeSchedule } from "@/utils/schedule";
import { when } from "@/utils/time";

// What each kind's primary pill says, and how its card ends when it is done.
const accept = {
  send: "Send",
  memory: "Approve",
  persona: "Set",
  routine: "Set it",
  followup: "Set",
  skill: "Save it",
};
const done = { send: "sent", memory: "saved", persona: "saved", skill: "saved" };

function outcome(card: CardData, zone: string): string {
  const edited = card.final && card.final !== card.text;
  switch (card.state) {
    case CardAnswered:
      return card.kind === CardSend ? "Sending…" : "Saving…";
    case CardDone: {
      if (card.routine) {
        const r = card.routine;
        return r.remove
          ? `Routine removed: ${r.name}`
          : `Routine set: ${r.renameTo ?? r.name}, ${describeSchedule(r.schedule).toLowerCase()}${r.paused ? ", paused" : ""}`;
      }
      if (card.followup) {
        return `Follow-up set: ${card.followup.name}, ${when(card.followup.at, zone)}`;
      }
      const verb = done[card.kind as keyof typeof done];
      return edited ? `Edited and ${verb}` : verb[0].toUpperCase() + verb.slice(1);
    }
    case CardDiscarded:
      return "Discarded";
    case CardReplaced:
      return "Replaced";
    case CardStale:
      return "Stale — redraft?";
    case CardUnsure:
      return card.kind === CardSend
        ? "May have been sent — check Slack"
        : card.kind === CardMemory
          ? "May have been saved — check me.md"
          : card.kind === CardPersona
            ? "May have been set — check the persona"
            : card.kind === CardSkill
              ? "May have been saved — check the skill"
              : "May have been set — check Work";
    case CardFailed:
      return `Not done — ${card.result}`;
    default:
      return "";
  }
}

function target(card: CardData, botName: string) {
  switch (card.kind) {
    case CardSend:
      return (
        <>
          {botName} wants to send a message to {card.label && `${card.label} (`}
          <code>{card.channel}</code>
          {card.label && ")"}
          {card.replyTo && " in a thread"}
        </>
      );
    case CardMemory:
      return (
        <>
          {botName} wants to {card.old ? "change" : "add to"} <code>{card.file}</code>
        </>
      );
    default:
      return <>{botName} wants to change its persona</>;
  }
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

// What a routine or follow-up card sets, under "Needs your OK".
function Proposal({ card, zone }: { card: CardData; zone: string }) {
  const r = card.routine;
  const f = card.followup;
  const title = r
    ? r.remove
      ? "Remove routine"
      : !r.old
        ? "New routine"
        : r.paused && !r.old.paused
          ? "Pause routine"
          : "Change routine"
    : "Follow-up";
  const name = r?.renameTo ? (
    <>
      <s>{r.name}</s> → {r.renameTo}
    </>
  ) : (
    (r?.name ?? f?.name)
  );
  const schedule = r?.old && r.old.schedule !== r.schedule && (
    <>
      <s className="text-label">{describeSchedule(r.old.schedule)}</s> →{" "}
    </>
  );
  return (
    <div className="flex flex-col gap-0.5">
      {card.state === CardPending && <span className="text-[13px] text-muted">Needs your OK</span>}
      <b className="text-base font-medium">
        {title} · {name}
      </b>
      {r && !r.remove && (
        <span>
          {schedule}
          {describeSchedule(r.schedule)}
          {r.paused ? " · paused" : !r.old && r.next ? ` · first run ${when(r.next, zone)}` : ""}
        </span>
      )}
      {f && <span>{when(f.at, zone)} · once</span>}
      <div className="pt-1.5">
        <SkillChips
          label="Follows"
          names={(!r?.remove && (r?.skills ?? f?.skills)) || []}
          removed={
            r?.old && !r.remove ? (r.old.skills ?? []).filter((n) => !r.skills?.includes(n)) : []
          }
        />
      </div>
    </div>
  );
}

// A skill card's whole text; in a change, the lines it drops and adds are marked.
function SkillText({ card, shown }: { card: CardData; shown: string }) {
  const old = card.skill?.old.replace(/^---\r?\n[\s\S]*?\r?\n---[ \t]*(\r?\n|$)/, "").trim();
  const lines: DiffLine[] = old
    ? diffLines(old, shown.trim())
    : shown.split("\n").map((text) => ({ text }));
  return (
    <div className="flex flex-col font-mono text-[12.5px] leading-[1.65] text-muted">
      {lines.map(({ text, mark }, i) =>
        mark === "del" ? (
          // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
          <del key={i} className="whitespace-pre-wrap text-label">
            {text}
          </del>
        ) : mark === "add" ? (
          <ins
            // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
            key={i}
            className="-mx-1 whitespace-pre-wrap rounded-sm bg-ok-bg px-1 text-ok no-underline"
          >
            {text}
          </ins>
        ) : (
          // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
          <span key={i} className="whitespace-pre-wrap">
            {text || " "}
          </span>
        ),
      )}
    </div>
  );
}

export function Card({
  botId,
  botName,
  zone,
  card,
}: {
  botId: number;
  botName: string;
  zone: string;
  card: CardData;
}) {
  // The owner's edit, while the text is open for editing.
  const [edit, setEdit] = useState<string>();
  const answer = useMutation({
    mutationFn: (req: { accept: boolean; text?: string }) => answerCard(botId, card.id, req),
  });
  const pending = card.state === CardPending;
  const timer = card.routine || card.followup;
  const shown = card.final || card.text;
  const busy = answer.isPending || answer.isSuccess;
  return (
    <div
      data-card
      data-state={card.state}
      className="flex max-w-155 flex-col gap-2.5 self-start rounded-2xl border border-composer-line bg-card p-4 text-sm"
    >
      {timer ? (
        <Proposal card={card} zone={zone} />
      ) : card.skill ? (
        <div className="flex flex-col gap-0.5">
          {pending && <span className="text-[13px] text-muted">Needs your OK</span>}
          <b className="text-base font-medium">
            {card.skill.old ? "Change skill" : "New skill"} · {card.skill.name}
          </b>
          {oldDescription(card.skill.old) &&
            oldDescription(card.skill.old) !== card.skill.description && (
              <s className="text-label">{oldDescription(card.skill.old)}</s>
            )}
          <span className="text-muted">{card.skill.description}</span>
        </div>
      ) : (
        <p className="text-muted [&_code]:rounded-md [&_code]:bg-box [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[12.5px] [&_code]:text-ink">
          {target(card, botName)}
        </p>
      )}
      {card.kind === CardMemory && card.old && (
        <p className="text-xs text-muted">Replaces: {card.old}</p>
      )}
      {card.routine?.remove ? null : edit === undefined || !pending ? (
        card.skill ? (
          <SkillText card={card} shown={shown} />
        ) : (
          <p
            className={`whitespace-pre-wrap [overflow-wrap:anywhere] ${timer ? "text-muted" : "font-mono text-[12.5px] leading-5"}`}
          >
            {card.routine?.old?.prompt === shown
              ? "Instruction unchanged."
              : timer
                ? `“${shown}”`
                : shown}
          </p>
        )
      ) : (
        <TextArea
          aria-label="Card text"
          rows={4}
          className="font-mono text-[12.5px] leading-5"
          value={edit}
          onChange={(e) => setEdit(e.target.value)}
        />
      )}
      {pending ? (
        <div className="flex items-center gap-2">
          <button
            type="button"
            className={primaryButton}
            disabled={busy || edit?.trim() === ""}
            onClick={() => answer.mutate({ accept: true, text: edit })}
          >
            {accept[card.kind as keyof typeof accept]}
          </button>
          {edit === undefined && card.kind !== CardFollowup && !card.routine?.remove && (
            <button
              type="button"
              className={secondaryButton}
              disabled={busy}
              onClick={() => setEdit(card.text)}
            >
              {card.routine || card.skill ? "Edit first" : "Edit"}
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
        </div>
      ) : (
        <small className={`text-xs ${card.state === CardFailed ? "text-danger" : "text-muted"}`}>
          {outcome(card, zone)}
        </small>
      )}
      {answer.isError && (
        <small role="alert" className="text-xs text-danger">
          {answer.error.message}
        </small>
      )}
    </div>
  );
}
