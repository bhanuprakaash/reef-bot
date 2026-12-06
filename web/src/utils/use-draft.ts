import { type ChangeEvent, type FocusEvent, useEffect, useRef, useState } from "react";

type Field = HTMLInputElement | HTMLTextAreaElement;

// Props for a text field that saves shortly after typing stops, and on blur. It shows what the
// owner typed until the saved text catches up, so an update of the bot list can't overwrite it.
// Saves go one at a time, each after the last one settles, so they reach the server in order.
export function useDraft(saved: string, save: (text: string) => Promise<unknown>) {
  const [draft, setDraft] = useState<string>();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const last = useRef<Promise<unknown>>(Promise.resolve());

  useEffect(() => {
    if (draft === saved) setDraft(undefined);
  }, [draft, saved]);

  const flush = (text: string) => {
    clearTimeout(timer.current);
    timer.current = undefined;
    last.current = last.current.then(() => save(text)).catch(() => {});
  };

  return {
    value: draft ?? saved,
    onChange: (e: ChangeEvent<Field>) => {
      const text = e.target.value;
      setDraft(text);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => flush(text), 500);
    },
    onBlur: (e: FocusEvent<Field>) => {
      if (timer.current) flush(e.target.value);
    },
  };
}
