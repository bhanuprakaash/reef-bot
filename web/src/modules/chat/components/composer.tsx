import { type FormEvent, useEffect, useLayoutEffect, useRef, useState } from "react";
import { roundButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { TextArea } from "@/components/text-field";
import { said, sendMessage, stopRun } from "@/lib/api-client";
import { readDraft, saveDraft } from "@/utils/draft";
import { setHeldDraft, useHeldDraft } from "@/utils/held-draft";

const accent = "bg-accent text-accent-ink hover:bg-white";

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
  paused,
}: {
  botId: number;
  botName: string;
  runId?: number;
  chips: string[];
  asking: boolean;
  paused: boolean;
}) {
  // The text and the last failed send's sentence live above the bot's page: a send that fails after
  // the owner switched bots still gives its text back.
  const { text, problem } = useHeldDraft(botId, "composer", () => readDraft(botId));
  const setText = (t: string) => setHeldDraft(botId, "composer", (d) => ({ ...d, text: t }));
  const setProblem = (p: string) => setHeldDraft(botId, "composer", (d) => ({ ...d, problem: p }));
  const [sending, setSending] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  const canSend = !sending && text.trim() !== "";

  useEffect(() => {
    const held = document.activeElement?.closest('input, textarea, dialog, [role="dialog"]');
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
    await send(body, () =>
      setHeldDraft(botId, "composer", (d) => ({
        ...d,
        text: [body, d.text].filter(Boolean).join("\n"),
      })),
    );
  }

  async function send(body: string, giveBack?: () => void) {
    setProblem("");
    setSending(true);
    try {
      await sendMessage(botId, { id: crypto.randomUUID(), text: body });
    } catch (err) {
      giveBack?.();
      setProblem(said(err));
    } finally {
      setSending(false);
    }
  }

  async function stop(runId: number) {
    try {
      await stopRun(botId, { runId });
    } catch (err) {
      setProblem(said(err));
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
              className="motion-state h-7 flex-none rounded-full bg-selected px-2.75 text-[12.5px] text-muted hover:text-ink disabled:opacity-50"
            >
              {c}
            </button>
          ))}
        </div>
      )}
      <form
        onSubmit={submit}
        className="flex min-h-11.5 items-end gap-2 rounded-2xl border border-composer-line bg-composer py-1.75 pr-1.75 pl-4"
      >
        <div className="min-w-0 flex-1 self-center">
          <TextArea
            ref={box}
            variant="bare"
            aria-label={`Message ${botName}${runId ? ", run in progress" : ""}`}
            placeholder={
              paused
                ? "Bots are paused until Claude Code works"
                : runId
                  ? "Working…"
                  : asking
                    ? "Or type your answer"
                    : `Message ${botName}`
            }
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
            className="block max-h-[194px] overflow-y-auto py-1 text-[14.5px] leading-[22px] placeholder:text-hint"
          />
        </div>
        {runId !== undefined && (
          <button
            type="button"
            aria-label="Stop"
            onClick={() => stop(runId)}
            className={`${roundButton} ${accent} motion-pop`}
          >
            <Icon name="stop" size={24} />
          </button>
        )}
        <button
          type="submit"
          aria-label="Send"
          disabled={!canSend}
          className={`${roundButton} ${accent}`}
        >
          <Icon name="arrowUp" size={16} />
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
