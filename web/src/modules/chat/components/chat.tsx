import { type FormEvent, useState } from "react";
import { FromOwner, StatusFailed, StatusPending, StatusRunning } from "@/api.gen";
import { sendMessage, stopRun } from "@/lib/api-client";
import { useChat } from "@/modules/chat/hooks/use-chat";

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
      <ol className="messages">
        {messages.map((m) => (
          <li key={m.id} className={`message ${m.from}`} data-from={m.from}>
            <p className="bubble">{m.text}</p>
            {m.from === FromOwner && m.status === StatusFailed && <small>{m.error}</small>}
            {(m.status === StatusPending || m.status === StatusRunning) && (
              <small className="quiet">{m.status}</small>
            )}
          </li>
        ))}
        {running && (
          <li className="message bot" data-from="bot">
            {running.text && <p className="bubble">{running.text}</p>}
            <p className="working">
              <span className="dots" aria-hidden="true">
                <i />
                <i />
                <i />
              </span>
              {running.status}
            </p>
          </li>
        )}
      </ol>
      <form className="composer" onSubmit={send}>
        <input aria-label="Message" value={text} onChange={(e) => setText(e.target.value)} />
        <button type="submit">Send</button>
        {running && (
          <button type="button" onClick={() => stopRun(botId, { runId: running.runId })}>
            Stop
          </button>
        )}
      </form>
      {problem && <p role="alert">{problem}</p>}
    </>
  );
}
