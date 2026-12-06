import { type ReactNode, useState } from "react";
import { Icon } from "@/components/icons";
import { models } from "@/components/model-choice";
import { Segmented } from "@/components/segmented";

export const efforts = [
  { value: "low", label: "Low" },
  { value: "medium", label: "Medium" },
  { value: "high", label: "High" },
];

function Row({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex min-h-13 items-center gap-3 py-1.5">
      <span className="w-22.5 flex-none text-[13.5px] text-muted">{title}</span>
      {children}
    </div>
  );
}

// ModelMenu is a button that opens a short list above it (below, with below); Escape and a click
// elsewhere close it.
export function ModelMenu({
  value,
  onChange,
  below,
}: {
  value: string;
  onChange: (model: string) => void;
  below?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const current = models.find((m) => m.value === value) ?? models[0];
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: focus and keys bubble up from the button and its menu
    <span
      className="relative"
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
      }}
      onKeyDown={(e) => {
        if (e.key !== "Escape" || !open) return;
        e.preventDefault();
        setOpen(false);
      }}
    >
      <button
        type="button"
        aria-label={`Model: ${current.label}`}
        aria-haspopup="menu"
        aria-expanded={open}
        className="motion-state inline-flex h-7 items-center gap-1 rounded-lg bg-button pr-2 pl-2.5 text-[13px] hover:bg-segment"
        onClick={() => setOpen(!open)}
      >
        {current.label}
        <Icon name="chevronDown" size={14} />
      </button>
      {open && (
        <div
          role="menu"
          aria-label="Model"
          className={`absolute left-0 z-10 min-w-32 rounded-lg bg-popover p-1 shadow-[0_12px_32px_rgba(0,0,0,.45)] ${below ? "top-full mt-1" : "bottom-full mb-1"}`}
        >
          {models.map((m) => (
            <button
              key={m.value}
              type="button"
              role="menuitemradio"
              aria-checked={m.value === value}
              className="motion-state flex h-7 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] hover:bg-button"
              onClick={() => {
                setOpen(false);
                onChange(m.value);
              }}
            >
              <span className="flex size-3.5 flex-none">
                {m.value === value && <Icon name="check" size={14} />}
              </span>
              {m.label}
            </button>
          ))}
        </div>
      )}
    </span>
  );
}

// BrainCard is the Model and Effort rows of a bot's settings, a group on whatever surface it sits.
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
    <div className="divide-y divide-line">
      <Row title="Model">
        <ModelMenu value={model} onChange={onModel} />
      </Row>
      <Row title="Effort">
        <Segmented
          label="Effort"
          value={effort}
          choices={efforts}
          onChange={onEffort}
          className="inline-flex gap-0.5 rounded-lg bg-tilebg p-0.5"
        />
      </Row>
    </div>
  );
}
