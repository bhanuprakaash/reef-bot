import { useSyncExternalStore } from "react";

// A bot's unsent words and the sentence of its last failed send, held above the bot's page so they
// outlive it: a send that fails after the owner switched bots gives its words back here, and the
// page shows them when the owner comes back. In memory only: a reload loses them. A slot names the
// field, such as the composer or one setup question.
export type HeldDraft = { text: string; problem: string };

const empty: HeldDraft = { text: "", problem: "" };
const held = new Map<number, Map<string, HeldDraft>>();
const listeners = new Set<() => void>();

function slots(botId: number) {
  let s = held.get(botId);
  if (!s) {
    s = new Map();
    held.set(botId, s);
  }
  return s;
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function setHeldDraft(botId: number, slot: string, change: (d: HeldDraft) => HeldDraft) {
  const s = slots(botId);
  s.set(slot, change(s.get(slot) ?? empty));
  for (const listener of listeners) listener();
}

// useHeldDraft reads a slot, which starts as initial's text the first time it is read.
export function useHeldDraft(botId: number, slot: string, initial?: () => string): HeldDraft {
  const s = slots(botId);
  if (!s.has(slot)) s.set(slot, { text: initial?.() ?? "", problem: "" });
  return useSyncExternalStore(subscribe, () => held.get(botId)?.get(slot) ?? empty);
}

// takeHeldDraft reads a slot without watching it; clearHeldDraft empties it once it is taken.
export const takeHeldDraft = (botId: number, slot: string) => held.get(botId)?.get(slot) ?? empty;
export function clearHeldDraft(botId: number, slot: string) {
  held.get(botId)?.delete(slot);
}

export function forgetHeldDrafts(botId: number) {
  held.delete(botId);
}
