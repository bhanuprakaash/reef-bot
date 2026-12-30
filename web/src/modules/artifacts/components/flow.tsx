import { useId } from "react";
import type { ViewEdge, ViewNode } from "@/api.gen";
import { textWidth, wrap } from "@/modules/artifacts/utils/wrap";

const box = { w: 132, h: 58 };
const between = { x: 72, y: 22 };
const lane = 16;

const tones: Record<string, string> = {
  good: "stroke-ok",
  warn: "stroke-warn",
  bad: "stroke-del",
  info: "stroke-kind",
};

// columns puts each node one column after the last node that leads to it. An edge that closes a loop
// is a back edge and moves nothing.
function columns(nodes: ViewNode[], edges: ViewEdge[]) {
  const back = new Set<ViewEdge>();
  const open = new Set<string>();
  const seen = new Set<string>();
  const walk = (id: string) => {
    if (seen.has(id)) return;
    seen.add(id);
    open.add(id);
    for (const e of edges) {
      if (e.from !== id) continue;
      if (open.has(e.to)) back.add(e);
      else walk(e.to);
    }
    open.delete(id);
  };
  for (const n of nodes) walk(n.id);
  const column = new Map(nodes.map((n) => [n.id, 0]));
  for (let pass = 1; pass < nodes.length; pass++)
    for (const e of edges)
      if (!back.has(e))
        column.set(e.to, Math.max(column.get(e.to) ?? 0, (column.get(e.from) ?? 0) + 1));
  return { column, back };
}

type Point = { x: number; y: number };

const curve = (a: Point, b: Point) => {
  const mid = (a.x + b.x) / 2;
  return `C${mid} ${a.y} ${mid} ${b.y} ${b.x} ${b.y}`;
};

// layout places the boxes left to right, draws each edge's way and finds room for its words.
function layout(nodes: ViewNode[], edges: ViewEdge[]) {
  const { column, back } = columns(nodes, edges);
  const stacks: (string | number)[][] = [];
  const put = (i: number, what: string | number) => {
    stacks[i] ??= [];
    stacks[i].push(what);
  };
  for (const n of nodes) put(column.get(n.id) ?? 0, n.id);
  // An edge that passes a column keeps a free place in it, so no box hides it.
  const passing = edges.map((e, k) => {
    const places: string[] = [];
    if (!back.has(e))
      for (let i = (column.get(e.from) ?? 0) + 1; i < (column.get(e.to) ?? 0); i++) {
        put(i, k);
        places.push(`${k} ${i}`);
      }
    return places;
  });
  const side = back.size > 0 ? lane : 1;
  const tallest = Math.max(1, ...stacks.map((s) => s.length));
  const inner = tallest * (box.h + between.y) - between.y;
  const places = new Map<string, Point>();
  const free = new Map<string, Point>();
  stacks.forEach((stack, i) => {
    const from = (inner - (stack.length * (box.h + between.y) - between.y)) / 2;
    stack.forEach((what, row) => {
      const at = { x: side + i * (box.w + between.x), y: 1 + from + row * (box.h + between.y) };
      if (typeof what === "string") places.set(what, at);
      else free.set(`${what} ${i}`, at);
    });
  });
  const width = stacks.length * (box.w + between.x) - between.x + 2 * side;
  const words: { at: Point; wide: number; text: string; full: string }[] = [];
  let lanes = 0;
  let low = inner + 2;
  const paths = edges.map((e, k) => {
    const p = places.get(e.from) ?? { x: 0, y: 0 };
    const q = places.get(e.to) ?? { x: 0, y: 0 };
    const start = { x: p.x + box.w, y: p.y + box.h / 2 };
    const end = { x: q.x - 3, y: q.y + box.h / 2 };
    let d = `M${start.x} ${start.y}`;
    let at: Point;
    let room = between.x - 8;
    if (back.has(e)) {
      // Back edges run under everything, each in its own lane, and only between columns.
      const under = inner + lane + lanes++ * lane;
      const [out, into] = [start.x + lane - 4, q.x - lane + 4];
      d += `H${out}V${under}H${into}V${end.y}H${end.x}`;
      low = Math.max(low, under + 4);
      room = Math.max(room, Math.abs(out - into) - 8);
      at = { x: (out + into) / 2, y: under - 4 };
    } else {
      let from = start;
      let first: Point | undefined;
      for (const id of passing[k]) {
        const slot = free.get(id) ?? { x: 0, y: 0 };
        const into = { x: slot.x, y: slot.y + box.h / 2 };
        d += `${curve(from, into)}H${slot.x + box.w}`;
        first ??= into;
        from = { x: slot.x + box.w, y: into.y };
      }
      d += curve(from, end);
      const next = first ?? end;
      at = { x: (start.x + next.x) / 2, y: (start.y + next.y) / 2 - 6 };
    }
    if (e.label) {
      const text = wrap(e.label, room, 1, (s) => textWidth(s, 11))[0] ?? "";
      const wide = textWidth(text, 11);
      // Words that would cover others move down a line.
      while (
        words.some(
          (o) => Math.abs(o.at.x - at.x) < (o.wide + wide) / 2 + 4 && Math.abs(o.at.y - at.y) < 13,
        )
      )
        at = { x: at.x, y: at.y + 13 };
      words.push({ at, wide, text, full: e.label });
      low = Math.max(low, at.y + 4);
    }
    return d;
  });
  return { places, paths, words, width, height: low };
}

