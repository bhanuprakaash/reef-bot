import { botColours, colourVars } from "@/components/creature";

// repoColour is one of the nine creature colours, picked by a hash of the repo's name, so a repo
// has the same colour on every load and nothing is stored.
export function repoColour(name: string): string {
  let hash = 0;
  for (const ch of name) hash = (hash * 31 + ch.charCodeAt(0)) >>> 0;
  return colourVars[botColours[hash % botColours.length]];
}
