import { type KeyboardEvent, type PointerEvent, useLayoutEffect, useRef, useState } from "react";
import type { ViewSeries } from "@/api.gen";
import { say, short, ticks } from "@/modules/artifacts/utils/numbers";
import { textWidth, wrap } from "@/modules/artifacts/utils/wrap";

// A series keeps its colour by its place. Reef reads at most six series, and six slices.
const fills = [
  "fill-chart-1",
  "fill-chart-2",
  "fill-chart-3",
  "fill-chart-4",
  "fill-chart-5",
  "fill-chart-6",
];
const strokes = [
  "stroke-chart-1",
  "stroke-chart-2",
  "stroke-chart-3",
  "stroke-chart-4",
  "stroke-chart-5",
  "stroke-chart-6",
];
const swatches = [
  "bg-chart-1",
  "bg-chart-2",
  "bg-chart-3",
  "bg-chart-4",
  "bg-chart-5",
  "bg-chart-6",
];

const height = 220;
const top = 10;
const bottom = 26;

// useReadout is which label or slice is being read, pointed at or picked with the arrow keys; -1 for
// none. reading goes on the element that takes the focus.
function useReadout(count: number) {
  const [at, setAt] = useState(-1);
  const pick = (i: number) => setAt(Math.max(0, Math.min(count - 1, i)));
  const reading = {
    role: "application",
    tabIndex: 0,
    onFocus: () => setAt((i) => Math.max(i, 0)),
    onBlur: () => setAt(-1),
    onPointerLeave: () => setAt(-1),
    onKeyDown: (e: KeyboardEvent) => {
      const to = { ArrowLeft: at - 1, ArrowRight: at + 1, Home: 0, End: count - 1 }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      pick(to);
    },
  } as const;
  return { at: at < count ? at : -1, pick, reading };
}

type Data = {
  name: string;
  unit: string;
  labels: string[];
  series: ViewSeries[];
  // still is a chart with no readout, for a page that runs no script.
  still?: boolean;
};