// Flow draws a view's boxes and arrows as Reef's own SVG, left to right. A wide one scrolls rather
// than shrink its words out of reading.
export function Flow({
  title,
  nodes,
  edges,
}: {
  title?: string;
  nodes: ViewNode[];
  edges: ViewEdge[];
}) {
  const tip = useId();
  const { places, paths, words, width, height } = layout(nodes, edges);
  const label = new Map(nodes.map((n) => [n.id, n.label]));
  const said = edges.length
    ? edges.map((e) => `${label.get(e.from)} to ${label.get(e.to)}${e.label ? `, ${e.label}` : ""}`)
    : nodes.map((n) => n.label);
  return (
    <div className="overflow-x-auto">
      <svg
        viewBox={`0 0 ${width} ${height}`}
        className="mx-auto block h-auto w-full"
        style={{ maxWidth: width, minWidth: width * 0.6 }}
        role="img"
        aria-label={`${title || "Flow"}: ${said.join("; ")}`}
      >
        <defs>
          <marker
            id={tip}
            viewBox="0 0 8 8"
            refX="7"
            refY="4"
            markerWidth="7"
            markerHeight="7"
            orient="auto"
          >
            <path d="M1 1l6 3-6 3" fill="none" strokeWidth="1.3" className="stroke-ink-3" />
          </marker>
        </defs>
        {paths.map((d, k) => (
          <path
            // biome-ignore lint/suspicious/noArrayIndexKey: edges have no id and never reorder
            key={k}
            d={d}
            fill="none"
            strokeWidth="1.3"
            markerEnd={`url(#${tip})`}
            className="stroke-ink-3"
          />
        ))}
        {nodes.map((n) => {
          const at = places.get(n.id) ?? { x: 0, y: 0 };
          const room = box.w - 16;
          const lines = wrap(n.label, room, 2, (s) => textWidth(s, 13));
          const note = n.note ? wrap(n.note, room, 1, (s) => textWidth(s, 11))[0] : undefined;
          const cut = lines.join(" ") !== n.label.trim() || note !== n.note?.trim();
          const from = at.y + (box.h - (lines.length + (note ? 1 : 0)) * 15) / 2 + 12;
          const mid = at.x + box.w / 2;
          return (
            <g key={n.id}>
              {cut && <title>{[n.label, n.note].filter(Boolean).join(". ")}</title>}
              <rect
                x={at.x}
                y={at.y}
                width={box.w}
                height={box.h}
                rx="10"
                className={`fill-s2 ${tones[n.tone ?? ""] ?? "stroke-s4"}`}
              />
              {lines.map((line, i) => (
                <text
                  // biome-ignore lint/suspicious/noArrayIndexKey: lines of one label
                  key={i}
                  x={mid}
                  y={from + i * 15}
                  textAnchor="middle"
                  className="fill-ink text-13"
                >
                  {line}
                </text>
              ))}
              {note && (
                <text
                  x={mid}
                  y={from + lines.length * 15}
                  textAnchor="middle"
                  fontSize="11"
                  className="fill-ink-3"
                >
                  {note}
                </text>
              )}
            </g>
          );
        })}
        {words.map((word, k) => (
          <text
            // biome-ignore lint/suspicious/noArrayIndexKey: edges have no id and never reorder
            key={k}
            x={word.at.x}
            y={word.at.y}
            textAnchor="middle"
            fontSize="11"
            strokeWidth="4"
            paintOrder="stroke"
            className="fill-ink-2 stroke-s1"
          >
            {word.text}
            {word.text !== word.full && <title>{word.full}</title>}
          </text>
        ))}
      </svg>
    </div>
  );
}
