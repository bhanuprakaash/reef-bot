import {
  type CSSProperties,
  Fragment,
  memo,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Link } from "react-router";
import {
  type Bot,
  type Card,
  CardAnswered,
  CardPending,
  FromOwner,
  type MemoryFile,
  type Message,
  type Notice,
  StatusFailed,
  TimerRoutine,
} from "@/api.gen";
import { pressButton } from "@/components/button";
import { ErrorFallback } from "@/components/error-fallback";
import { Icon, type IconName } from "@/components/icons";
import { Block, Placeholder } from "@/components/placeholder";
import { Wave } from "@/components/wave";
import { lostConnection } from "@/lib/api-client";
import { Brief } from "@/modules/chat/components/brief";
import { botBubble, ownerBubble } from "@/modules/chat/components/bubble";
import { Cards } from "@/modules/chat/components/card";
import { Composer } from "@/modules/chat/components/composer";
import { JobReply } from "@/modules/chat/components/job-reply";
import { Live } from "@/modules/chat/components/live";
import { BotText } from "@/modules/chat/components/markdown";
import { FirstQuestion, SetupQuestion } from "@/modules/chat/components/setup-question";
import { type ChatState, itemKey, keys } from "@/modules/chat/hooks/use-chat";
import { useSetupQuestions } from "@/modules/chat/hooks/use-setup-questions";
import { artifactPath, fromChat, shownName } from "@/utils/artifact";

const time = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
const column = "mx-auto w-full max-w-190 px-7";
const nearBottom = 80;
const nearTop = 80;
const boxOf = (el: HTMLElement) => `${el.offsetWidth}x${el.offsetHeight}`;
const endOf = (el: HTMLElement) => el.scrollHeight - el.clientHeight;
const notice =
  "motion-state flex h-6 items-center gap-1.5 self-center rounded-lg px-2 text-meta text-ink-3";

// noticeOf is what a notice says, its icon, and what a click opens: a skill's dialog, the profile
// for the persona, the file for a memory file, the page of an artifact; a progress item, a
// cancelled follow-up, a closed item and a routine's skill that is gone open nothing.
function noticeOf(
  n: Notice,
  bot: string,
  files: MemoryFile[],
): { words: string; icon: IconName; open?: "skill" | "persona" | "file" | "artifact" } {
  if (n.tool === "skill_gone") return { words: n.file, icon: "book" };
  // Before the file prefixes: the file here is a closed item's line or a follow-up's name, which is any text.
  if (n.tool === "resolve_item") return { words: `Closed: ${n.file}`, icon: "check" };
  if (n.tool === "cancel_followup")
    return { words: `Cancelled follow-up: ${n.file}`, icon: "timer" };
  if (n.file.startsWith("skill "))
    return { words: `Saved skill ${n.file.slice(6)}`, icon: "book", open: "skill" };
  if (n.file === "persona")
    return { words: `Set ${bot}'s job and voice`, icon: "user", open: "persona" };
  if (n.file.startsWith("progress/")) {
    const about = files.find((f) => f.name === n.file)?.about || n.file.slice("progress/".length);
    return {
      words: `${n.tool === "drop_progress" ? "Removed" : "Saved"} progress: ${about}`,
      icon: "file",
    };
  }
  if (n.file.startsWith("artifacts/")) {
    const file = n.file.slice("artifacts/".length);
    const name = shownName(file);
    return {
      words:
        n.tool === "not_committed"
          ? `Couldn't save ${name} to History`
          : `${n.tool === "Edit" ? "Updated" : "Added"} ${name}`,
      icon: name === file ? "file" : "chart",
      open: "artifact",
    };
  }
  return { words: `Updated ${n.file}`, icon: "file", open: "file" };
}

// Notices of one message that say the same, with nothing between them, are one line with a count.
function grouped(list: Notice[], bot: string, files: MemoryFile[]) {
  const groups: { n: Notice; said: ReturnType<typeof noticeOf>; count: number }[] = [];
  for (const n of list) {
    const said = noticeOf(n, bot, files);
    const last = groups.at(-1);
    if (last && last.n.after === n.after && last.said.words === said.words) last.count++;
    else groups.push({ n, said, count: 1 });
  }
  return groups;
}

