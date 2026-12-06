import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import type { Bot } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { type CreatureLook, colourOf } from "@/components/creature";
import { DialogFooter, DialogHeader } from "@/components/dialog-parts";
import { Modal } from "@/components/modal";
import { updateBot } from "@/lib/api-client";
import { CreatureCarousel } from "@/modules/bots/components/creature-picker";

// ChangeLook is the creature picker on the bot's look and colour; nothing is written until Save.
export function ChangeLook({ bot, onClose }: { bot: Bot; onClose: () => void }) {
  const [look, setLook] = useState(bot.look as CreatureLook);
  const [colour, setColour] = useState(() => colourOf(bot.look, bot.colour));
  const save = useMutation({
    mutationFn: () => updateBot(bot.id, { look, colour }),
    onSuccess: onClose,
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    save.mutate();
  }

  return (
    <Modal label="Change look" onClose={onClose} className="max-w-120 p-0!">
      <form onSubmit={submit} className="flex min-h-0 min-w-0 flex-1 flex-col">
        <DialogHeader title="Change look" sub={bot.name} onClose={onClose} />
        <div className="flex-1 overflow-y-auto p-5">
          <CreatureCarousel
            boxed={false}
            value={look}
            onChange={setLook}
            colour={colour}
            onColour={setColour}
          />
        </div>
        <DialogFooter>
          {save.isError && (
            <p role="alert" className="min-w-0 truncate text-[12.5px] text-del">
              {save.error.message}
            </p>
          )}
          <span className="flex-1" />
          <button type="button" className={secondaryButton} onClick={onClose}>
            Cancel
          </button>
          <button
            type="submit"
            className={`${primaryButton} px-3.5 font-medium`}
            disabled={save.isPending}
          >
            Save
          </button>
        </DialogFooter>
      </form>
    </Modal>
  );
}
