import type { BotColour } from "@/components/creature";

// The nine colours as RGB, the same as the --color-bot-* tokens in index.css (profile.2 checks it).
const colours: Record<BotColour, Rgb> = {
  brown: [169, 118, 79],
  orange: [242, 107, 46],
  amber: [240, 161, 50],
  green: [87, 194, 120],
  teal: [66, 184, 168],
  sky: [79, 179, 232],
  blue: [63, 131, 248],
  purple: [143, 92, 245],
  pink: [236, 79, 154],
};

type Rgb = [number, number, number];

const ground: Rgb = [19, 19, 19];
// A channel that lands halfway goes to the even number, as the design's numbers do.
const round = (v: number) => (v % 1 === 0.5 ? 2 * Math.round(v / 2) : Math.round(v));
const each = (c: Rgb, f: (v: number, i: number) => number) =>
  c.map((v, i) => round(f(v, i))) as Rgb;
const mix = (c: Rgb, t: number) => each(c, (v, i) => v * t + ground[i] * (1 - t));
const lift = (c: Rgb, k: number) => each(c, (v) => v + (255 - v) * k);
const css = (c: Rgb, alpha = 1) => `rgba(${c.join(", ")}, ${alpha})`;

// coverBackground is the profile cover for a bot's colour: two soft glows over a diagonal wash of
// the colour into the ground. It is computed whenever it is drawn and stored nowhere.
export function coverBackground(colour: BotColour): string {
  const c = colours[colour];
  return [
    `radial-gradient(60% 140% at 15% 0%, ${css(lift(c, 0.25), 0.3)} 0%, transparent 65%)`,
    `radial-gradient(55% 130% at 90% 100%, ${css(lift(c, 0.1), 0.14)} 0%, transparent 65%)`,
    `linear-gradient(115deg, ${css(mix(c, 0.34))} 0%, ${css(mix(c, 0.2))} 50%, ${css(mix(c, 0.08))} 100%)`,
  ].join(", ");
}
