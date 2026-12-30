import { useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import type { View, ViewBlock, ViewCell, ViewItem } from "@/api.gen";
import { MarkdownView } from "@/components/markdown-view";
import { OpenFailed } from "@/components/open-failed";
import { getArtifactText, missing } from "@/lib/api-client";
import { Chart } from "@/modules/artifacts/components/chart";
import { Flow } from "@/modules/artifacts/components/flow";
import { HtmlFrame } from "@/modules/artifacts/components/html-frame";
import { say } from "@/modules/artifacts/utils/numbers";

// Where a view is drawn other than its opened dialog: small on a card, or into the file of Export,
// which runs no script.
type Mode = "card" | "export" | undefined;

const fills: Record<string, string> = {
  good: "bg-ok-bg text-ok",
  warn: "bg-warn-bg text-warn",
  bad: "bg-del-bg text-del",
  info: "bg-kind-bg text-kind",
};
const grounds: Record<string, string> = {
  good: "bg-ok-bg",
  warn: "bg-warn-bg",
  bad: "bg-del-bg",
  info: "bg-kind-bg",
};
const inks: Record<string, string> = {
  good: "text-ok",
  warn: "text-warn",
  bad: "text-del",
  info: "text-kind",
};
// The entry still to come is a ring, so it differs from a done one by more than its colour.
const dots: Record<string, string> = {
  done: "bg-ok",
  now: "bg-bot-blue ring-3 ring-bot-blue/30",
  next: "border border-ink-3",
};

function Titled({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="min-w-0">
      {title && <h2 className="mb-2 font-medium">{title}</h2>}
      {children}
    </section>
  );
}

function Card({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="min-w-0 rounded-xl border border-line-2 bg-s1 p-4">
      {title && <h2 className="mb-3 text-13 font-medium text-ink-2">{title}</h2>}
      {children}
    </section>
  );
}

function Value({ cell }: { cell: ViewCell }) {
  if (cell.number !== undefined) return say(cell.number);
  if (!cell.tag) return cell.text;
  return (
    <span
      className={`inline-block rounded-md px-1.75 text-xs whitespace-nowrap ${fills[cell.tone ?? ""] ?? "bg-s3 text-ink-2"}`}
    >
      {cell.text}
    </span>
  );
}

// Columns, rows and cells have no id and never reorder.
function Table({ columns, rows }: { columns: string[]; rows: ViewCell[][] }) {
  const numbers = columns.map(
    (_, i) => rows.length > 0 && rows.every((row) => row[i].number !== undefined),
  );
  const cell = (i: number) =>
    `border-b border-line py-2 pr-3 align-top last:pr-0 ${numbers[i] ? "text-right whitespace-nowrap tabular-nums" : "text-left"}`;
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-13 [overflow-wrap:normal]">
        <thead>
          <tr>
            {columns.map((column, i) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: see Table
              <th key={i} className={`${cell(i)} font-medium text-ink-2`}>
                {column}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, r) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: see Table
            <tr key={r}>
              {row.map((value, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: see Table
                <td key={i} className={cell(i)}>
                  <Value cell={value} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Stats({ items }: { items: ViewItem[] }) {
  return (
    <div className="grid grid-cols-[repeat(auto-fit,minmax(150px,1fr))] gap-3">
      {items.map((item, i) => (
        <div
          // biome-ignore lint/suspicious/noArrayIndexKey: figures have no id and never reorder
          key={i}
          className="min-w-0 rounded-xl border border-line-2 bg-s1 p-4 [overflow-wrap:anywhere]"
        >
          <p className="text-13 text-ink-2">{item.title}</p>
          <p className={`text-2xl font-medium ${item.note ? "" : (inks[item.tone ?? ""] ?? "")}`}>
            {item.value && <Value cell={item.value} />}
          </p>
          {item.note && (
            <p className={`text-xs ${inks[item.tone ?? ""] ?? "text-ink-3"}`}>{item.note}</p>
          )}
        </div>
      ))}
    </div>
  );
}

function Timeline({ items, mode }: { items: ViewItem[]; mode: Mode }) {
  return (
    <ol>
      {items.map((item, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: entries have no id and never reorder
        <li key={i} className="group relative pb-3.5 pl-5.5 last:pb-0">
          <span
            className={`absolute top-1.5 left-0.75 size-2 rounded-full ${dots[item.state || "next"]}`}
          />
          <span className="absolute top-5 -bottom-1 left-1.5 w-px bg-line-2 group-last:hidden" />
          <p className="text-xs text-ink-3">
            {item.when}
            {item.state && <span className="sr-only">, {item.state}</span>}
          </p>
          <p>{item.title}</p>
          {item.text && (
            <div className="text-ink-2">
              <MarkdownView text={item.text} preview={mode === "card"} />
            </div>
          )}
        </li>
      ))}
    </ol>
  );
}

// A file with no script shows every step.
function Steps({ items, mode }: { items: ViewItem[]; mode: Mode }) {
  const [picked, pick] = useState(0);
  const at = Math.min(picked, items.length - 1);
  if (mode === "export")
    return (
      <ol className="flex flex-col gap-4">
        {items.map((item, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: steps have no id and never reorder
          <li key={i}>
            <p className="mb-1 font-medium">
              {i + 1}. {item.title}
            </p>
            <MarkdownView text={item.text ?? ""} />
          </li>
        ))}
      </ol>
    );
  return (
    <>
      <div className="mb-3 flex flex-wrap gap-2">
        {items.map((item, i) => (
          <button
            // biome-ignore lint/suspicious/noArrayIndexKey: steps have no id and never reorder
            key={i}
            type="button"
            aria-current={i === at ? "step" : undefined}
            onClick={() => pick(i)}
            className={`motion-state rounded-lg px-3 py-1 text-13 ${i === at ? "bg-ink text-on-light" : "bg-s3 hover:bg-s4"}`}
          >
            {i + 1}. {item.title}
          </button>
        ))}
      </div>
      <MarkdownView text={items[at]?.text ?? ""} preview={mode === "card"} />
    </>
  );
}

// Sealed is an .html artifact inside the view, run as it is when opened alone.
function Sealed({ botId, file, block }: { botId: number; file: string; block: ViewBlock }) {
  const html = useQuery({
    queryKey: ["artifact-text", botId, file, undefined],
    queryFn: () => getArtifactText(botId, file),
    gcTime: 0,
  });
  if (html.error)
    return (
      <OpenFailed
        name={file}
        trying={html.isFetching}
        onRetry={missing(html.error) ? undefined : html.refetch}
      />
    );
  return (
    <div
      className="-mx-4 -mb-4 overflow-hidden rounded-b-xl"
      style={{ height: block.height || 360 }}
    >
      {html.data !== undefined && <HtmlFrame html={html.data} title={block.title || file} />}
    </div>
  );
}

// A page block runs its file only in the opened dialog: a card only names it.
function Page({ botId, block, mode }: { botId: number; block: ViewBlock; mode: Mode }) {
  const file = block.file ?? "";
  const title = block.title || file;
  if (mode === "export")
    return (
      <p className="rounded-xl border border-line-2 bg-s1 p-4">
        {title}: open {file} in Reef to use it.
      </p>
    );
  return (
    <Card title={title}>
      {mode === "card" ? (
        <p className="text-13 text-ink-2">Open to use.</p>
      ) : (
        <Sealed botId={botId} file={file} block={block} />
      )}
    </Card>
  );
}

function Drawn({ botId, block, mode }: { botId: number; block: ViewBlock; mode: Mode }) {
  const { title, items = [] } = block;
  switch (block.type) {
    case "text":
      return (
        <Titled title={title}>
          <div className="max-w-170">
            <MarkdownView text={block.text ?? ""} preview={mode === "card"} />
          </div>
        </Titled>
      );
    case "stats":
      return (
        <Titled title={title}>
          <Stats items={items} />
        </Titled>
      );
    case "chart":
      return (
        <Card title={title}>
          <Chart
            kind={block.kind ?? ""}
            name={title || (block.series ?? []).map((s) => s.name).join(", ")}
            unit={block.unit ?? ""}
            labels={block.labels ?? []}
            series={block.series ?? []}
            still={mode === "export"}
          />
        </Card>
      );
    case "table":
      return (
        <Card title={title}>
          <Table columns={block.columns ?? []} rows={block.rows ?? []} />
        </Card>
      );
    case "timeline":
      return (
        <Card title={title}>
          <Timeline items={items} mode={mode} />
        </Card>
      );
    case "callout":
      return (
        <div className={`rounded-xl px-4 py-3 ${grounds[block.tone || "info"]}`}>
          {title && <p className="font-medium">{title}</p>}
          {block.text && <MarkdownView text={block.text} preview={mode === "card"} />}
        </div>
      );
    case "steps":
      return (
        <Card title={title}>
          <Steps items={items} mode={mode} />
        </Card>
      );
    case "flow":
      return (
        <Card title={title}>
          <Flow title={title} nodes={block.nodes ?? []} edges={block.edges ?? []} />
        </Card>
      );
    case "row":
      return (
        <Titled title={title}>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(300px,100%),1fr))] gap-3">
            <Blocks botId={botId} blocks={block.blocks ?? []} mode={mode} />
          </div>
        </Titled>
      );
    case "page":
      return <Page botId={botId} block={block} mode={mode} />;
    default:
      return (
        <p
          role="note"
          className="rounded-xl border border-dashed border-line-3 px-4 py-3 text-13 text-ink-2"
        >
          This part can't be shown. {block.why}
        </p>
      );
  }
}

function Blocks({ botId, blocks, mode }: { botId: number; blocks: ViewBlock[]; mode: Mode }) {
  return blocks.map((block, i) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: blocks have no id and never reorder
    <Drawn key={i} botId={botId} block={block} mode={mode} />
  ));
}

// ViewDoc draws a view with Reef's own parts, in this window: a view is data, so it needs no frame.
export function ViewDoc({ botId, view, mode }: { botId: number; view: View; mode?: Mode }) {
  return (
    <div className="mx-auto flex max-w-240 flex-col gap-3 text-sm leading-relaxed">
      <header className="mb-2">
        <h1 className="text-2xl font-medium">{view.title}</h1>
        {view.sub && <p className="text-ink-2">{view.sub}</p>}
      </header>
      <Blocks botId={botId} blocks={view.blocks} mode={mode} />
    </div>
  );
}
