import {
  type BotColour,
  botColours,
  Creature,
  type CreatureLook,
  colourVars,
  creatureLooks,
} from "@/components/creature";
import { Segmented } from "@/components/segmented";

function Arrow({ label, d, onClick }: { label: string; d: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      className="flex size-8 items-center justify-center rounded-full border border-outline text-ink hover:bg-tile"
    >
      <svg
        width="14"
        height="14"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <path d={d} />
      </svg>
    </button>
  );
}

export function CreatureCarousel({
  name,
  value,
  onChange,
  colour,
  onColour,
}: {
  name: string;
  value: CreatureLook;
  onChange: (look: CreatureLook) => void;
  colour: BotColour;
  onColour: (colour: BotColour) => void;
}) {
  const i = Math.max(
    0,
    creatureLooks.findIndex((c) => c.look === value),
  );
  const step = (by: number) =>
    onChange(creatureLooks[(i + by + creatureLooks.length) % creatureLooks.length].look);
  return (
    <div className="flex flex-col items-center gap-2.5">
      <div className="flex items-center gap-5.5">
        <Arrow label="Previous look" d="M15 6l-6 6 6 6" onClick={() => step(-1)} />
        <Creature look={value} colour={colour} size={120} />
        <Arrow label="Next look" d="M9 6l6 6-6 6" onClick={() => step(1)} />
      </div>
      <span className="min-h-8 max-w-full truncate text-xl tracking-[-0.01em]">{name}</span>
      <Segmented
        label="Creature"
        value={value}
        onChange={(look) => onChange(look as CreatureLook)}
        className="flex gap-[5px]"
        choiceClass={(on) => `size-1.5 rounded-full ${on ? "bg-ink" : "bg-segment hover:bg-muted"}`}
        choices={creatureLooks.map(({ look, name }) => ({
          value: look,
          label: name,
          content: <span className="sr-only">{name}</span>,
        }))}
      />
      <Segmented
        label="Colour"
        value={colour}
        onChange={(c) => onColour(c as BotColour)}
        className="mt-1 flex gap-[9px]"
        choiceClass={(on) =>
          `size-3.5 rounded-full ${on ? "ring-[1.5px] ring-ink ring-offset-2 ring-offset-bg" : ""}`
        }
        choices={botColours.map((c) => ({
          value: c,
          label: c[0].toUpperCase() + c.slice(1),
          content: (
            <span className="block size-full rounded-full" style={{ background: colourVars[c] }} />
          ),
        }))}
      />
    </div>
  );
}
