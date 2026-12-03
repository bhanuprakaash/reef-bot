import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { Creature, type CreatureLook } from "@/components/creature";
import { solidButton } from "@/components/settings-ui";
import { TextField } from "@/components/text-field";
import { setOwner } from "@/lib/api-client";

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

export function FirstRun() {
  const [name, setName] = useState("");
  const queryClient = useQueryClient();
  const save = useMutation({
    mutationFn: setOwner,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["owner"] }),
  });
  function saveName(e: FormEvent) {
    e.preventDefault();
    save.mutate({ name: name.trim() });
  }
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
          <li aria-label="Step 1, current" className="h-1.5 w-7 rounded-full bg-accent" />
        </ol>
        <form
          onSubmit={saveName}
          className="flex flex-col items-center gap-5.5 text-center motion-safe:animate-rise"
        >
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
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <button
            type="submit"
            disabled={!name.trim() || save.isPending}
            className={`${solidButton} h-11 px-7 text-[14.5px]`}
          >
            Continue
          </button>
          {save.error && (
            <p role="alert" className="text-sm text-danger">
              {save.error.message}
            </p>
          )}
        </form>
      </div>
    </div>
  );
}
