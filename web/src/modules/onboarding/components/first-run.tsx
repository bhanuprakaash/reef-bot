import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import type { Bot } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { ClaudeRow, claudeKey } from "@/components/claude-state";
import { Creature, type CreatureLook } from "@/components/creature";
import { Icon } from "@/components/icons";
import { TextField } from "@/components/text-field";
import { firstRun, getClaude, refreshClaude } from "@/lib/api-client";

const floaters: { look: CreatureLook; size: number; place: string; drift: string }[] = [
  {
    look: "coral",
    size: 150,
    place: "-left-10 top-[4%] opacity-15",
    drift: "motion-safe:animate-drift-a",
  },
  {
    look: "seal",
    size: 44,
    place: "left-[23%] top-[34%] opacity-40",
    drift: "motion-safe:animate-drift-c",
  },
  {
    look: "whale",
    size: 78,
    place: "left-[9%] top-[70%] opacity-25",
    drift: "motion-safe:animate-drift-b",
  },
  {
    look: "starfish",
    size: 64,
    place: "left-[72%] top-[9%] opacity-30",
    drift: "motion-safe:animate-drift-c [animation-direction:reverse]",
  },
  {
    look: "jellyfish",
    size: 180,
    place: "-right-15 top-[34%] opacity-10",
    drift: "motion-safe:animate-drift-b",
  },
  {
    look: "clam",
    size: 96,
    place: "left-[83%] top-[76%] opacity-20",
    drift: "motion-safe:animate-drift-a",
  },
];

const friends: CreatureLook[] = ["jellyfish", "whale", "starfish", "clam", "seal"];
const stepClass =
  "flex w-full flex-1 flex-col items-center gap-3.5 text-center motion-safe:animate-rise";
const middle = "flex w-full flex-1 flex-col justify-center gap-3";
const action = "h-8.5! px-3.5! font-medium";

// bots is the list stream: the first bot opens once it has the new one, sooner the layout would
// take it for a bot that doesn't exist.
export function FirstRun({ bots }: { bots?: Bot[] }) {
  const [step, setStep] = useState(0);
  const [name, setName] = useState("");
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const create = useMutation({ mutationFn: () => firstRun({ name: name.trim() }) });
  const made = create.data?.id;

  useEffect(() => {
    if (made !== undefined && bots?.some((b) => b.id === made)) {
      navigate(`/bots/${made}`);
      queryClient.invalidateQueries({ queryKey: ["owner"] });
    }
  }, [bots, made, navigate, queryClient]);

  return (
    <div className="relative flex min-h-screen items-center justify-center overflow-hidden px-4 py-12">
      <div aria-hidden="true" className="pointer-events-none">
        {floaters.map((f) => (
          <span key={`${f.look}${f.size}`} className={`absolute ${f.place} ${f.drift}`}>
            <Creature look={f.look} size={f.size} />
          </span>
        ))}
      </div>
      <div className="relative flex min-h-130 w-full max-w-96 flex-col items-center gap-3.5 rounded-2xl border border-line bg-bg px-7 py-8">
        <ol aria-label="Steps" className="flex justify-center gap-1.5">
          {[0, 1, 2].map((i) => (
            <li
              key={i}
              aria-label={i === step ? `Step ${i + 1}, current` : `Step ${i + 1}`}
              className={`h-1.5 rounded-full ${i === step ? "w-4.5 bg-accent" : "w-1.5 bg-segment"}`}
            />
          ))}
        </ol>
        {step === 0 && <NameStep name={name} onName={setName} onNext={() => setStep(1)} />}
        {step === 1 && <ClaudeStep onNext={() => setStep(2)} />}
        {step === 2 && (
          <BotStep
            creating={create.isPending || made !== undefined}
            error={create.error?.message}
            onCreate={() => create.mutate()}
          />
        )}
      </div>
    </div>
  );
}

function StepHead({ title, children }: { title: string; children: ReactNode }) {
  return (
    <>
      <h1 className="mt-4.5 text-xl font-medium">{title}</h1>
      <p className="text-[13.5px] text-label">{children}</p>
    </>
  );
}

function NameStep({
  name,
  onName,
  onNext,
}: {
  name: string;
  onName: (name: string) => void;
  onNext: () => void;
}) {
  function submit(e: FormEvent) {
    e.preventDefault();
    onNext();
  }
  return (
    <form onSubmit={submit} className={stepClass}>
      <StepHead title="Welcome to Reef Bot">
        Bots that work for you on this Mac. First, what should they call you?
      </StepHead>
      <div className={middle}>
        <div aria-hidden="true" className="flex justify-center gap-2.5 opacity-90">
          {friends.map((look) => (
            <Creature key={look} look={look} size={40} />
          ))}
        </div>
        <div className="flex flex-col gap-1.5 text-left">
          <label htmlFor="owner-name" className="text-[12.5px] text-muted">
            Your name
          </label>
          <TextField
            id="owner-name"
            placeholder="Your name"
            value={name}
            onChange={(e) => onName(e.target.value)}
          />
        </div>
      </div>
      <button type="submit" disabled={!name.trim()} className={`${primaryButton} ${action}`}>
        Continue
      </button>
    </form>
  );
}

// Claude Code must work before a bot can: Continue stays off until it does. Check again looks
// again once the owner has run the fix in Terminal.
function ClaudeStep({ onNext }: { onNext: () => void }) {
  const queryClient = useQueryClient();
  const { data: claude } = useQuery({ queryKey: claudeKey, queryFn: getClaude });
  const check = useMutation({
    mutationFn: refreshClaude,
    onSuccess: (c) => queryClient.setQueryData(claudeKey, c),
  });
  return (
    <div className={stepClass}>
      <StepHead title="Connect Claude">
        Your bots think with Claude Code, signed in as you.
      </StepHead>
      <div className={middle}>{claude && <ClaudeRow claude={claude} />}</div>
      {check.error && (
        <p role="alert" className="text-sm text-danger">
          {check.error.message}
        </p>
      )}
      <div className="flex gap-2">
        <button
          type="button"
          className={`${secondaryButton} ${action}`}
          disabled={check.isPending}
          onClick={() => check.mutate()}
        >
          <Icon name="refresh" size={14} />
          Check again
        </button>
        <button
          type="button"
          className={`${primaryButton} ${action}`}
          disabled={claude?.problem !== ""}
          onClick={onNext}
        >
          Continue
        </button>
      </div>
      <span className={`text-xs text-hint ${claude?.problem ? "" : "invisible"}`}>
        Continue turns on when Claude Code works.
      </span>
    </div>
  );
}

function BotStep({
  creating,
  error,
  onCreate,
}: {
  creating: boolean;
  error?: string;
  onCreate: () => void;
}) {
  return (
    <div className={stepClass}>
      <StepHead title="Your first bot">
        Catch-up reads Slack and tells you what you missed. You can change everything later.
      </StepHead>
      <div className={`${middle} items-center`}>
        <Creature size={72} />
        <span className="text-[15px] font-medium">Catch-up</span>
      </div>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <button
        type="button"
        className={`${primaryButton} ${action}`}
        disabled={creating}
        onClick={onCreate}
      >
        Create Catch-up
      </button>
    </div>
  );
}
