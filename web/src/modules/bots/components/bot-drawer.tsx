import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import type { Bot, Job, MemoryFile, Skill, Timer, UpdateBot } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { type BotColour, type CreatureLook, colourOf } from "@/components/creature";
import { Field } from "@/components/field";
import { SlackStatus } from "@/components/slack-status";
import { Switch } from "@/components/switch";
import { TextArea, TextField } from "@/components/text-field";
import { deleteBot, updateBot } from "@/lib/api-client";
import { BrainCard } from "@/modules/bots/components/brain-card";
import { ChangeLook } from "@/modules/bots/components/change-look";
import { CodingCard } from "@/modules/bots/components/coding-card";
import { CreatureCarousel } from "@/modules/bots/components/creature-picker";
import { MemoryTab } from "@/modules/bots/components/memory-tab";
import { WorkTab } from "@/modules/bots/components/work-tab";
import { saveDraft } from "@/utils/draft";
import { saveSeen } from "@/utils/seen";
import { useDraft } from "@/utils/use-draft";

const tabs = ["Profile", "Work", "Memory"];
const zones = Intl.supportedValuesOf("timeZone");

export function BotDrawer({
  bot,
  timers,
  jobs,
  skills,
  files,
  tab,
  onTab,
  routine,
  onRoutine,
  job,
  onJob,
  skill,
  onSkill,
  onClose,
}: {
  bot: Bot;
  timers: Timer[];
  jobs: Job[];
  skills: Skill[];
  files: MemoryFile[];
  tab: string;
  onTab: (tab: string) => void;
  routine?: number | "new";
  onRoutine: (routine?: number | "new") => void;
  job?: string;
  onJob: (job?: string) => void;
  skill?: string;
  onSkill: (skill?: string) => void;
  onClose: () => void;
}) {
  const navigate = useNavigate();
  const [confirming, setConfirming] = useState(false);
  const [changingLook, setChangingLook] = useState(false);
  const update = useMutation({ mutationFn: (req: UpdateBot) => updateBot(bot.id, req) });
  const remove = useMutation({
    mutationFn: () => deleteBot(bot.id),
    onSuccess: () => {
      saveDraft(bot.id, "");
      saveSeen(bot.id, 0);
      navigate("/");
    },
  });
  const name = useDraft(bot.name, (text) => update.mutateAsync({ name: text }));
  const persona = useDraft(bot.persona, (text) => update.mutateAsync({ persona: text }));
  const error = update.error ?? remove.error;
  const pinned = bot.pinnedAt != null;
  const slack = bot.connections.includes("slack");

  return (
    <aside
      aria-label="Bot"
      className="flex w-105 max-w-[50vw] min-w-85 flex-none flex-col overflow-y-auto border-l border-line bg-bg"
    >
      <div className="flex items-center pt-4.5 pr-5 pl-6">
        <span className="flex-1 text-[13px] text-label">
          {update.isPending ? "Saving…" : "Saved"}
        </span>
        <button
          type="button"
          aria-label="Close"
          onClick={onClose}
          className="flex size-8.5 items-center justify-center rounded-lg text-muted hover:bg-field hover:text-ink"
        >
          <svg
            aria-hidden="true"
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
          >
            <path d="M6 6l12 12M18 6L6 18" />
          </svg>
        </button>
      </div>
      <div className="px-6 pb-4.5">
        <CreatureCarousel
          name={bot.name}
          value={bot.look as CreatureLook}
          onChange={(look) => update.mutate({ look })}
          colour={colourOf(bot.look as CreatureLook, bot.colour)}
          onColour={(colour: BotColour) => update.mutate({ colour })}
        />
        <button
          type="button"
          className={`${secondaryButton} mx-auto mt-3`}
          onClick={() => setChangingLook(true)}
        >
          Change look
        </button>
        {changingLook && <ChangeLook bot={bot} onClose={() => setChangingLook(false)} />}
      </div>
      <div className="sticky top-0 z-10 border-b border-line bg-bg px-5 pb-3.5">
        <div role="tablist" className="flex gap-0.5 rounded-xl border border-line bg-box p-[3px]">
          {tabs.map((t) => (
            <button
              key={t}
              type="button"
              role="tab"
              id={`tab-${t}`}
              aria-selected={t === tab}
              aria-controls="tab-panel"
              onClick={() => onTab(t)}
              className={`h-7.5 flex-1 rounded-lg text-[13px] ${t === tab ? "bg-chip text-ink" : "text-muted hover:text-ink"}`}
            >
              {t}
            </button>
          ))}
        </div>
      </div>
      <div
        role="tabpanel"
        id="tab-panel"
        aria-labelledby={`tab-${tab}`}
        className="flex flex-col gap-4.5 px-5 pt-4.5 pb-8"
      >
        {tab === "Profile" ? (
          <>
            <Field label="Name">{(id) => <TextField id={id} {...name} />}</Field>
            <Field label="Persona">
              {(id) => (
                <div className="flex flex-col rounded-xl border border-tile bg-box focus-within:border-segment">
                  <TextArea
                    id={id}
                    variant="bare"
                    rows={4}
                    className="px-3.5 pt-3 pb-1 text-sm leading-[1.55]"
                    {...persona}
                  />
                  <span className="px-3.5 pb-2.5 text-[11px] text-hint">
                    The bot's job and voice. How the platform works is Reef's part.
                  </span>
                </div>
              )}
            </Field>
            <BrainCard
              model={bot.model}
              effort={bot.effort}
              onModel={(model) => update.mutate({ model })}
              onEffort={(effort) => update.mutate({ effort })}
            />
            <Field label="Time zone">
              {(id) => (
                <select
                  id={id}
                  value={bot.timezone}
                  onChange={(e) => update.mutate({ timezone: e.target.value })}
                  className="h-11 w-full rounded-xl border border-tile bg-box px-3.5 text-[15px] text-ink outline-none focus:border-segment"
                >
                  {(zones.includes(bot.timezone) ? zones : [bot.timezone, ...zones]).map((zone) => (
                    <option key={zone}>{zone}</option>
                  ))}
                </select>
              )}
            </Field>
            <Field label="Connections">
              {(id) => (
                <div className="flex flex-col gap-1.5 rounded-xl border border-tile bg-box px-3.5 py-3">
                  <div className="flex items-center justify-between text-[15px]">
                    Slack
                    <Switch
                      id={id}
                      aria-label="Slack"
                      checked={slack}
                      onChange={(on) =>
                        update.mutate({
                          connections: on
                            ? [...bot.connections, "slack"]
                            : bot.connections.filter((c) => c !== "slack"),
                        })
                      }
                    />
                  </div>
                  <SlackStatus className="text-[12.5px] text-muted" />
                </div>
              )}
            </Field>
            <CodingCard value={bot.coding} onChange={(coding) => update.mutate({ coding })} />
            {confirming ? (
              <div className="flex items-center gap-2 pt-1">
                <span className="min-w-0 flex-1 truncate text-sm">Delete {bot.name}?</span>
                <button
                  type="button"
                  className={secondaryButton}
                  onClick={() => setConfirming(false)}
                >
                  Cancel
                </button>
                <button
                  type="button"
                  className={primaryButton}
                  disabled={remove.isPending}
                  onClick={() => remove.mutate()}
                >
                  Delete
                </button>
              </div>
            ) : (
              <div className="flex gap-2 pt-1">
                {/* A toggle drawn as the design's pill: its label says what a click does. */}
                <button
                  type="button"
                  role="switch"
                  aria-checked={pinned}
                  className={secondaryButton}
                  onClick={() => update.mutate({ pinned: !pinned })}
                >
                  {pinned ? "Unpin" : "Pin to sidebar"}
                </button>
                <button
                  type="button"
                  aria-label="Delete"
                  className={secondaryButton}
                  onClick={() => setConfirming(true)}
                >
                  Delete bot
                </button>
              </div>
            )}
            {error && (
              <p role="alert" className="text-sm text-danger">
                {error.message}
              </p>
            )}
          </>
        ) : tab === "Work" ? (
          <WorkTab
            bot={bot}
            timers={timers}
            jobs={jobs}
            skills={skills}
            routine={routine}
            onRoutine={onRoutine}
            job={job}
            onJob={onJob}
          />
        ) : (
          <MemoryTab
            bot={bot}
            files={files}
            skills={skills}
            timers={timers}
            skill={skill}
            onSkill={onSkill}
            onOpenRoutine={(t) => {
              onSkill();
              onTab("Work");
              onRoutine(t.id);
            }}
          />
        )}
      </div>
    </aside>
  );
}
