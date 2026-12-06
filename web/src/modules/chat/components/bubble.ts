export const bubble =
  "rounded-2xl px-3.5 py-2.5 text-[14px] leading-normal [overflow-wrap:anywhere]";
export const botBubble = `${bubble} max-w-[78%] self-start bg-selected`;
export const ownerBubble = `${bubble} whitespace-pre-wrap bg-accent text-accent-ink`;
// A pill over a bot message that opens a job; --bot is its colour.
export const badge =
  "motion-state inline-flex h-6 items-center gap-1.5 rounded-full bg-(--bot)/12 px-2.25 text-xs text-(--bot) hover:bg-(--bot)/20";
// The centred line over a brief that opens its routine; --bot is its colour.
export const briefBadge =
  "motion-state inline-flex items-center gap-1.5 self-center text-xs text-(--bot) hover:opacity-80";
