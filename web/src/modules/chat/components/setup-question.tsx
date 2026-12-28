import { type CSSProperties, useEffect, useRef, useState } from "react";
import { ghostButton, primaryButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { said, sendMessage } from "@/lib/api-client";
import type { SetupState } from "@/modules/chat/hooks/use-setup-questions";
import { clearHeldDraft, setHeldDraft, takeHeldDraft } from "@/utils/held-draft";

const skip = "Skip";

// Each was tried with the real model: it leads to the right job's card, or for the last to none.
const jobs = [
  "Brief me every morning on Slack and GitHub",
  "Watch a topic on the web for me",
  "Fix bugs and review pull requests",
  "Draft posts and messages for me",
  "Just chat, no setup",
];

// A setup question the bot asked with its ask tool. Open it lists numbered options; once
// answered it folds into one row with Change. While the bot works (busy) it takes no answer: the run
// may be asking the next question. The checks are the bot's colour (--bot); the
// options are the greys every control uses.
export function SetupQuestion({
  botId,
  colour,
  state: { question, answer, open, previous },
  busy,
  onReopen,
  onClose,
  onAnswered,
}: {
  botId: number;
  colour: string;
  state: SetupState;
  busy: boolean;
  onReopen: (id: number) => void;
  onClose: () => void;
  onAnswered: (id: number, message: string, text: string) => void;
}) {
  if (!open && answer === undefined) return null;
  return (
    <div
      data-setup-question={open ? "open" : "answered"}
      style={{ "--bot": colour } as CSSProperties}
      className="w-115 max-w-full self-start"
    >
      {open ? (
        <Open
          botId={botId}
          id={question.id}
          label={`Question ${question.n}`}
          question={question.question}
          options={question.options}
          initial={answer}
          busy={busy}
          onSame={onClose}
          onSent={(message, text) => onAnswered(question.id, message, text)}
          onBack={previous && (() => onReopen(previous.id))}
        />
      ) : (
        <div className="flex items-center gap-3 rounded-2xl border border-line-2 bg-s1 px-3.5 py-2.5">
          <span
            aria-hidden="true"
            className="flex size-6 flex-none items-center justify-center rounded-full bg-(--bot)/14 text-(--bot)"
          >
            <Icon name="check" size={13} />
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="text-meta text-ink-2">{question.question}</span>
            <span className="[overflow-wrap:anywhere]">{answer}</span>
          </span>
          <button
            type="button"
            disabled={busy}
            onClick={() => onReopen(question.id)}
            className="motion-state h-7 flex-none rounded-lg px-2 text-ui font-medium text-ink-2 not-disabled:hover:bg-s3 not-disabled:hover:text-ink disabled:text-ink-off"
          >
            Change
          </button>
        </div>
      )}
    </div>
  );
}

// A new bot's first question, which Reef asks itself with no model call. Its options are whole jobs,
// so most need no second question, and a click on one sends it: nothing is set before the job's card.
export function FirstQuestion({ botId, colour }: { botId: number; colour: string }) {
  // The question goes once the stream brings the message; until then it takes no second answer.
  const [sent, setSent] = useState(false);
  return (
    <div
      data-setup-question="first"
      style={{ "--bot": colour } as CSSProperties}
      className="w-115 max-w-full self-start"
    >
      <Open
        botId={botId}
        label="First question"
        question="What should I do for you?"
        options={jobs}
        busy={sent}
        onSent={() => setSent(true)}
      />
    </div>
  );
}

// In a short window the card's end, where a failed send's sentence shows, can be out of view.
const inView = (el: HTMLElement | null) => el?.scrollIntoView({ block: "nearest" });

function Open({
  botId,
  id,
  label,
  question,
  options,
  initial,
  busy,
  onSame,
  onSent,
  onBack,
}: {
  botId: number;
  id?: number; // none on a new bot's first question
  label: string;
  question: string;
  options: string[];
  initial?: string; // the answer it has, when it was reopened
  busy: boolean;
  onSame?: () => void;
  onSent: (message: string, text: string) => void;
  onBack?: () => void;
}) {
  // A send that fails after the owner switched bots leaves its answer and sentence in the bot's held
  // draft; the question takes them when it opens again, once.
  const slot = `question ${id ?? "first"}`;
  const isFirst = id === undefined;
  const [held] = useState(() => takeHeldDraft(botId, slot));
  const start = held.text || initial;
  const first = start === undefined ? -1 : options.indexOf(start);
  const [picked, setPicked] = useState(first);
  const [other, setOther] = useState(start && first < 0 && start !== skip ? start : "");
  const [sending, setSending] = useState(false);
  const [problem, setProblem] = useState(held.problem);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    clearHeldDraft(botId, slot);
    return () => {
      mounted.current = false;
    };
  }, [botId, slot]);
  const list = useRef<HTMLDivElement>(null);
  const typed = useRef<HTMLInputElement>(null);
  const answer = other.trim() || options[picked] || "";

  async function send(text: string) {
    // The answer it has already changes nothing, so it costs no run.
    if (text === initial) return onSame?.();
    setProblem("");
    setSending(true);
    try {
      const message = crypto.randomUUID();
      await sendMessage(botId, { id: message, text, question: id });
      onSent(message, text);
    } catch (err) {
      if (mounted.current) setProblem(said(err));
      else setHeldDraft(botId, slot, () => ({ text, problem: said(err) }));
    } finally {
      setSending(false);
    }
  }

  const next = () => {
    if (answer && !sending && !busy) void send(answer);
  };
  const latest = useRef({ next, count: options.length });
  latest.current = { next, count: options.length };

  useEffect(() => {
    // Capture phase: Enter must reach Next before the composer's own Enter, which ignores an empty
    // box.
    function onKey(e: KeyboardEvent) {
      const t = e.target as HTMLElement;
      if (
        e.metaKey ||
        e.ctrlKey ||
        e.altKey ||
        e.isComposing ||
        t.closest('dialog, [role="dialog"]')
      )
        return;
      const box = t instanceof HTMLTextAreaElement && t.value === "";
      const free = box || !(t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement);
      const digit = Number(e.key);
      if (digit >= 1 && digit <= latest.current.count && free) {
        e.preventDefault();
        // Focus on an option follows the pick, or Enter would press the one clicked before.
        if (list.current?.contains(t)) (list.current.children[digit - 1] as HTMLElement).focus();
        setPicked(digit - 1);
        setOther("");
      } else if (e.key === "Enter" && !e.shiftKey && (free || t === typed.current)) {
        // Enter on the option already picked goes on; on any other button it presses that.
        const chosen = t.closest('[aria-pressed="true"]');
        if (t.closest("button, a") && !(chosen && list.current?.contains(chosen) && !e.repeat))
          return;
        e.preventDefault();
        e.stopPropagation();
        latest.current.next();
      }
    }
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  return (
    <section
      aria-label={label}
      className="flex flex-col gap-3.5 rounded-2xl border border-line-2 bg-s1 p-4"
    >
      <div className="flex flex-col gap-0.5">
        <h3 className="text-chat font-medium">{question}</h3>
        <span className="text-ui text-ink-2">Pick one</span>
      </div>
      <div ref={list} className="flex flex-col gap-1.5">
        {options.map((o, i) => (
          <button
            key={o}
            type="button"
            aria-pressed={i === picked && !other.trim()}
            onClick={() => {
              setPicked(i);
              setOther("");
              if (isFirst && !sending && !busy) void send(o);
            }}
            className={`motion-state flex min-h-12 w-full items-center gap-3 rounded-lg border px-3 text-left text-body ${
              i === picked && !other.trim()
                ? "border-ink bg-s4 hover:bg-s5 active:bg-s3"
                : "border-line-2 hover:bg-s2 active:bg-s3"
            }`}
          >
            <span className="flex size-6 flex-none items-center justify-center rounded-md bg-s3 font-mono text-meta text-ink-2">
              {i + 1}
            </span>
            <span className="flex-1 [overflow-wrap:anywhere]">{o}</span>
            {i === picked && !other.trim() ? (
              <span className="flex size-4.5 flex-none items-center justify-center rounded-full bg-(--bot) text-on-light">
                <Icon name="check" size={12} />
              </span>
            ) : (
              <span className="size-4.5 flex-none rounded-full border-[1.5px] border-sleep-body" />
            )}
          </button>
        ))}
        <label
          className={`flex min-h-12 items-center gap-3 rounded-lg border px-3 text-body ${
            other.trim() ? "border-line-3 bg-s2" : "border-dashed border-line-2"
          }`}
        >
          <span className="flex size-6 flex-none items-center justify-center rounded-md bg-s3 text-ink-2">
            <Icon name="pencil" size={12} />
          </span>
          <input
            ref={typed}
            aria-label="Something else"
            placeholder="Something else"
            value={other}
            onChange={(e) => {
              setOther(e.target.value);
              setPicked(-1);
            }}
            className="min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-ink-3"
          />
        </label>
      </div>
      {(!isFirst || other.trim()) && (
        <div className="flex items-center gap-1.5">
          {!isFirst && (
            <button
              type="button"
              disabled={!onBack || sending}
              onClick={onBack}
              className={ghostButton}
            >
              <Icon name="chevronLeft" size={14} />
              Back
            </button>
          )}
          <span className="flex-1" />
          {!isFirst && (
            <button
              type="button"
              disabled={sending || busy}
              onClick={() => void send(skip)}
              className={ghostButton}
            >
              Skip
            </button>
          )}
          <button
            type="button"
            disabled={!answer || sending || busy}
            onClick={next}
            className={primaryButton}
          >
            Next
            <Icon name="chevronRight" size={14} />
          </button>
        </div>
      )}
      {problem && (
        <p ref={inView} role="alert" className="text-ui text-del">
          {problem}
        </p>
      )}
    </section>
  );
}
