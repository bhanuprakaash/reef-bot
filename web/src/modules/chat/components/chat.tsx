import { Fragment } from "react";
import { FromOwner, type Snapshot, StatusFailed } from "@/api.gen";
import { Wave } from "@/components/wave";
import { Brief } from "@/modules/chat/components/brief";
import { botBubble, bubble } from "@/modules/chat/components/bubble";
import { Card } from "@/modules/chat/components/card";
import { Composer } from "@/modules/chat/components/composer";
import { JobReply } from "@/modules/chat/components/job-reply";
import { SetupQuestion } from "@/modules/chat/components/setup-question";
import { useSetupQuestions } from "@/modules/chat/hooks/use-setup-questions";

const time = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
const column = "mx-auto w-full max-w-230 px-10";
// A new bot's setup offers these under its greeting; setup.md asks what fits each.
const categories = ["Writing", "Engineering", "Catch-up", "Planning", "Something else"];

export function Chat({
  chat: { messages, notices, questions, cards, running },
  botId,
  botName,
  zone,
  colour,
  setup,
  onBrief,
  onJob,
  onSkill,
}: {
  chat: Snapshot;
  botId: number;
  botName: string;
  zone: string;
  colour: string;
  setup: boolean;
  onBrief: (timer: number) => void;
  onJob: (job: string) => void;
  onSkill: (name: string) => void;
}) {
  // The notices and cards that follow the messages whose ids match; those of a message that is no
  // longer in the window go at the end.
  const following = (match: (id: string) => boolean) => (
    <>
      {notices
        .filter((n) => match(n.after))
        .map((n) =>
          n.file.startsWith("skill ") ? (
            <button
              key={n.id}
              type="button"
              data-notice
              className="self-start px-2.5 text-xs text-muted hover:text-ink"
              onClick={() => onSkill(n.file.slice("skill ".length))}
            >
              ✎ {n.file}
            </button>
          ) : (
            <small key={n.id} data-notice className="px-2.5 text-xs text-muted">
              ✎ {n.file}
            </small>
          ),
        )}
      {cards
        .filter((c) => match(c.after))
        .map((c) => (
          <Card key={c.id} botId={botId} botName={botName} zone={zone} card={c} />
        ))}
    </>
  );
  const asked = useSetupQuestions(questions, messages);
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
                  <p className={`${bubble} bg-accent text-accent-ink`}>{m.text}</p>
                  {m.status === StatusFailed && (
                    <small className="px-2 text-xs text-danger">{m.error}</small>
                  )}
                  {m.retryAt && (
                    <small className="px-2 text-xs text-muted">
                      Waiting to try again at {time.format(m.retryAt)}.
                    </small>
                  )}
                </div>
              ) : m.brief ? (
                <Brief brief={m.brief} text={m.text} zone={zone} colour={colour} onOpen={onBrief} />
              ) : m.jobs?.length ? (
                <JobReply jobs={m.jobs} text={m.text} onOpen={onJob} />
              ) : m.text === "" && questions.some((q) => q.after === m.id) ? null : (
                <p data-from={m.from} className={botBubble}>
                  {m.text}
                </p>
              )}
              {asked.states
                .filter((s) => s.question.after === m.id)
                .map((s) => (
                  <SetupQuestion
                    key={s.question.id}
                    botId={botId}
                    colour={colour}
                    state={s}
                    onReopen={asked.reopen}
                    onAnswered={asked.answered}
                  />
                ))}
              {following((id) => id === m.id)}
            </Fragment>
          ))}
          {following((id) => !messages.some((m) => m.id === id))}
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
        <Composer
          botId={botId}
          botName={botName}
          runId={running?.runId}
          chips={chips}
          asking={asked.asking}
        />
      </div>
    </>
  );
}
