import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import type { Bot } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { botColours, creatureLooks } from "@/components/creature";
import { DialogFooter, DialogHeader } from "@/components/dialog-parts";
import { Field } from "@/components/field";
import { Modal } from "@/components/modal";
import { TextField } from "@/components/text-field";
import { createBot } from "@/lib/api-client";
import { BrainCard } from "@/modules/bots/components/brain-card";
import { CreatureCarousel } from "@/modules/bots/components/creature-picker";

function pick<T>(items: readonly T[]): T {
  return items[Math.floor(Math.random() * items.length)];
}

export function NewBotModal({ bots, onClose }: { bots: Bot[]; onClose: () => void }) {
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [look, setLook] = useState(() => pick(creatureLooks).look);
  const [colour, setColour] = useState(() => pick(botColours));
  const [model, setModel] = useState("sonnet");
  const [effort, setEffort] = useState("medium");
  const create = useMutation({ mutationFn: createBot });
  const made = create.data?.id;

  // The new bot opens once the list stream has it; sooner, the page would take it for a bot that
  // doesn't exist.
  useEffect(() => {
    if (made !== undefined && bots.some((b) => b.id === made)) {
      navigate(`/bots/${made}`);
      onClose();
    }
  }, [bots, made, navigate, onClose]);

  function submit(e: FormEvent) {
    e.preventDefault();
    create.mutate({ name, persona: "", model, effort, look, colour });
  }

  return (
    <Modal label="New bot" onClose={onClose} className="max-w-120 p-0!">
      <form onSubmit={submit} className="flex min-h-0 min-w-0 flex-1 flex-col">
        <DialogHeader title="New bot" onClose={onClose} />
        <div className="flex min-h-0 flex-1 flex-col gap-4.5 overflow-y-auto p-5">
          <Field label="Name">
            {(id) => (
              <TextField
                id={id}
                placeholder="Name your bot"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
              />
            )}
          </Field>
          <CreatureCarousel
            name={name}
            value={look}
            onChange={setLook}
            colour={colour}
            onColour={setColour}
          />
          <BrainCard model={model} effort={effort} onModel={setModel} onEffort={setEffort} />
        </div>
        <DialogFooter>
          {create.isError && (
            <p role="alert" className="min-w-0 truncate text-[12.5px] text-del">
              Couldn't create: {create.error.message}
            </p>
          )}
          <span className="flex-1" />
          <button type="button" className={secondaryButton} onClick={onClose}>
            Cancel
          </button>
          <button
            type="submit"
            className={`${primaryButton} px-3.5 font-medium`}
            disabled={create.isPending || made !== undefined}
          >
            Create
          </button>
        </DialogFooter>
      </form>
    </Modal>
  );
}
