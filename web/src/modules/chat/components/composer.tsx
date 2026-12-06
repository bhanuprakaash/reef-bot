import { type FormEvent, useEffect, useLayoutEffect, useRef, useState } from "react";
import { secondaryButton } from "@/components/button";
import { TextArea } from "@/components/text-field";
import { sendMessage, stopRun } from "@/lib/api-client";
import { readDraft, saveDraft } from "@/utils/draft";

const roundButton =
  "flex size-10 flex-none items-center justify-center rounded-full bg-accent text-accent-ink disabled:bg-segment disabled:text-muted";

const listItem = /^(\s*)(?:[-*+]|(\d+)([.)]))( \[[ xX]\])? /;

// inFence is true when the caret sits in a ``` or ~~~ block that is not closed yet.
const inFence = (before: string) =>
  before.split("\n").filter((l) => /^\s*(```|~~~)/.test(l)).length % 2 === 1;

// continueList types the next list marker, or clears an empty item, the way the browser inserts
// typed text, so one undo takes back only that.
function continueList(el: HTMLTextAreaElement) {
  const caret = el.selectionStart;
  const start = el.value.lastIndexOf("\n", caret - 1) + 1;
  const end = el.value.indexOf("\n", caret);
  const line = el.value.slice(start, end === -1 ? undefined : end);
  const m = listItem.exec(el.value.slice(start, caret));
  if (!m || el.selectionEnd !== caret) return false;
  if (line === m[0]) {
    el.setSelectionRange(start, start + line.length);
    return document.execCommand("delete");
  }
  const [marker, indent, num, delim, task] = m;
  const next = num ? `${Number(num) + 1}${delim}` : marker.trimStart()[0];
  return document.execCommand("insertText", false, `\n${indent}${next}${task ? " [ ]" : ""} `);
}

export function Composer({
  botId,
  botName,
  runId,
  chips,
  asking,
}: {
  botId: number;
  botName: string;
  runId?: number;
  chips: string[];
  asking: boolean;
}) {
  const [text, setText] = useState(() => readDraft(botId));
  const [sending, setSending] = useState(false);
  const [problem, setProblem] = useState("");
  const box = useRef<HTMLTextAreaElement>(null);
  const canSend = !sending && text.trim() !== "";

  useEffect(() => {
    const held = document.activeElement?.closest('input, textarea, [role="dialog"]');
    if (!held) box.current?.focus();
  }, []);

  useEffect(() => saveDraft(botId, text), [botId, text]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: it measures the box again when the text changes
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 194)}px`;
  }, [text]);

  async function submit(e?: FormEvent) {
    e?.preventDefault();
    if (!canSend) return;
    const body = text.trim();
    setText("");
    await send(body, () => setText((now) => [body, now].filter(Boolean).join("\n")));
  }

  async function send(body: string, giveBack?: () => void) {
    setProblem("");
    setSending(true);
    try {
      await sendMessage(botId, { id: crypto.randomUUID(), text: body });
    } catch (err) {
      giveBack?.();
      setProblem(String(err));
    } finally {
      setSending(false);
    }
  }

  async function stop(runId: number) {
    try {
      await stopRun(botId, { runId });
    } catch (err) {
      setProblem(String(err));
    }
  }

  return (
    <div className="flex flex-col gap-2">
      {chips.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {chips.map((c) => (
            <button
              key={c}
              type="button"
              disabled={sending}
              onClick={() => send(c)}
              className={secondaryButton}
            >
              {c}
            </button>
          ))}
        </div>
      )}
      <form
        onSubmit={submit}
        className="flex min-h-14 items-end gap-2.5 rounded-2xl border border-composer-line bg-composer py-2 pr-2 pl-4.5"
      >
        <div className="min-w-0 flex-1 self-center">
          <TextArea
            ref={box}
            variant="bare"
            aria-label={`Message ${botName}${runId ? ", run in progress" : ""}`}
            placeholder={runId ? "Working…" : asking ? "Or type your answer" : `Message ${botName}`}
            rows={1}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
              const el = e.currentTarget;
              if (inFence(el.value.slice(0, el.selectionStart))) return;
              if (!e.shiftKey) {
                e.preventDefault();
                void submit();
              } else if (continueList(el)) e.preventDefault();
            }}
            className="block max-h-[194px] overflow-y-auto py-2.25 text-[15px] leading-[22px]"
          />
        </div>
        {runId !== undefined && (
          <button
            type="button"
            aria-label="Stop"
            onClick={() => stop(runId)}
            className={roundButton}
          >
            <svg aria-hidden="true" width="14" height="14" viewBox="0 0 14 14">
              <rect x="2" y="2" width="10" height="10" rx="2" fill="currentColor" />
            </svg>
          </button>
        )}
        <button type="submit" aria-label="Send" disabled={!canSend} className={roundButton}>
          <svg
            aria-hidden="true"
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.2"
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <path d="M12 19V5M5 12l7-7 7 7" />
          </svg>
        </button>
      </form>
      {problem && (
        <p role="alert" className="px-2 text-sm text-danger">
          {problem}
        </p>
      )}
    </div>
  );
}
