import { useQuery } from "@tanstack/react-query";
import type { ArtifactDetail } from "@/api.gen";
import { OpenFailed } from "@/components/open-failed";
import { artifactContentUrl, getArtifactText, missing } from "@/lib/api-client";
import { CsvView } from "@/modules/artifacts/components/csv-view";
import { HtmlFrame } from "@/modules/artifacts/components/html-frame";
import { MarkdownView } from "@/modules/artifacts/components/markdown-view";
import { ShowInFinder } from "@/modules/artifacts/components/show-in-finder";
import { kindLabel, sizeLabel } from "@/utils/artifact";

const texts = ["markdown", "csv", "html"];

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
  const text = useQuery({
    queryKey: ["artifact-text", botId, name, version],
    queryFn: () => getArtifactText(botId, name, version),
    enabled: texts.includes(kind),
    gcTime: 0,
  });
  if (kind === "image" || kind === "svg")
    return <img src={url} alt={name} className="mx-auto max-h-full max-w-full object-contain" />;
  if (kind === "pdf") return <iframe title={name} src={url} className="size-full" />;
  if (!texts.includes(kind))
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
  if (text.error)
    return (
      <div className="flex h-full">
        <OpenFailed
          name={name}
          trying={text.isFetching}
          onRetry={missing(text.error) ? undefined : text.refetch}
        />
      </div>
    );
  if (text.data === undefined) return null;
  if (kind === "markdown") return <MarkdownView text={text.data} />;
  if (kind === "csv") return <CsvView text={text.data} />;
  return <HtmlFrame html={text.data} />;
}
