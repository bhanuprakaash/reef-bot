import type { ReactNode } from "react";
import { Segmented } from "@/components/segmented";

const models = [
  { value: "sonnet", label: "Sonnet" },
  { value: "opus", label: "Opus" },
  { value: "haiku", label: "Haiku" },
];

const efforts = [
  { value: "low", label: "Low" },
  { value: "medium", label: "Medium" },
  { value: "high", label: "High" },
];

export const choice = (on: boolean) =>
  `h-6.5 rounded-[7px] px-2.5 text-xs ${on ? "bg-chip text-ink" : "text-muted hover:text-ink"}`;

export function Row({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex h-12 items-center gap-2.5 px-3.5 text-sm">
      <span className="flex-1 text-muted">{title}</span>
      {children}
    </div>
  );
}

export function BrainCard({
  model,
  effort,
  onModel,
  onEffort,
}: {
  model: string;
  effort: string;
  onModel: (model: string) => void;
  onEffort: (effort: string) => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <span className="pl-1 text-xs text-label">Brain</span>
      <div className="divide-y divide-line overflow-hidden rounded-[14px] border border-tile bg-box">
        {[
          { title: "Model", value: model, choices: models, onChange: onModel },
          { title: "Effort", value: effort, choices: efforts, onChange: onEffort },
        ].map(({ title, ...props }) => (
          <Row key={title} title={title}>
            <Segmented
              label={title}
              className="flex rounded-[9px] bg-bg p-0.5"
              choiceClass={choice}
              {...props}
            />
          </Row>
        ))}
      </div>
    </div>
  );
}
