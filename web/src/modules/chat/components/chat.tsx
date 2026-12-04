import { Fragment } from "react";
import { FromOwner, StatusFailed } from "@/api.gen";
import { Wave } from "@/components/wave";
import { Card } from "@/modules/chat/components/card";
import { Composer } from "@/modules/chat/components/composer";
import { useChat } from "@/modules/chat/hooks/use-chat";

const time = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
const column = "mx-auto w-full max-w-230 px-10";
const bubble =
  "whitespace-pre-wrap rounded-[20px] px-[18px] text-[15px] leading-[1.6] [overflow-wrap:anywhere]";
const botBubble = `${bubble} max-w-155 self-start bg-composer py-3`;
// A new bot's setup offers these under its greeting; setup.md asks what fits each.
const categories = ["Writing", "Engineering", "Catch-up", "Planning", "Something else"];

export function Chat({
  botId,
  botName,
  colour,
  setup,
}: {
  botId: number;
  botName: string;
  colour: string;
  setup: boolean;
}) {
  const { messages, notices, cards, running } = useChat(botId);
  const chips =
    setup && messages.length > 0 && !messages.some((m) => m.from === FromOwner) ? categories : [];
  return (
    <>
      <div
        role="log"
        aria-label="Messages"
        className="flex min-h-0 flex-1 flex-col overflow-y-auto"
      >
        <div className={`${column} mt-auto flex flex-col gap-3 pt-2 pb-4`}>
          {messages.map((m) => (
            <Fragment key={m.id}>
              {m.from === FromOwner ? (
                <div
                  data-from={m.from}
                  className="flex max-w-130 flex-col items-end gap-1 self-end"
                >
                  <p className={`${bubble} bg-accent py-2.5 text-accent-ink`}>{m.text}</p>
                  {m.status === StatusFailed && (
                    <small className="px-2 text-xs text-danger">{m.error}</small>
                  )}
                  {m.retryAt && (
                    <small className="px-2 text-xs text-muted">
                      Waiting to try again at {time.format(m.retryAt)}.
                    </small>
                  )}
                </div>
              ) : (
                <p data-from={m.from} className={botBubble}>
                  {m.text}
                </p>
              )}
              {notices
                .filter((n) => n.after === m.id)
                .map((n) => (
                  <small key={n.id} data-notice className="px-2.5 text-xs text-muted">
                    ✎ {n.file}
                  </small>
                ))}
              {cards
                .filter((c) => c.after === m.id)
                .map((c) => (
                  <Card key={c.id} botId={botId} botName={botName} card={c} />
                ))}
            </Fragment>
          ))}
          {cards
            .filter((c) => !messages.some((m) => m.id === c.after))
            .map((c) => (
              <Card key={c.id} botId={botId} botName={botName} card={c} />
            ))}
          {running && (
            <div data-from="bot" className="flex flex-col gap-3">
              <p className="flex items-center gap-3 pt-1.5 pl-2.5 text-[15px]">
                <Wave colour={colour} />
                <span className="tide">{running.status}</span>
              </p>
            </div>
          )}
        </div>
      </div>
      <div className={`${column} flex-none pb-5`}>
        <Composer botId={botId} botName={botName} runId={running?.runId} chips={chips} />
      </div>
    </>
  );
}
