import { type CSSProperties, Fragment } from "react";
import { FromOwner, type Message, type Snapshot, StatusFailed } from "@/api.gen";
import { Wave } from "@/components/wave";
import { Brief } from "@/modules/chat/components/brief";
import { botBubble, ownerBubble } from "@/modules/chat/components/bubble";
import { Card } from "@/modules/chat/components/card";
import { Composer } from "@/modules/chat/components/composer";
import { JobReply } from "@/modules/chat/components/job-reply";
import { SetupQuestion } from "@/modules/chat/components/setup-question";
import { useSetupQuestions } from "@/modules/chat/hooks/use-setup-questions";

const time = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
const column = "mx-auto w-full max-w-190 px-7";
const notice = "motion-state flex h-6 items-center self-center rounded-lg px-2 text-xs text-label";
// A new bot's setup offers these under its greeting; setup.md asks what fits each.
const categories = ["Writing", "Engineering", "Catch-up", "Planning", "Something else"];

// What an owner's message that did not go says under its bubble: why, and when it is tried again.
function Unsent({ m }: { m: Message }) {
  const failed = m.status === StatusFailed ? m.error : m.retryAt && m.error;
  const wait = m.retryAt && `waiting to try again at ${time.format(m.retryAt)}`;
  const line = [failed && `Not sent: ${failed}`, wait].filter(Boolean).join(" · ");
  if (!line) return null;
  return (
    <small className={`px-0.5 text-xs ${failed ? "text-del" : "text-label"}`}>
      {line[0].toUpperCase() + line.slice(1)}
    </small>
  );
}

export function Chat({
  chat: { messages, notices, questions, cards, running },
  botId,
  botName,
  zone,
  colour,
  setup,
  paused,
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
  paused: boolean;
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
              className={`${notice} hover:bg-tilebg hover:text-ink`}
              onClick={() => onSkill(n.file.slice("skill ".length))}
            >
              ✎ {n.file}
            </button>
          ) : (
            <small key={n.id} data-notice className={notice}>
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
        <div
          style={{ "--bot": colour } as CSSProperties}
          className={`${column} mt-auto flex flex-col gap-1.5 pt-2 pb-4`}
        >
          {messages.map((m) => (
            <Fragment key={m.id}>
              {m.from === FromOwner ? (
                <div
                  data-from={m.from}
                  className="mt-3.5 flex max-w-[70%] flex-col items-end gap-1 self-end"
                >
                  <p className={ownerBubble}>{m.text}</p>
                  <Unsent m={m} />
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
            <div data-from="bot" className="self-start pt-2 pl-0.5">
              <div role="status" className="flex items-center gap-2.25 text-[13.5px]">
                <Wave colour={colour} />
                <span className="tide">{running.status}</span>
              </div>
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
          paused={paused}
        />
      </div>
    </>
  );
}
