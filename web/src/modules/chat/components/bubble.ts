export const bubble = "rounded-2xl px-3 py-2 text-bubble [overflow-wrap:anywhere]";
export const botBubble = `${bubble} max-w-[78%] self-start bg-s2`;
// The owner's words sit on a see-through tint of the bot's colour; --bot is its colour.
export const ownerBubble = `${bubble} whitespace-pre-wrap bg-(--bot)/24`;
// A pill over a bot message that opens a job; --bot is its colour.
export const badge =
  "motion-state inline-flex h-6 items-center gap-1.5 rounded-full bg-(--bot)/12 px-2.25 text-meta text-(--bot) hover:bg-(--bot)/20";
// The centred line over a brief that opens its routine; --bot is its colour.
export const briefBadge =
  "motion-state inline-flex items-center gap-1.5 self-center text-meta text-(--bot) hover:opacity-80";
