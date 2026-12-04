import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import type { Bot, UpdateBot } from "@/api.gen";
import { type BotColour, type CreatureLook, colourOf } from "@/components/creature";
import { Box, outlineButton, RowText, rowClass, solidButton } from "@/components/settings-ui";
import { Switch } from "@/components/switch";
import { TextArea, TextField } from "@/components/text-field";
import { deleteBot, updateBot } from "@/lib/api-client";
import { ChoiceRow, efforts, models } from "@/modules/bots/components/choice-row";
import { CreatureCarousel } from "@/modules/bots/components/creature-picker";
import { useDraft } from "@/modules/bots/hooks/use-draft";

const tabs = ["Profile", "Work", "Memory"];

export function BotDrawer({ bot }: { bot: Bot }) {
  const navigate = useNavigate();
  const [tab, setTab] = useState(tabs[0]);
  const [confirming, setConfirming] = useState(false);
  const update = useMutation({ mutationFn: (req: UpdateBot) => updateBot(bot.id, req) });
  const remove = useMutation({
    mutationFn: () => deleteBot(bot.id),
    onSuccess: () => navigate("/"),
  });
  const name = useDraft(bot.name, (text) => update.mutateAsync({ name: text }));
  const persona = useDraft(bot.persona, (text) => update.mutateAsync({ persona: text }));
  const error = update.error ?? remove.error;

  return (
    <aside
      aria-label="Bot"
      className="flex w-105 max-w-[50vw] flex-none flex-col gap-4 overflow-y-auto border-l border-line bg-bg px-6 py-8"
    >
      <CreatureCarousel
        value={bot.look as CreatureLook}
        onChange={(look) => update.mutate({ look })}
        colour={colourOf(bot.look as CreatureLook, bot.colour)}
        onColour={(colour: BotColour) => update.mutate({ colour })}
      />
      <div role="tablist" className="flex gap-1">
        {tabs.map((t) => (
          <button
            key={t}
            type="button"
            role="tab"
            id={`tab-${t}`}
            aria-selected={t === tab}
            aria-controls="tab-panel"
            onClick={() => setTab(t)}
            className={`rounded-full px-3.5 py-1.5 text-[13.5px] ${t === tab ? "bg-selected text-ink" : "text-muted hover:text-ink"}`}
          >
            {t}
          </button>
        ))}
      </div>
      <div role="tabpanel" id="tab-panel" aria-labelledby={`tab-${tab}`}>
        {tab === "Profile" ? (
          <div className="flex flex-col gap-3">
            <Box>
              <div className={rowClass}>
                <RowText title="Name" />
                <TextField aria-label="Name" size="sm" width="w-48" {...name} />
              </div>
              <div className={`${rowClass} flex-col items-stretch`}>
                <RowText title="Persona" detail="Its job and voice" />
                <TextArea aria-label="Persona" rows={5} {...persona} />
              </div>
              <ChoiceRow
                title="Model"
                value={bot.model}
                choices={models}
                onChange={(model) => update.mutate({ model })}
              />
              <ChoiceRow
                title="Effort"
                value={bot.effort}
                choices={efforts}
                onChange={(effort) => update.mutate({ effort })}
              />
              <div className={rowClass}>
                <RowText title="Pin" detail="Show it as a tile at the top" />
                <Switch
                  aria-label="Pin"
                  checked={bot.pinnedAt != null}
                  onChange={(pinned) => update.mutate({ pinned })}
                />
              </div>
              <div className={rowClass}>
                {confirming ? (
                  <>
                    <RowText
                      title={`Delete ${bot.name}?`}
                      detail="Its messages are gone for good"
                    />
                    <button
                      type="button"
                      className={outlineButton}
                      onClick={() => setConfirming(false)}
                    >
                      Cancel
                    </button>
                    <button
                      type="button"
                      className={solidButton}
                      disabled={remove.isPending}
                      onClick={() => remove.mutate()}
                    >
                      Delete
                    </button>
                  </>
                ) : (
                  <>
                    <RowText title="Delete" detail="Remove the bot and its messages" />
                    <button
                      type="button"
                      className={`${outlineButton} text-danger`}
                      onClick={() => setConfirming(true)}
                    >
                      Delete
                    </button>
                  </>
                )}
              </div>
            </Box>
            {error && (
              <p role="alert" className="text-sm text-danger">
                {error.message}
              </p>
            )}
          </div>
        ) : (
          <p className="py-10 text-center text-sm text-muted">Coming soon</p>
        )}
      </div>
    </aside>
  );
}
