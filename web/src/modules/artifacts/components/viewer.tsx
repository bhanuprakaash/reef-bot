import { useQuery } from "@tanstack/react-query";
import type { ArtifactDetail } from "@/api.gen";
import { MarkdownView } from "@/components/markdown-view";
import { OpenFailed } from "@/components/open-failed";
import { artifactContentUrl, getArtifactText, getView, missing } from "@/lib/api-client";
import { CsvView } from "@/modules/artifacts/components/csv-view";
import { HtmlFrame } from "@/modules/artifacts/components/html-frame";
import { ShowInFinder } from "@/modules/artifacts/components/show-in-finder";
import { ViewDoc } from "@/modules/artifacts/components/view";
import { kindLabel, sizeLabel } from "@/utils/artifact";

const texts = ["markdown", "csv", "html"];

// useView is a .view.json artifact as the page draws it.
export const useView = (botId: number, name: string, version: string | undefined, on: boolean) =>
  useQuery({
    queryKey: ["artifact-view", botId, name, version],
    queryFn: () => getView(botId, name, version),
    enabled: on,
    gcTime: 0,
  });

// Viewer shows an artifact by its kind: as it is now, or as the change `version` made it. Images,
// SVGs and PDFs are shown from their address and never inline, so a script in one can't run as Reef.
export function Viewer({
  botId,
  artifact,
  version,
}: {
  botId: number;
  artifact: ArtifactDetail;
  version?: string;
}) {
  const { name, kind } = artifact;
  const url = artifactContentUrl(botId, name, version);
  const view = useView(botId, name, version, kind === "view");
  // A file that is no view shows why, then what it holds.
  const why = view.data?.why;
  const text = useQuery({
    queryKey: ["artifact-text", botId, name, version],
    queryFn: () => getArtifactText(botId, name, version),
    enabled: texts.includes(kind) || Boolean(why),
    gcTime: 0,
  });
  if (kind === "image" || kind === "svg")
    return <img src={url} alt={name} className="mx-auto max-h-full max-w-full object-contain" />;
  if (kind === "pdf") return <iframe title={name} src={url} className="size-full" />;
  if (!texts.includes(kind) && kind !== "view")
    return (
      <div className="flex max-w-80 flex-col gap-3 rounded-xl border border-line p-4">
        <span className="flex min-w-0 flex-col leading-snug">
          <span className="truncate font-mono text-13">{name}</span>
          <span className="text-xs text-ink-2">
            {kindLabel(kind)} · {sizeLabel(artifact.size)}
          </span>
        </span>
        <ShowInFinder botId={botId} name={name} full />
      </div>
    );
  const failed = [view, text].find((q) => q.error);
  if (failed)
    return (
      <div className="flex h-full">
        <OpenFailed
          name={name}
          trying={failed.isFetching}
          onRetry={missing(failed.error) ? undefined : failed.refetch}
        />
      </div>
    );
  if (kind === "view") {
    if (!view.data) return null;
    if (!why) return <ViewDoc botId={botId} view={view.data} />;
    return (
      <div className="flex flex-col gap-3">
        <p role="alert" className="text-13 text-del">
          {why}
        </p>
        {text.data !== undefined && (
          <pre className="rounded-lg bg-s1 p-3 font-mono text-xs break-words whitespace-pre-wrap text-ink-2">
            {text.data}
          </pre>
        )}
      </div>
    );
  }
  if (text.data === undefined) return null;
  if (kind === "markdown") return <MarkdownView text={text.data} />;
  if (kind === "csv") return <CsvView text={text.data} />;
  return <HtmlFrame html={text.data} />;
}
