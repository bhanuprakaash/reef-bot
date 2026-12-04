import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import {
  CardAnswered,
  type Card as CardData,
  CardDiscarded,
  CardDone,
  CardFailed,
  CardMemory,
  CardPending,
  CardReplaced,
  CardSend,
  CardStale,
  CardUnsure,
} from "@/api.gen";
import { outlineButton, solidButton } from "@/components/settings-ui";
import { TextArea } from "@/components/text-field";
import { answerCard } from "@/lib/api-client";

// What each kind's primary pill says, and how its card ends when it is done.
const accept = { send: "Send", memory: "Approve", persona: "Set" };
const done = { send: "sent", memory: "approved", persona: "set" };

function outcome(card: CardData): string {
  const edited = card.final && card.final !== card.text;
  switch (card.state) {
    case CardAnswered:
      return card.kind === CardSend ? "Sending…" : "Saving…";
    case CardDone: {
      const verb = done[card.kind as keyof typeof done];
      return edited ? `Edited and ${verb}` : verb[0].toUpperCase() + verb.slice(1);
    }
    case CardDiscarded:
      return "Discarded";
    case CardReplaced:
      return "Replaced by a newer card";
    case CardStale:
      return card.kind === CardSend
        ? "Stale: its draft changed; nothing sent"
        : card.kind === CardMemory
          ? "Stale: me.md changed; nothing written"
          : "Stale: the persona changed; nothing set";
    case CardUnsure:
      return "May have been sent — check Slack";
    case CardFailed:
      return `Didn't ${card.kind === CardSend ? "send" : "save"}: ${card.result}`;
    default:
      return "";
  }
}

function target(card: CardData, botName: string) {
  switch (card.kind) {
    case CardSend:
      return (
        <>
          {botName} wants to send a message to <code>{card.channel}</code>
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

export function Card({ botId, botName, card }: { botId: number; botName: string; card: CardData }) {
  // The owner's edit, while the text is open for editing.
  const [edit, setEdit] = useState<string>();
  const answer = useMutation({
    mutationFn: (req: { accept: boolean; text?: string }) => answerCard(botId, card.id, req),
  });
  const pending = card.state === CardPending;
  const busy = answer.isPending || answer.isSuccess;
  return (
    <div
      data-card
      data-state={card.state}
      className="flex max-w-155 flex-col gap-2.5 self-start rounded-[20px] border border-composer-line bg-card p-4 text-sm"
    >
      <p className="text-muted [&_code]:rounded-md [&_code]:bg-box [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[12.5px] [&_code]:text-ink">
        {target(card, botName)}
      </p>
      {card.kind === CardMemory && card.old && (
        <p className="text-xs text-muted">Replaces: {card.old}</p>
      )}
      {edit === undefined || !pending ? (
        <p className="whitespace-pre-wrap font-mono text-[12.5px] leading-5 [overflow-wrap:anywhere]">
          {card.final || card.text}
        </p>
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
            className={solidButton}
            disabled={busy || edit?.trim() === ""}
            onClick={() => answer.mutate({ accept: true, text: edit })}
          >
            {accept[card.kind as keyof typeof accept]}
          </button>
          {edit === undefined && (
            <button
              type="button"
              className={outlineButton}
              disabled={busy}
              onClick={() => setEdit(card.text)}
            >
              Edit
            </button>
          )}
          <button
            type="button"
            className={outlineButton}
            disabled={busy}
            onClick={() => answer.mutate({ accept: false })}
          >
            Discard
          </button>
        </div>
      ) : (
        <small className={`text-xs ${card.state === CardFailed ? "text-danger" : "text-muted"}`}>
          {outcome(card)}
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
