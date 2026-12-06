import { useEffect, useRef, useState } from "react";
import type { Bot } from "@/api.gen";
import { Button, ghostButton } from "@/components/button";
import { Creature, colourOf, creatureInset } from "@/components/creature";
import { Icon } from "@/components/icons";
import { TextField } from "@/components/text-field";
import { updateBot } from "@/lib/api-client";
import { ChangeLook } from "@/modules/bots/components/change-look";
import { coverBackground } from "@/modules/bots/utils/cover";
import { useDraft } from "@/utils/use-draft";

const MASCOT = 92;
// Where the cover's content starts: the mascot's drawing, the name, the first tab and every
// section sit this far in from the cover's left edge.
const INSET = 20;

// ProfileHeader is the cover in the bot's colour, the creature standing on its bottom edge with
// its own silhouette in the ground colour behind it, and the name, with Rename and Change look.
export function ProfileHeader({ bot }: { bot: Bot }) {
  const [changing, setChanging] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  // A blank name is never sent: the server refuses it, and the field stays open saying why.
  const name = useDraft(bot.name, (text) =>
    text.trim() === "" ? Promise.resolve() : updateBot(bot.id, { name: text.trim() }),
  );
  const blank = name.value.trim() === "";
  useEffect(() => {
    if (renaming) field.current?.select();
  }, [renaming]);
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
        {renaming ? (
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <TextField
              ref={field}
              aria-label="Name"
              className="h-9! text-xl! font-medium"
              {...name}
              onBlur={(e) => {
                name.onBlur(e);
                if (!blank) setRenaming(false);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === "Escape") {
                  e.preventDefault();
                  e.currentTarget.blur();
                }
              }}
            />
            {blank && (
              <p role="alert" className="text-[12.5px] text-del">
                A bot needs a name.
              </p>
            )}
          </div>
        ) : (
          <div className="flex min-w-0 flex-1 items-center gap-1">
            <h1 className="min-w-0 truncate text-2xl font-medium tracking-[-0.01em]">{bot.name}</h1>
            <button
              type="button"
              aria-label="Rename"
              className={`${ghostButton} px-1.5!`}
              onClick={() => setRenaming(true)}
            >
              <Icon name="pencil" size={14} />
            </button>
          </div>
        )}
        <Button variant="secondary" className="h-7!" onClick={() => setChanging(true)}>
          <Icon name="pencil" size={14} />
          Change look
        </Button>
      </div>
      {changing && <ChangeLook bot={bot} onClose={() => setChanging(false)} />}
    </>
  );
}
