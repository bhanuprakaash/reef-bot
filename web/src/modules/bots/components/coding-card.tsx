import { CodingCode, CodingExplore, CodingOff } from "@/api.gen";
import { Segmented } from "@/components/segmented";

const choices = [
  { value: CodingOff, label: "Off" },
  { value: CodingExplore, label: "Explore only" },
  { value: CodingCode, label: "Code and explore" },
];

const allows: Record<string, string> = {
  [CodingOff]: "This bot can't start jobs. It has no job tools.",
  [CodingExplore]: "It can ask questions about a repo. It changes nothing.",
  [CodingCode]:
    "It can ask questions and hand code changes to a job. A verified job is pushed as a draft PR.",
};

export function CodingCard({
  value,
  onChange,
}: {
  value: string;
  onChange: (coding: string) => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <span className="pl-1 text-xs text-label">Coding</span>
      <div className="flex flex-col gap-2.5 rounded-[14px] border border-tile bg-box px-3.5 py-3">
        <Segmented
          label="Coding"
          value={value}
          choices={choices}
          onChange={onChange}
          className="flex rounded-[10px] bg-bg p-[3px]"
          choiceClass={(on) =>
            `h-7.5 flex-1 rounded-lg px-1.5 text-xs ${on ? "bg-chip text-ink" : "text-muted hover:text-ink"}`
          }
        />
        <span className="text-xs leading-normal text-muted">{allows[value]}</span>
      </div>
      <span className="px-1 text-xs text-hint">
        New bots start at Off. Jobs use your Claude Code setup; models and repos are in Settings ›
        Coding agent.
      </span>
    </div>
  );
}