// Numbers is a chart's numbers as a table: for a screen reader, and in view where nothing can be
// pointed at. Labels and names may repeat and never reorder.
function Numbers({ name, unit, labels, series, shown }: Data & { shown?: boolean }) {
  const cell = "border-b border-line px-2 py-1 text-right font-normal tabular-nums first:text-left";
  return (
    <div className={shown ? "mt-3 overflow-x-auto" : "sr-only"}>
      <table className="w-full border-collapse text-xs">
        <caption className="sr-only">{name}</caption>
        <thead>
          <tr className="text-ink-2">
            <td className={cell} />
            {series.map((s, k) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
              <th key={k} scope="col" className={cell}>
                {s.name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {labels.map((label, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
            <tr key={i}>
              <th scope="row" className={`${cell} text-ink-2`}>
                {label}
              </th>
              {series.map((s, k) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
                <td key={k} className={cell}>
                  {say(s.values[i], unit)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// A bar is square where it starts and, at the end that carries the number, rounded.
function barPath(x: number, y: number, w: number, h: number, end: "up" | "down" | "none") {
  const r = end === "none" ? 0 : Math.min(4, w / 2, h);
  if (end === "down")
    return `M${x} ${y}h${w}v${h - r}q0 ${r} ${-r} ${r}h${2 * r - w}q${-r} 0 ${-r} ${-r}z`;
  return `M${x} ${y + h}v${r - h}q0 ${-r} ${r} ${-r}h${w - 2 * r}q${r} 0 ${r} ${r}v${h - r}z`;
}

// Plot is a line, bar or stacked chart, drawn at the width it has.
function Plot({ kind, still, ...data }: Data & { kind: string }) {
  const { name, unit, labels, series } = data;
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(560);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const read = () => el.clientWidth && setWidth(el.clientWidth);
    read();
    const watch = new ResizeObserver(read);
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  const { at, pick, reading } = useReadout(labels.length);
  const line = kind === "line";
  const stacked = kind === "stacked";

  // Where each value's mark starts and ends. Stacked values pile up from 0, negative ones below it.
  const spans = labels.map((_, i) => {
    let [over, under] = [0, 0];
    return series.map((s) => {
      const value = s.values[i];
      const from = !stacked ? 0 : value < 0 ? under : over;
      if (value < 0) under += value;
      else over += value;
      return { value, from, to: from + value };
    });
  });
  const ends = spans.flat().map((s) => s.to);
  const marks = ticks(Math.min(0, ...ends), Math.max(0, ...ends), ends.every(Number.isInteger));
  const [low, high] = [marks[0], marks[marks.length - 1]];
  const big = Math.max(-low, high) >= 10_000;
  // The room beside the marks' own width also holds the wider font an exported file falls back to.
  const left = Math.max(24, ...marks.map((m) => textWidth(short(m, unit, big), 12) + 16));
  const right = 20;
  const w = Math.max(width - left - right, 1);
  const h = height - top - bottom;
  const y = (v: number) => top + h - ((v - low) / (high - low)) * h;
  const band = w / Math.max(labels.length, 1);
  const x = (i: number) => left + band * (i + 0.5);

  // Every label when they fit, else every second, third and so on, each cut to the room it has.
  const measure = (s: string) => textWidth(s, 12);
  const widest = Math.max(0, ...labels.map(measure));
  const every = Math.max(1, Math.ceil(Math.min(widest + 8, 64) / band));

  // Bars of one label stand side by side, 2px apart while there is room for that.
  const side = stacked ? 1 : series.length;
  const group = Math.min(band * 0.75, side * 26 - 2);
  const gap = group / side >= 4 ? 2 : 0;
  const thick = Math.min(24, Math.max((group - gap * (side - 1)) / side, 0.5));
  const start = (i: number, k: number) =>
    x(i) - (side * thick + (side - 1) * gap) / 2 + (stacked ? 0 : k * (thick + gap));

  const point = (e: PointerEvent) => {
    const px = e.clientX - e.currentTarget.getBoundingClientRect().left;
    pick(Math.floor((px - left) / band));
  };
  const dot = (i: number, k: number, value: number) => (
    <circle
      key={`${i}-${k}`}
      cx={x(i)}
      cy={y(value)}
      r="4"
      strokeWidth="2"
      className={`${fills[k]} stroke-s1`}
    />
  );
  return (
    <>
      {series.length > 1 && (
        <ul className="mb-2 flex flex-wrap gap-x-3.5 gap-y-1 text-xs text-ink-2">
          {series.map((s, k) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
            <li key={k} className="flex min-w-0 items-center gap-1.5">
              <span
                className={`flex-none ${line ? "h-0.5 w-3" : "size-2 rounded-xs"} ${swatches[k]}`}
              />
              <span className="[overflow-wrap:anywhere]">{s.name}</span>
            </li>
          ))}
        </ul>
      )}
      <div
        ref={box}
        {...(still ? {} : { ...reading, onPointerMove: point, "aria-label": name })}
        className="relative rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
      >
        <svg
          viewBox={`0 0 ${width} ${height}`}
          className="block h-auto w-full"
          role="img"
          aria-label={name}
        >
          {marks.map((m) => (
            <g key={m}>
              <line
                x1={left}
                x2={width - right}
                y1={y(m)}
                y2={y(m)}
                className={m === 0 ? "stroke-line-3" : "stroke-line"}
              />
              <text x={left - 8} y={y(m) + 4} textAnchor="end" className="fill-ink-3 text-xs">
                {short(m, unit, big)}
              </text>
            </g>
          ))}
          {labels.map((label, i) => {
            if (i % every !== 0) return null;
            const cut = wrap(label, every * band - 8, 1, measure)[0] ?? "";
            const half = measure(cut) / 2;
            return (
              <text
                // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
                key={i}
                x={Math.max(half, Math.min(x(i), width - half))}
                y={height - 6}
                textAnchor="middle"
                className="fill-ink-3 text-xs"
              >
                {cut}
                {cut !== label && <title>{label}</title>}
              </text>
            );
          })}
          {line && at >= 0 && (
            <line x1={x(at)} x2={x(at)} y1={top} y2={top + h} className="stroke-line-3" />
          )}
          {line
            ? series.map((s, k) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
                <g key={k}>
                  <polyline
                    points={s.values.map((v, i) => `${x(i)},${y(v)}`).join(" ")}
                    fill="none"
                    strokeWidth="2"
                    strokeLinejoin="round"
                    strokeLinecap="round"
                    className={strokes[k]}
                  />
                  {s.values.length === 1 && dot(0, k, s.values[0])}
                  {at >= 0 && dot(at, k, s.values[at])}
                </g>
              ))
            : spans.map((marksOfLabel, i) =>
                marksOfLabel.map(({ value, from, to }, k) => {
                  if (value === 0) return null;
                  // Only the last piece of a stack carries its end; 2px of card part the pieces.
                  const inner =
                    stacked &&
                    marksOfLabel.slice(k + 1).some((m) => Math.sign(m.value) === Math.sign(value));
                  const lift = from === 0 ? 0 : 2;
                  const tall = Math.max(Math.abs(y(from) - y(to)) - lift, 1);
                  const edge = value > 0 ? y(to) : y(from) + lift;
                  return (
                    <path
                      // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
                      key={`${i}-${k}`}
                      d={barPath(
                        start(i, k),
                        edge,
                        thick,
                        tall,
                        inner ? "none" : value > 0 ? "up" : "down",
                      )}
                      className={`${fills[k]} ${at >= 0 && at !== i ? "opacity-45" : ""}`}
                    />
                  );
                }),
              )}
        </svg>
        <div aria-live="polite">
          {at >= 0 && (
            <div
              className="pointer-events-none absolute top-1 max-w-[45%] rounded-lg bg-s3 px-2.5 py-1.5 text-xs"
              style={x(at) > width / 2 ? { right: width - x(at) + 12 } : { left: x(at) + 12 }}
            >
              <p className="truncate text-ink-2">{labels[at]}</p>
              {series.map((s, k) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
                <p key={k} className="flex items-center gap-1.5">
                  <span className={`h-0.5 w-3 flex-none ${swatches[k]}`} />
                  <span className="font-medium whitespace-nowrap">{say(s.values[at], unit)}</span>
                  <span className="truncate text-ink-2">{s.name}</span>
                </p>
              ))}
            </div>
          )}
        </div>
      </div>
      <Numbers {...data} shown={still} />
    </>
  );
}

// Donut is one series as parts of a ring, its total in the middle and every value in its legend.
function Donut({ still, ...data }: Data) {
  const { name, unit, labels, series } = data;
  const values = series[0]?.values ?? [];
  const total = values.reduce((a, b) => a + b, 0);
  const { at, pick, reading } = useReadout(values.length);
  const radius = 70;
  const round = 2 * Math.PI * radius;
  const parted = values.filter((v) => v > 0).length > 1 ? 2 : 0;
  const middle = short(at >= 0 ? values[at] : total, unit);
  const caption = at >= 0 ? labels[at] : "Total";
  const cut = wrap(caption, 100, 1, (s) => textWidth(s, 12))[0] ?? "";
  let before = 0;
  return (
    <div className="flex min-h-55 flex-wrap items-center justify-center gap-6">
      <div
        {...(still ? {} : { ...reading, "aria-label": name })}
        className="flex-none rounded-full focus-visible:outline-2 focus-visible:outline-ink"
      >
        <svg viewBox="0 0 180 180" className="size-42.5" role="img" aria-label={name}>
          {values.map((value, i) => {
            const part = (value / total) * round;
            const offset = -before;
            before += part;
            if (value <= 0) return null;
            return (
              <circle
                // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
                key={i}
                cx="90"
                cy="90"
                r={radius}
                fill="none"
                strokeWidth="22"
                strokeDasharray={`${Math.max(part - parted, 1)} ${round}`}
                strokeDashoffset={offset}
                transform="rotate(-90 90 90)"
                onPointerEnter={() => pick(i)}
                className={`${strokes[i]} ${at >= 0 && at !== i ? "opacity-45" : ""}`}
              />
            );
          })}
          <text
            x="90"
            y="92"
            textAnchor="middle"
            fontSize={Math.min(22, (22 * 108) / textWidth(middle, 22))}
            className="fill-ink font-medium"
          >
            {middle}
          </text>
          <text x="90" y="110" textAnchor="middle" className="fill-ink-3 text-xs">
            {cut}
            {cut !== caption && <title>{caption}</title>}
          </text>
        </svg>
      </div>
      <ul className="flex min-w-0 flex-col gap-1 text-13">
        {labels.map((label, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: see Numbers
          <li key={i} className={`flex items-baseline gap-2 ${at === i ? "text-ink" : ""}`}>
            <span className={`size-2 flex-none rounded-xs ${swatches[i]}`} />
            <span className="min-w-0 text-ink-2 [overflow-wrap:anywhere]">{label}</span>
            <span className="ml-auto pl-3 whitespace-nowrap tabular-nums">
              {say(values[i], unit)}
            </span>
          </li>
        ))}
      </ul>
      <p aria-live="polite" className="sr-only">
        {at >= 0 && `${labels[at]}: ${say(values[at], unit)}`}
      </p>
      <Numbers {...data} />
    </div>
  );
}

// Chart draws a view's numbers as Reef's own SVG: no library, sharp on a card, and no script of the
// file's.
export function Chart({ kind, ...data }: Data & { kind: string }) {
  return kind === "donut" ? <Donut {...data} /> : <Plot kind={kind} {...data} />;
}
