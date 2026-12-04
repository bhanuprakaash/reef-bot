import { useMutation } from "@tanstack/react-query";
import { type FormEvent, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import type { Bot } from "@/api.gen";
import { Button } from "@/components/button";
import { botColours, creatureLooks } from "@/components/creature";
import { Field } from "@/components/field";
import { Box, outlineButton } from "@/components/settings-ui";
import { TextField } from "@/components/text-field";
import { createBot } from "@/lib/api-client";
import { ChoiceRow, efforts, models } from "@/modules/bots/components/choice-row";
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
    <dialog
      ref={(el) => {
        if (el && !el.open) el.showModal();
      }}
      aria-label="New bot"
      onClose={onClose}
      className="m-auto w-full max-w-md rounded-[22px] border border-composer-line bg-popover p-6 text-ink shadow-[0_18px_48px_rgba(0,0,0,.55)] backdrop:bg-scrim"
    >
      <form onSubmit={submit} className="flex flex-col gap-5">
        <h2 className="text-base">New bot</h2>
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
        <CreatureCarousel value={look} onChange={setLook} colour={colour} onColour={setColour} />
        <Box>
          <ChoiceRow title="Model" value={model} choices={models} onChange={setModel} />
          <ChoiceRow title="Effort" value={effort} choices={efforts} onChange={setEffort} />
        </Box>
        {create.isError && (
          <p role="alert" className="text-sm text-danger">
            {create.error.message}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <button type="button" className={`${outlineButton} h-9`} onClick={onClose}>
            Cancel
          </button>
          <Button
            type="submit"
            className="h-9 px-4"
            disabled={create.isPending || made !== undefined}
          >
            Create
          </Button>
        </div>
      </form>
    </dialog>
  );
}
