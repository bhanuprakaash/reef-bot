import { type FormEvent, useState } from "react";
import { FromOwner, StatusFailed, StatusPending, StatusRunning } from "@/api.gen";
import { Button } from "@/components/button";
import { outlineButton } from "@/components/settings-ui";
import { TextField } from "@/components/text-field";
import { Wave } from "@/components/wave";
import { sendMessage, stopRun } from "@/lib/api-client";
import { useChat } from "@/modules/chat/hooks/use-chat";

const bubble =
  "whitespace-pre-wrap rounded-[22px] px-[18px] py-2.5 text-[15px] leading-[1.6] [overflow-wrap:anywhere]";

export function Chat({ botId }: { botId: number }) {
  const { messages, running } = useChat(botId);
  const [text, setText] = useState("");
  const [problem, setProblem] = useState("");

  async function send(e: FormEvent) {
    e.preventDefault();
    const body = text.trim();
    if (!body) return;
    setText("");
    setProblem("");
    try {
      await sendMessage(botId, { id: crypto.randomUUID(), text: body });
    } catch (err) {
      setText(body);
      setProblem(String(err));
    }
  }

  return (
    <>
      <div
        role="log"
        aria-label="Messages"
        className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-5 py-4"
      >
        {messages.map((m) => (
          <div
            key={m.id}
            data-from={m.from}
            className={`flex max-w-[75%] flex-col gap-1 ${m.from === FromOwner ? "items-end self-end" : "items-start self-start"}`}
          >
            <p
              className={`${bubble} ${m.from === FromOwner ? "bg-accent text-accent-ink" : "bg-box"}`}
            >
              {m.text}
            </p>
            {m.from === FromOwner && m.status === StatusFailed && (
              <small className="px-2 text-xs text-danger">{m.error}</small>
            )}
            {(m.status === StatusPending || m.status === StatusRunning) && (
              <small className="px-2 text-xs text-muted">{m.status}</small>
            )}
          </div>
        ))}
        {running && (
          <div data-from="bot" className="flex max-w-[75%] flex-col items-start gap-1 self-start">
            {running.text && <p className={`${bubble} bg-box`}>{running.text}</p>}
            <p className="flex items-center gap-2 px-2 text-sm">
              <Wave />
              <span className="tide">{running.status}</span>
            </p>
          </div>
        )}
      </div>
      <form
        onSubmit={send}
        className="mx-5 mb-4 flex flex-none items-center gap-2.5 rounded-[28px] border border-composer-line bg-composer py-2 pr-2 pl-4.5"
      >
        <TextField
          size="bare"
          aria-label="Message"
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <Button type="submit" className="h-9 px-4">
          Send
        </Button>
        {running && (
          <button
            type="button"
            className={`${outlineButton} h-9`}
            onClick={() => stopRun(botId, { runId: running.runId })}
          >
            Stop
          </button>
        )}
      </form>
      {problem && (
        <p role="alert" className="mx-5 mb-3 text-sm text-danger">
          {problem}
        </p>
      )}
    </>
  );
}