// What an owner's message that did not go says under its bubble: why, and what it waits for.
function Unsent({ m }: { m: Message }) {
  const failed = m.status === StatusFailed ? m.error : m.retryAt && m.error;
  const wait = m.queued
    ? "waiting for a free engine"
    : m.retryAt && `waiting to try again at ${time.format(m.retryAt)}`;
  const line = [failed && `Not sent: ${failed}`, wait].filter(Boolean).join(" · ");
  if (!line) return null;
  return (
    <small className={`px-0.5 ${failed ? "text-ui text-del" : "text-meta text-ink-3"}`}>
      {line[0].toUpperCase() + line.slice(1)}
    </small>
  );
}

// MessageItem is one message. A snapshot keeps the object of a message that didn't change
// (use-chat), so a status snapshot renders no message again.
const MessageItem = memo(function MessageItem({
  m,
  live,
  hasQuestion,
  zone,
  colour,
  onBrief,
  onJob,
}: {
  m: Message;
  live: boolean;
  hasQuestion: boolean;
  zone: string;
  colour: string;
  onBrief?: (timer: number) => void;
  onJob: (job: string) => void;
}) {
  const brief = m.brief;
  return (
    <Live on={live}>
      {m.from === FromOwner ? (
        <div data-from={m.from} className="mt-3 flex max-w-[70%] flex-col items-end gap-1 self-end">
          <p className={ownerBubble}>{m.text}</p>
          <Unsent m={m} />
        </div>
      ) : brief ? (
        <Brief
          brief={brief}
          text={m.text}
          zone={zone}
          colour={colour}
          onOpen={onBrief && (() => onBrief(brief.timer))}
        />
      ) : m.jobs?.length ? (
        <JobReply jobs={m.jobs} text={m.text} onOpen={onJob} />
      ) : m.text === "" && hasQuestion ? null : (
        <div data-from={m.from} className={botBubble}>
          <BotText text={m.text} />
        </div>
      )}
    </Live>
  );
});

