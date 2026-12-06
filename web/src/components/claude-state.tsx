import { type Claude, ClaudeMissing, ClaudeOld, ClaudeSignedOut, ClaudeUnchecked } from "@/api.gen";

export const claudeKey = ["claude"];

// What is wrong with the owner's Claude Code, in a sentence.
export function claudeWhy(claude: Claude) {
  return {
    [ClaudeMissing]: "Claude Code isn't installed on this Mac.",
    [ClaudeSignedOut]: "Claude Code isn't signed in.",
    [ClaudeUnchecked]: `Reef couldn't check Claude Code (${claude.error}).`,
    [ClaudeOld]: `Claude Code ${claude.version || "on this Mac"} is too old: Reef needs ${claude.minimum} or newer. Until then your bots can't run.`,
  }[claude.problem];
}

// What is wrong with the owner's Claude Code, in a sentence, and the command that fixes it.
export function ClaudeProblem({ claude }: { claude: Claude }) {
  const why = claudeWhy(claude);
  if (!why) return null;
  return (
    <div role="alert" className="flex flex-col gap-2 rounded-xl bg-warn-bg px-3.5 py-3 text-left">
      <p className="text-[13.5px] text-warn">{why}</p>
      <p className="text-[12.5px] text-muted">
        In Terminal, run{" "}
        <code className="rounded-md bg-bg px-1.5 py-0.5 font-mono text-ink">{claude.fix}</code>,
        then check again.
      </p>
    </div>
  );
}
