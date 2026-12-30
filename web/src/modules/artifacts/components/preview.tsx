import { useQuery } from "@tanstack/react-query";
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import type { Artifact } from "@/api.gen";
import { ErrorBoundary } from "@/components/error-boundary";
import { Icon } from "@/components/icons";
import { MarkdownView } from "@/components/markdown-view";
import { artifactContentUrl, getArtifactText, getView } from "@/lib/api-client";
import { HtmlFrame } from "@/modules/artifacts/components/html-frame";
import { ViewDoc } from "@/modules/artifacts/components/view";
import { parseCsv } from "@/modules/artifacts/utils/csv";
import { kindIcon } from "@/utils/artifact";

// The most a card loads of a file it needs whole. A bigger one shows its tile.
const mostPage = 256 * 1024;
const mostImage = 5 * 1024 * 1024;

// The rows and columns of a CSV a card has room for.
const rowsShown = 5;
const columnsShown = 4;

// Preview is an artifact on its card, drawn small as its dialog draws it. Markdown, CSV and plain
// text come from the list's own peek; a page, a view or a picture is loaded once its card is on
// screen. A page's scripts never run here, since the owner hasn't opened it. What can't be drawn
// shows its type. It takes no clicks and no focus: the card around it is the link.
export function Preview({ botId, artifact }: { botId: number; artifact: Artifact }) {
  const box = useRef<HTMLSpanElement>(null);
  const [near, setNear] = useState(false);
  useEffect(() => {
    if (!box.current) return;
    const watch = new IntersectionObserver((seen) => setNear(seen.at(-1)?.isIntersecting ?? false));
    watch.observe(box.current);
    return () => watch.disconnect();
  }, []);
  const tile = <Tile artifact={artifact} />;
  return (
    <span
      ref={box}
      data-preview
      inert
      aria-hidden="true"
      className="pointer-events-none relative block h-30 flex-none overflow-hidden border-b border-line"
    >
      {/* A file that breaks its own drawing costs that card its preview, not the page. */}
      <ErrorBoundary key={artifact.updated} fallback={tile}>
        <Drawn botId={botId} artifact={artifact} near={near} tile={tile} />
      </ErrorBoundary>
    </span>
  );
}

function Drawn({
  botId,
  artifact: { name, kind, size, updated, peek },
  near,
  tile,
}: {
  botId: number;
  artifact: Artifact;
  near: boolean;
  tile: ReactNode;
}) {
  const page = kind === "html" && size > 0 && size <= mostPage;
  const text = useQuery({
    queryKey: ["artifact-preview", botId, name, updated],
    queryFn: () => getArtifactText(botId, name),
    enabled: page && near,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const view = useQuery({
    queryKey: ["artifact-preview-view", botId, name, updated],
    queryFn: () => getView(botId, name),
    enabled: kind === "view" && size <= mostPage && near,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const [broken, setBroken] = useState(false);
  const scripted = useMemo(() => text.data !== undefined && needsScripts(text.data), [text.data]);
  if (page && near && text.data !== undefined && !scripted)
    return (
      <span className="absolute top-0 left-0 block h-[250%] w-[250%] origin-top-left scale-40">
        <HtmlFrame html={text.data} title="Preview" still />
      </span>
    );
  if (near && view.data && !view.data.why)
    return (
      <div className="absolute top-0 left-0 h-[250%] w-[250%] origin-top-left scale-40 px-5 py-4">
        <ViewDoc botId={botId} view={view.data} mode="card" />
      </div>
    );
  if (kind === "markdown" && peek)
    return (
      <div className="w-[160%] origin-top-left scale-[.625] px-5 py-3">
        <MarkdownView text={peek} preview />
      </div>
    );
  if (kind === "csv" && peek) return <Table text={peek} />;
  // Only a plain text file has a peek among the other files.
  if (kind === "file" && peek)
    return (
      <pre className="px-3 py-2 font-mono text-xs break-words whitespace-pre-wrap">{peek}</pre>
    );
  const drawing = kind === "svg" && size <= mostPage;
  if ((drawing || (kind === "image" && size <= mostImage)) && !broken)
    return (
      <img
        // The address stays the same when the file changes, so its time tells the browser to reload.
        src={`${artifactContentUrl(botId, name)}?at=${updated}`}
        alt=""
        loading="lazy"
        decoding="async"
        onError={() => setBroken(true)}
        className={`size-full ${drawing ? "bg-white object-contain p-2" : "object-cover object-top"}`}
      />
    );
  return tile;
}

function needsScripts(html: string) {
  const { body } = new DOMParser().parseFromString(html, "text/html");
  if (body.querySelector("canvas")) return true;
  for (const el of body.querySelectorAll("script, style, noscript, template")) el.remove();
  return body.textContent?.trim() === "" && !body.querySelector("img, svg");
}

// Cells and rows have no id and never reorder.
function Table({ text }: { text: string }) {
  const [titles = [], ...rows] = parseCsv(text);
  const columns = titles.slice(0, columnsShown);
  const cell = "truncate border-b border-line px-2 py-1 text-left";
  return (
    <table className="w-full table-fixed border-collapse text-xs">
      <thead>
        <tr>
          {columns.map((t, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: see Table
            <th key={i} className={`${cell} font-medium text-ink-2`}>
              {t}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.slice(0, rowsShown).map((row, r) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: see Table
          <tr key={r}>
            {columns.map((_, i) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: see Table
              <td key={i} className={cell}>
                {row[i]}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Tile({ artifact: { name, kind } }: { artifact: Artifact }) {
  const dot = name.lastIndexOf(".");
  return (
    <span className="flex h-full flex-col items-center justify-center gap-1.5 text-ink-2">
      <Icon name={kindIcon(kind)} size={20} />
      <span className="max-w-[80%] truncate text-xs font-medium">
        {dot > 0 ? name.slice(dot + 1).toUpperCase() : "File"}
      </span>
    </span>
  );
}
