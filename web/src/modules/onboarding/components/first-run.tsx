import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import type { Bot } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { ClaudeProblem, claudeKey } from "@/components/claude-state";
import { Creature, type CreatureLook } from "@/components/creature";
import { ClaudeLogo } from "@/components/logos";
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

const stepClass = "flex flex-col items-center gap-5.5 text-center motion-safe:animate-rise";
const continueClass = `${primaryButton} h-11 px-7 text-[14.5px]`;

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
      <div className="relative flex w-full max-w-135 flex-col gap-7">
        <ol aria-label="Steps" className="flex justify-center gap-2">
          {[0, 1, 2].map((i) => (
            <li
              key={i}
              aria-label={i === step ? `Step ${i + 1}, current` : `Step ${i + 1}`}
              className={`h-1.5 rounded-full ${i === step ? "w-7 bg-accent" : "w-1.5 bg-segment"}`}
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
      <Creature size={84} />
      <div>
        <h1 className="text-[40px] font-normal tracking-tighter">Welcome to Reef Bot</h1>
        <p className="mt-2.5 text-base text-muted">Your own team of bots on your Mac.</p>
      </div>
      <div className="flex w-full max-w-100 flex-col gap-2 text-left">
        <label htmlFor="owner-name" className="text-[13px] text-muted">
          What should your bots call you?
        </label>
        <TextField
          id="owner-name"
          size="lg"
          placeholder="Your name"
          value={name}
          onChange={(e) => onName(e.target.value)}
        />
      </div>
      <button type="submit" disabled={!name.trim()} className={continueClass}>
        Continue
      </button>
    </form>
  );
}

function StepHead({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div>
      <h1 className="text-[32px] font-normal tracking-tighter">{title}</h1>
      <p className="mt-2.5 text-base text-muted">{children}</p>
    </div>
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
      <ClaudeLogo size={56} />
      <StepHead title="Claude Code">
        Your bots think with Claude Code, signed in as you. Reef checks it is on this Mac.
      </StepHead>
      {claude &&
        (claude.problem ? (
          <ClaudeProblem claude={claude} />
        ) : (
          <p className="text-[15px]">
            Claude Code {claude.version} is ready{claude.method ? ` · ${claude.method}` : ""}.
          </p>
        ))}
      {check.error && (
        <p role="alert" className="text-sm text-danger">
          {check.error.message}
        </p>
      )}
      <div className="flex gap-2">
        <button
          type="button"
          className={`${secondaryButton} h-11 px-7 text-[14.5px]`}
          disabled={check.isPending}
          onClick={() => check.mutate()}
        >
          Check again
        </button>
        <button
          type="button"
          className={continueClass}
          disabled={claude?.problem !== ""}
          onClick={onNext}
        >
          Continue
        </button>
      </div>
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
        Reef makes a catch-up bot for Slack: what you missed, who is waiting on you. It replaces the
        starter bot. Slack connects in Claude Code; Settings › Connections shows how it is doing.
      </StepHead>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <button type="button" className={continueClass} disabled={creating} onClick={onCreate}>
        Create
      </button>
    </div>
  );
}
