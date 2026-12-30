// ticks are round numbers that cover min to max, whole ones when whole is set.
export function ticks(min: number, max: number, whole: boolean): number[] {
  const rough = (max - min || 1) / 4;
  const power = 10 ** Math.floor(Math.log10(rough));
  const steps = [1, 2, 2.5, 5].map((m) => m * power);
  const step = steps.find((s) => s >= rough && (!whole || Number.isInteger(s))) ?? 10 * power;
  const from = Math.floor(min / step);
  const to = Math.max(Math.ceil(max / step), from + 1);
  // toPrecision drops a float's tail: 3 × 0.1 is 0.3.
  return Array.from({ length: to - from + 1 }, (_, i) => +((from + i) * step).toPrecision(12));
}

// min2 leaves four digits as they are: 2026 may be a year.
const full = new Intl.NumberFormat("en-US", { maximumFractionDigits: 10, useGrouping: "min2" });
const compact = new Intl.NumberFormat("en-US", {
  notation: "compact",
  maximumFractionDigits: 2,
});

// "$" goes before a number and after its minus sign, "%" right after it, a word such as "GB" or
// "$ a month" after a space.
const withUnit = (text: string, unit: string) => {
  if (!unit || unit === "%") return text + unit;
  if (!/^[A-Z]{0,3}\p{Sc}$/u.test(unit)) return `${text} ${unit}`;
  return text.startsWith("-") ? `-${unit}${text.slice(1)}` : unit + text;
};

// say is a number in full, with its unit: "$12,400".
export const say = (n: number, unit = "") => withUnit(full.format(n), unit);

// short is a number where room is tight: in full under 10,000, else "$12.4K". An axis passes big, so
// that all its marks are written one way.
export const short = (n: number, unit = "", big = Math.abs(n) >= 10_000) =>
  withUnit((big ? compact : full).format(n), unit);
