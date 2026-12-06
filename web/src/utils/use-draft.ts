import { type ChangeEvent, type FocusEvent, useEffect, useRef, useState } from "react";

type Field = HTMLInputElement | HTMLTextAreaElement;

// Props for a text field that saves shortly after typing stops, and on blur. It shows what the
// owner typed until the saved text catches up, so an update of the bot list can't overwrite it.
// Saves go one at a time, each after the last one settles, so they reach the server in order.
// commit, when given, runs once on blur, after the saves, with the text and the saved text from
// before the first change.
export function useDraft(
  saved: string,
  save: (text: string) => Promise<unknown>,
  commit?: (text: string, from: string) => Promise<unknown>,
) {
  const [draft, setDraft] = useState<string>();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const last = useRef<Promise<unknown>>(Promise.resolve());
  const editing = useRef<{ from: string; text: string }>(undefined);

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
      editing.current ??= { from: saved, text };
      editing.current.text = text;
      setDraft(text);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => flush(text), 500);
    },
    onBlur: (e: FocusEvent<Field>) => {
      if (timer.current) flush(e.target.value);
      const edit = editing.current;
      editing.current = undefined;
      if (commit && edit && edit.text !== edit.from) {
        last.current = last.current.then(() => commit(edit.text, edit.from)).catch(() => {});
      }
    },
  };
}
