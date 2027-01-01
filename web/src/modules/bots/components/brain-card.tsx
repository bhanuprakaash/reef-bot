import { type ReactNode, useRef, useState } from "react";
import { Icon } from "@/components/icons";
import { models } from "@/components/model-choice";
import { menu, menuItem, useDismiss } from "@/components/popup-menu";
import { Segmented } from "@/components/segmented";

export const efforts = [
  { value: "low", label: "Low" },
  { value: "medium", label: "Medium" },
  { value: "high", label: "High" },
];

function Row({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex min-h-13 items-center gap-3 py-1.5">
      <span className="w-22.5 flex-none text-13 text-ink-2">{title}</span>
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
  const box = useRef<HTMLSpanElement>(null);
  useDismiss(
    open,
    () => box.current,
    () => setOpen(false),
  );
  const current = models.find((m) => m.value === value) ?? models[0];
  return (
    <span ref={box} className="relative">
      <button
        type="button"
        aria-label={`Model: ${current.label}`}
        aria-haspopup="menu"
        aria-expanded={open}
        className="motion-state inline-flex h-7 items-center gap-1 rounded-lg bg-s3 pr-2 pl-2.5 text-13 font-medium hover:bg-s4 active:bg-s5 aria-expanded:bg-s4"
        onClick={() => setOpen(!open)}
      >
        {current.label}
        <Icon name="chevronDown" size={14} />
      </button>
      {open && (
        <div
          role="menu"
          aria-label="Model"
          className={`absolute left-0 z-10 min-w-32 ${menu} ${below ? "top-full mt-1" : "bottom-full mb-1"}`}
        >
          {models.map((m) => (
            <button
              key={m.value}
              type="button"
              role="menuitemradio"
              aria-checked={m.value === value}
              className={menuItem}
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
        <Segmented label="Effort" value={effort} choices={efforts} onChange={onEffort} />
      </Row>
    </div>
  );
}
