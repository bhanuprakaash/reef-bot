import { useState } from "react";
import { FromOwner, type Message, type Question } from "@/api.gen";

export type SetupState = {
  question: Question;
  // answer is the owner's next message after the one that asked; undefined until they send one.
  answer?: string;
  open: boolean;
  previous?: Question;
};

// useSetupQuestions says, for each setup question whose message is in the chat, what it shows: open
// (the owner has not answered it, or Change or Back reopened it) or folded with its answer. A
// reopened question lasts until the owner sends a message; that message is its new answer, and no
// other question's. This is known only while the page lives: after a reload each question shows the
// first message after it. Only the newest question opens by itself; an older one the owner never
// answered shows nothing, and while one is reopened the newest is hidden too, since the new answer
// moves the setup on.
export function useSetupQuestions(questions: Question[], messages: Message[]) {
  // last is the newest message when the question reopened: an older page loads above it, so it
  // still marks where the messages sent since begin.
  const [reopened, setReopened] = useState<{ id: number; last?: string }>();
  const [saved, setSaved] = useState<{ question: number; message: string; text: string }[]>([]);
  // The first message sent after a reopen answers the reopened question, whether it came from Next or
  // the composer.
  const since = reopened ? messages.findIndex((m) => m.id === reopened.last) + 1 : messages.length;
  const after = reopened && messages.slice(since).find((m) => m.from === FromOwner);
  const again = reopened && !after ? reopened.id : undefined;
  const late = after ? [{ question: reopened.id, message: after.id, text: after.text }] : [];
  const fixes = [...saved, ...late];
  const states: SetupState[] = [];
  for (const question of questions) {
    const at = messages.findIndex((m) => m.id === question.after);
    if (at < 0) continue;
    const next = messages
      .slice(at + 1)
      .find((m) => m.from === FromOwner && !fixes.some((f) => f.message === m.id))?.text;
    const answer = fixes.findLast((f) => f.question === question.id)?.text ?? next;
    states.push({ question, answer, open: false, previous: states.at(-1)?.question });
  }
  for (const [i, s] of states.entries()) {
    s.open =
      again === undefined
        ? i === states.length - 1 && s.answer === undefined
        : again === s.question.id;
  }
  return {
    states,
    open: states.find((s) => s.open)?.question.id,
    reopen: (id: number) => {
      setSaved((f) => [...f, ...late]);
      setReopened({ id, last: messages.at(-1)?.id });
    },
    answered: (question: number, message: string, text: string) =>
      setSaved((f) => [...f, { question, message, text }]),
  };
}
