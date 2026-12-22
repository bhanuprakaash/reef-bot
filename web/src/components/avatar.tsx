import { Segmented } from "@/components/segmented";

// The owner's 12 avatars, in the order the picker shows them: a line icon in a bot colour on a
// circle of that colour over the ground.
const avatars = {
  shell: {
    colour: "text-bot-brown",
    d: "M12 20c-5.5 0-8.5-4.5-8.5-8.5a8.5 8.5 0 0 1 17 0c0 4-3 8.5-8.5 8.5zM12 20V5M12 20L7.2 6.6M12 20l4.8-13.4M12 20L4.3 9.4M12 20l7.7-10.6",
  },
  drop: {
    colour: "text-bot-orange",
    d: "M12 3s6.5 6.6 6.5 11a6.5 6.5 0 0 1-13 0C5.5 9.6 12 3 12 3zM9 14.5a3 3 0 0 0 2.2 2.8",
  },
  anchor: {
    colour: "text-bot-amber",
    d: "M12 22V8M5 12H2a10 10 0 0 0 20 0h-3M9 5a3 3 0 1 0 6 0a3 3 0 1 0-6 0",
  },
  lighthouse: {
    colour: "text-bot-green",
    d: "M9 21l1.5-12h3L15 21zM7 21h10M10.5 9V6h3v3M12 6V3.5M4.5 5.5l3 1.5M19.5 5.5l-3 1.5",
  },
  sailboat: {
    colour: "text-bot-teal",
    d: "M22 18H2a4 4 0 0 0 4 4h12a4 4 0 0 0 4-4zM21 14L10 2 3 14zM10 2v16",
  },
  waves: {
    colour: "text-bot-sky",
    d: "M2 7c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1M2 12.5c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1M2 18c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1",
  },
  sun: {
    colour: "text-bot-blue",
    d: "M8 12a4 4 0 1 0 8 0a4 4 0 1 0-8 0M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4",
  },
  moon: { colour: "text-bot-purple", d: "M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9z" },
  buoy: {
    colour: "text-bot-pink",
    d: "M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0M8 12a4 4 0 1 0 8 0a4 4 0 1 0-8 0M5.6 5.6l3.6 3.6M14.8 9.2l3.6-3.6M14.8 14.8l3.6 3.6M9.2 14.8l-3.6 3.6",
  },
  compass: {
    colour: "text-bot-brown",
    d: "M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0M16.2 7.8l-1.8 5.4a2 2 0 0 1-1.3 1.3l-5.3 1.7 1.8-5.4a2 2 0 0 1 1.3-1.3z",
  },
  gem: {
    colour: "text-bot-orange",
    d: "M6.5 3.5h11l3.5 5.5-9 11.5L3 9zM3 9h18M9.5 3.5 8 9l4 11.5L16 9l-1.5-5.5",
  },
  island: {
    colour: "text-bot-amber",
    d: "M3 19h18M6 19c1-3 3-4.5 6-4.5s5 1.5 6 4.5M12 14.5V7.5M12 7.5c-2-2.2-5-2.2-6.5 0M12 7.5c2-2.2 5-2.2 6.5 0",
  },
};

type AvatarName = keyof typeof avatars;

const names = Object.keys(avatars) as AvatarName[];

// What the owner's avatar shows as: a name that isn't one of the 12 is the shell.
export const avatarName = (name: string): AvatarName => names.find((n) => n === name) ?? "shell";

export function Avatar({ name, size }: { name: string; size: number }) {
  const { colour, d } = avatars[avatarName(name)];
  return (
    <span
      aria-hidden="true"
      data-avatar={avatarName(name)}
      className={`inline-flex flex-none items-center justify-center rounded-full ${colour}`}
      style={{
        width: size,
        height: size,
        background: "color-mix(in srgb, currentColor 22%, var(--color-s0))",
      }}
    >
      <svg
        aria-hidden="true"
        width={size / 2}
        height={size / 2}
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d={d} />
      </svg>
    </span>
  );
}

// Twelve avatars to pick from; the current one wears a ring in the dialog's colour and the ink.
export function AvatarPicker({ value, onPick }: { value: string; onPick: (name: string) => void }) {
  return (
    <Segmented
      label="Avatar"
      value={avatarName(value)}
      choices={names.map((n) => ({
        value: n,
        label: n,
        content: <Avatar name={n} size={32} />,
      }))}
      onChange={onPick}
      className="grid w-fit grid-cols-6 gap-2"
      choiceClass={(on) =>
        `rounded-full ${on ? "shadow-[0_0_0_2px_var(--color-s1),0_0_0_4px_var(--color-ink)]" : ""}`
      }
    />
  );
}
