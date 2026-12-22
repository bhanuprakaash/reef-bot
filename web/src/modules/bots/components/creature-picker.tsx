import { iconButton } from "@/components/button";
import {
  type BotColour,
  botColours,
  Creature,
  type CreatureLook,
  colourVars,
  creatureLooks,
} from "@/components/creature";
import { Icon } from "@/components/icons";
import { ring, Segmented } from "@/components/segmented";

function Arrow({
  label,
  icon,
  onClick,
}: {
  label: string;
  icon: "chevronLeft" | "chevronRight";
  onClick: () => void;
}) {
  return (
    <button type="button" aria-label={label} onClick={onClick} className={`${iconButton} size-8`}>
      <Icon name={icon} />
    </button>
  );
}

const colourNames: Record<BotColour, string> = {
  brown: "Brown",
  orange: "Orange",
  amber: "Amber",
  green: "Green",
  teal: "Teal",
  sky: "Sky",
  blue: "Blue",
  purple: "Violet",
  pink: "Pink",
};

// CreatureCarousel picks a look (‹ ›, or a dot) and a colour; name, when given, sits under the
// creature.
export function CreatureCarousel({
  name,
  boxed = true,
  value,
  onChange,
  colour,
  onColour,
}: {
  name?: string;
  boxed?: boolean;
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
    <div
      className={`flex flex-col items-center gap-3.5 py-3.5 ${boxed ? "rounded-xl border border-line-2 bg-s1" : ""}`}
    >
      <div className="flex items-center gap-6">
        <Arrow label="Previous look" icon="chevronLeft" onClick={() => step(-1)} />
        <Creature look={value} colour={colour} size={96} />
        <Arrow label="Next look" icon="chevronRight" onClick={() => step(1)} />
      </div>
      {/* Its line stays while the name is empty, so the first letter moves nothing. */}
      {name !== undefined && (
        <span className="h-5.25 max-w-full truncate px-4 text-sm font-medium">{name.trim()}</span>
      )}
      <Segmented
        label="Creature"
        value={value}
        onChange={(look) => onChange(look as CreatureLook)}
        className="flex gap-1.5"
        choiceClass={(on) =>
          `motion-state relative size-2 rounded-full after:absolute after:-inset-1 ${on ? "bg-ink" : "bg-s4 hover:bg-ink-2"}`
        }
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
        className="flex gap-2.5"
        choiceClass={(on) => `motion-state size-6 rounded-full ${ring(on)}`}
        choices={botColours.map((c) => ({
          value: c,
          label: colourNames[c],
          content: (
            <span className="block size-full rounded-full" style={{ background: colourVars[c] }} />
          ),
        }))}
      />
    </div>
  );
}
