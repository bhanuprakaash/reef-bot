import { useState } from "react";
import type { Bot } from "@/api.gen";
import { Button } from "@/components/button";
import { Creature, colourOf, creatureInset } from "@/components/creature";
import { Icon } from "@/components/icons";
import { ChangeLook } from "@/modules/bots/components/change-look";
import { coverBackground } from "@/modules/bots/utils/cover";

const MASCOT = 92;
// Where the cover's content starts: the mascot's drawing, the name, the first tab and every
// section sit this far in from the cover's left edge.
const INSET = 20;

// ProfileHeader is the cover in the bot's colour, the creature standing on its bottom edge with
// its own silhouette in the ground colour behind it, and the name with Change look.
export function ProfileHeader({ bot }: { bot: Bot }) {
  const [changing, setChanging] = useState(false);
  return (
    <>
      <div
        aria-hidden="true"
        data-cover
        className="h-28 rounded-2xl"
        style={{ background: coverBackground(colourOf(bot.look, bot.colour)) }}
      />
      <div
        data-mascot
        className="relative -mt-14 size-23"
        style={{ marginLeft: INSET - creatureInset(bot.look, MASCOT) }}
      >
        <Creature look={bot.look} colour={bot.colour} size={MASCOT} outline="var(--color-bg)" />
      </div>
      <div className="mx-5 mt-1 flex items-center gap-3.5">
        <h1 className="min-w-0 flex-1 truncate text-2xl font-medium tracking-[-0.01em]">
          {bot.name}
        </h1>
        <Button variant="secondary" className="h-7!" onClick={() => setChanging(true)}>
          <Icon name="pencil" size={14} />
          Change look
        </Button>
      </div>
      {changing && <ChangeLook bot={bot} onClose={() => setChanging(false)} />}
    </>
  );
}