export function Chat({
  chat: {
    messages,
    notices,
    questions,
    cards,
    running,
    loaded,
    files,
    timers,
    more,
    old,
    older,
    loadingOlder,
    olderError,
    lost,
    reconnect,
  },
  bot,
  colour,
  paused,
  onBrief,
  onJob,
  onSkill,
  onFile,
  onPersona,
  onSettings,
}: {
  chat: ChatState;
  bot: Bot;
  colour: string;
  paused: boolean;
  onBrief: (timer: number) => void;
  onJob: (job: string) => void;
  onSkill: (name: string) => void;
  onFile: (name: string) => void;
  onPersona: () => void;
  onSettings: (page: string) => void;
}) {
  const { id: botId, name: botName, timezone: zone } = bot;
  const setup = bot.persona.trim() === "";
  const seen = useRef<Set<string>>(undefined);
  if (loaded && !seen.current) {
    seen.current = new Set(keys({ messages, notices, questions, cards }));
  }
  const live = (kind: string, id: string | number) => {
    const key = itemKey(kind, id);
    return seen.current !== undefined && !seen.current.has(key) && !old.has(key);
  };
  const noticesOf = (match: (id: string) => boolean) => (
    <>
      {grouped(
        notices.filter((n) => match(n.after)),
        botName,
        files,
      ).map(({ n, said, count }) => {
        const words = count > 1 ? `${said.words} ×${count}` : said.words;
        return (
          <Live key={n.id} on={live("notice", n.id)}>
            {said.open === "artifact" ? (
              <Link
                data-notice
                to={artifactPath(botId, n.file.slice("artifacts/".length))}
                state={fromChat}
                className={`${notice} hover:bg-s2 hover:text-ink active:bg-s3`}
              >
                <Icon name={said.icon} size={13} />
                {words}
              </Link>
            ) : said.open ? (
              <button
                type="button"
                data-notice
                className={`${notice} hover:bg-s2 hover:text-ink active:bg-s3`}
                onClick={() =>
                  said.open === "skill"
                    ? onSkill(n.file.slice("skill ".length))
                    : said.open === "persona"
                      ? onPersona()
                      : onFile(n.file)
                }
              >
                <Icon name={said.icon} size={13} />
                {words}
              </button>
            ) : (
              <small data-notice className={notice}>
                <Icon name={said.icon} size={13} />
                {words}
              </small>
            )}
          </Live>
        );
      })}
    </>
  );
  const cardsOf = (list: Card[], key?: string) => (
    <Cards
      key={key}
      bot={bot}
      cards={list}
      live={(id) => live("card", id)}
      onSettings={onSettings}
    />
  );
  // A card is stored after the owner's message its run answered, and shows after that run's reply,
  // which introduces it. While the run works there is no reply yet, so it shows after the message. A
  // brief is no run's answer to a message.
  const cardsAfter = (i: number) => {
    const m = messages[i];
    const next = messages[i + 1];
    if (m.from === FromOwner && next && next.from !== FromOwner && !next.brief) return null;
    const before = messages[i - 1];
    const answered = m.from !== FromOwner && !m.brief && before?.from === FromOwner;
    const ids = answered ? [before.id, m.id] : [m.id];
    // Keyed by the message the card is stored after, so a card being edited when the reply lands stays.
    return ids.map((id) =>
      cardsOf(
        cards.filter((c) => c.after === id),
        `cards:${id}`,
      ),
    );
  };
  // Those of a message that is not loaded go at the end. An ended card that follows a message shows
  // once that message loads; one that follows no message ("") has only the end.
  const unplaced = (id: string) => !messages.some((m) => m.id === id);
  // A new bot nobody has written to, whose chat shows the first question.
  const fresh =
    setup &&
    !more &&
    messages.length > 0 &&
    questions.length === 0 &&
    !messages.some((m) => m.from === FromOwner);
  const log = useRef<HTMLDivElement>(null);
  const near = useRef(true);
  const atFresh = useRef(false);
  // box and end are the log's size and its scrollTop at the bottom, as last measured: see onScroll.
  const box = useRef("");
  const end = useRef(0);
  // away says the owner has scrolled up from the bottom, which shows the button that goes back.
  const [away, setAway] = useState(false);
  const lastOwner = useRef<string>(undefined);
  const lastFirst = useRef<string>(undefined);
  const anchor = useRef<{ node: Element; top: number }>(undefined);
  const owner = messages.findLast((m) => m.from === FromOwner)?.id;
  // The log goes to its bottom when it opens, when the owner sent, and when it was near the bottom
  // before the change: `near` holds that state, as scrolling and this effect last left it. Older
  // messages above keep the owner's place: the first message that was on screen, `anchor`, is put
  // back where it was.
  // biome-ignore lint/correctness/useExhaustiveDependencies: these are what changes the log's content
  useLayoutEffect(() => {
    const el = log.current;
    if (!el) return;
    const sent = owner !== lastOwner.current;
    lastOwner.current = owner;
    const first = messages[0]?.id;
    const held = anchor.current;
    const above = held !== undefined && first !== lastFirst.current;
    lastFirst.current = first;
    end.current = endOf(el);
    if (above) {
      el.scrollTop +=
        held.node.getBoundingClientRect().top - el.getBoundingClientRect().top - held.top;
      anchor.current = undefined;
      return;
    }
    // In a short window the first question opens at its top, as its end doesn't say what it asks; from
    // there the scroll is the owner's.
    const opened = fresh && !atFresh.current;
    atFresh.current = fresh;
    if (opened) el.scrollTop = 0;
    if (fresh || (!sent && !near.current)) return;
    el.scrollTop = el.scrollHeight;
    near.current = true;
  }, [messages, notices, cards, questions, running, owner]);
  // The side panel opening or a smaller window wraps the messages over more lines: a log that was at
  // its end stays there. gutter is the room its scrollbar keeps on each side, which the composer
  // leaves too. It is measured before the first paint, or the composer jumps on each bot switch.
  const [gutter, setGutter] = useState(0);
  useLayoutEffect(() => {
    const el = log.current;
    if (!el) return;
    const measure = () => {
      box.current = boxOf(el);
      end.current = endOf(el);
      setGutter((el.offsetWidth - el.clientWidth) / 2);
    };
    measure();
    const sized = new ResizeObserver(() => {
      measure();
      if (near.current && !atFresh.current) el.scrollTop = el.scrollHeight;
    });
    sized.observe(el);
    return () => sized.disconnect();
  }, []);
  const loadOlder = () =>
    older(() => {
      const el = log.current;
      const node = el?.querySelector("[data-from]");
      if (el && node) {
        const top = node.getBoundingClientRect().top - el.getBoundingClientRect().top;
        anchor.current = { node, top };
      }
    });
  // A log that does not fill its box has no scroll to reach the top with, so it loads on its own,
  // until it fills or an error stops it; then the error's Try again is the way to load.
  // biome-ignore lint/correctness/useExhaustiveDependencies: loadOlder is new each render
  useEffect(() => {
    const el = log.current;
    if (el && more && !loadingOlder && !olderError && el.scrollHeight <= el.clientHeight) {
      loadOlder();
    }
  }, [messages, more, loadingOlder, olderError]);
  const asked = useSetupQuestions(questions, messages);
  return (
    <>
      {loaded && lost && (
        <div className={`${column} flex flex-none flex-col pb-2`}>
          <ErrorFallback inline error={lostConnection} onRetry={reconnect} />
        </div>
      )}
      <div
        ref={log}
        role="log"
        aria-label="Messages"
        onScroll={(e) => {
          const el = e.currentTarget;
          // In a new size the messages are already rewrapped but the observer has not run: the owner
          // scrolled against the end as it was, or, in a larger box, the lower one of now.
          if (box.current === boxOf(el)) end.current = endOf(el);
          near.current = Math.min(end.current, endOf(el)) - el.scrollTop <= nearBottom;
          setAway(!near.current);
          if (more && el.scrollTop <= nearTop) loadOlder();
        }}
        // The gutter on both sides keeps the messages in place when a scrollbar comes or goes.
        className="flex min-h-0 flex-1 flex-col overflow-y-auto [overflow-anchor:none] [scrollbar-gutter:stable_both-edges]"
      >
        <div
          style={{ "--bot": colour } as CSSProperties}
          className={`${column} mt-auto flex flex-col gap-1.5 pt-2 pb-4`}
        >
          {!loaded && lost && <ErrorFallback error={lostConnection} onRetry={reconnect} />}
          {!loaded && !lost && (
            <Placeholder label="Loading messages" className="flex flex-col gap-3">
              <Block className="h-14 w-[62%] rounded-2xl" />
              <Block className="h-10 w-[32%] self-end rounded-2xl" />
              <Block className="h-10 w-[54%] rounded-2xl" />
              <Block className="h-19 w-[70%] rounded-2xl" />
            </Placeholder>
          )}
          {olderError && (
            <ErrorFallback
              inline
              what="Couldn't load older messages"
              error={olderError}
              onRetry={loadOlder}
            />
          )}
          {messages.flatMap((m, i) => [
            <Fragment key={m.id}>
              <MessageItem
                m={m}
                live={live("message", m.id)}
                hasQuestion={questions.some((q) => q.after === m.id)}
                zone={zone}
                colour={colour}
                onBrief={
                  timers.some((t) => t.id === m.brief?.timer && t.kind === TimerRoutine)
                    ? onBrief
                    : undefined
                }
                onJob={onJob}
              />
              {asked.states
                .filter((s) => s.question.after === m.id)
                .map((s) => (
                  <Live key={s.question.id} on={live("question", s.question.id)}>
                    <SetupQuestion
                      botId={botId}
                      colour={colour}
                      state={s}
                      busy={Boolean(running)}
                      onReopen={asked.reopen}
                      onClose={asked.close}
                      onAnswered={asked.answered}
                    />
                  </Live>
                ))}
              {noticesOf((id) => id === m.id)}
            </Fragment>,
            ...(cardsAfter(i) ?? []),
          ])}
          {fresh && <FirstQuestion key={botId} botId={botId} colour={colour} />}
          {noticesOf(unplaced)}
          {cardsOf(
            cards.filter(
              (c) =>
                unplaced(c.after) &&
                (c.after === "" || c.state === CardPending || c.state === CardAnswered),
            ),
          )}
          {running && (
            <div data-from="bot" className="self-start pt-2 pl-0.5">
              <div role="status" className="flex items-center gap-2 text-ui">
                <Wave />
                <span key={running.status} className="tide motion-fade">
                  {running.status}
                </span>
              </div>
            </div>
          )}
        </div>
      </div>
      <div style={{ paddingInline: gutter }} className="flex-none">
        <div className={`${column} relative pb-5`}>
          {away && (
            <button
              type="button"
              aria-label="Go to the newest message"
              onClick={() => {
                const el = log.current;
                if (el) el.scrollTop = el.scrollHeight;
              }}
              className={`${pressButton} absolute -top-10 left-1/2 -translate-x-1/2 border border-line-2`}
            >
              <Icon name="arrowDown" size={16} />
            </button>
          )}
          <Composer
            botId={botId}
            botName={botName}
            runId={running?.runId}
            question={asked.open}
            paused={paused}
          />
        </div>
      </div>
    </>
  );
}
