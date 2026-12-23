import { useState } from "react";
import { FromOwner, type Message, type Question, StatusFailed } from "@/api.gen";

export type SetupState = {
  question: Question;
  // answer is the owner's last answer to it; undefined until they send one.
  answer?: string;
  open: boolean;
  previous?: Question;
};

// useSetupQuestions says, for each setup question whose message is in the chat, what it shows: open
// (the owner has not answered it, or Change or Back reopened it) or folded with its answer. A message
// names the question it answers; one from before messages did answers the question it follows. A
// message that was not sent answers nothing. Only the newest question opens by itself; an older one
// the owner never answered shows nothing, and while one is reopened the newest is hidden too, until
// the owner answers the reopened one or closes it.
export function useSetupQuestions(questions: Question[], messages: Message[]) {
  // last is the newest message when the question reopened: an older page loads above it, so it
  // still marks where the messages sent since begin.
  const [reopened, setReopened] = useState<{ id: number; last?: string }>();
  // An answer that was sent shows before the stream brings its message.
  const [saved, setSaved] = useState<{ question: number; message: string; text: string }[]>([]);
  const said = messages.filter((m) => m.from === FromOwner && m.status !== StatusFailed);
  const since = reopened ? messages.findIndex((m) => m.id === reopened.last) + 1 : 0;
  const again =
    reopened && !messages.slice(since).some((m) => m.question === reopened.id)
      ? reopened.id
      : undefined;
  const ats = questions.map((q) => messages.findIndex((m) => m.id === q.after));
  const states: SetupState[] = [];
  for (const [i, question] of questions.entries()) {
    if (ats[i] < 0) continue;
    const next = messages
      .slice(ats[i] + 1, ats[i + 1] > ats[i] ? ats[i + 1] : undefined)
      .find((m) => !m.question && said.includes(m));
    const coming = saved.findLast(
      (s) => s.question === question.id && !messages.some((m) => m.id === s.message),
    );
    const named = said.findLast((m) => m.question === question.id);
    const answer = (coming ?? named ?? next)?.text;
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
    reopen: (id: number) => setReopened({ id, last: messages.at(-1)?.id }),
    close: () => setReopened(undefined),
    answered: (question: number, message: string, text: string) => {
      setReopened(undefined);
      setSaved((all) => [...all, { question, message, text }]);
    },
  };
}
