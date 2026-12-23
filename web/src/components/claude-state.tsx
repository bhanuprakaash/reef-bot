import { type Claude, ClaudeMissing, ClaudeOld, ClaudeSignedOut, ClaudeUnchecked } from "@/api.gen";
import { ClaudeLogo } from "@/components/logos";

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

// Each class is written out in full so the stylesheet keeps it.
const states: Record<string, { word: string; text: string; dot: string }> = {
  "": { word: "Ready", text: "text-ok", dot: "bg-ok" },
  [ClaudeMissing]: { word: "Not installed", text: "text-del", dot: "bg-del" },
  [ClaudeSignedOut]: { word: "Signed out", text: "text-warn", dot: "bg-warn" },
  [ClaudeOld]: { word: "Too old", text: "text-warn", dot: "bg-warn" },
  [ClaudeUnchecked]: { word: "Couldn't check", text: "text-warn", dot: "bg-warn" },
};

// What the row finds, short, since the pill beside it names the state.
function found(claude: Claude) {
  switch (claude.problem) {
    case ClaudeMissing:
      return "No claude on your PATH";
    case ClaudeSignedOut:
      return "Installed, not signed in";
    case ClaudeOld:
      return `${claude.version || "An older version"} found; needs ${claude.minimum} or newer`;
    case ClaudeUnchecked:
      return claudeWhy(claude);
  }
  return `Signed in${claude.method ? ` · ${claude.method}` : ""}`;
}

// ClaudeRow is Claude Code's row: its state in words and a pill, and when something is wrong, the
// command that fixes it.
export function ClaudeRow({ claude }: { claude: Claude }) {
  const look = states[claude.problem];
  return (
    <div role={claude.problem ? "alert" : undefined} className="flex flex-col gap-3 text-left">
      <div className="flex items-center gap-3 rounded-xl border border-line-2 bg-s1 px-3 py-2.5">
        <ClaudeLogo size={40} />
        <span className="flex min-w-0 flex-1 flex-col leading-[1.35]">
          <span>Claude Code</span>
          <span className={`text-xs ${look.text}`}>{found(claude)}</span>
        </span>
        <span
          className={`inline-flex h-6 flex-none items-center gap-1.5 rounded-full bg-ink/4 px-2.5 text-xs ${look.text}`}
        >
          <span aria-hidden="true" className={`size-1.5 rounded-full ${look.dot}`} />
          {look.word}
        </span>
      </div>
      {claude.problem && (
        <p className="text-xs text-ink-2">
          Run <code className="font-mono text-ink">{claude.fix}</code> in Terminal, then Check
          again.
        </p>
      )}
    </div>
  );
}
