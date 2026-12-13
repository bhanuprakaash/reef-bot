import type { IconName } from "@/components/icons";

const kinds: Record<string, string> = {
  markdown: "Markdown",
  image: "Image",
  svg: "SVG",
  csv: "CSV",
  pdf: "PDF",
  html: "HTML",
};

// kindLabel is an artifact's kind in words: "Markdown", "HTML"; any other file is a "File".
export const kindLabel = (kind: string) => kinds[kind] ?? "File";

export const kindIcon = (kind: string): IconName => (kind === "html" ? "chart" : "file");

// artifactPath is the route of an artifact's page.
export const artifactPath = (botId: number, name: string) =>
  `/bots/${botId}/artifacts/${encodeURIComponent(name)}`;

// artifactsTab is the profile's Artifacts tab, which the artifact page's Back and the side panel's
// View all open.
export const artifactsTab = (botId: number) => `/bots/${botId}/profile?tab=Artifacts`;

// artifactListKey is the query of the bot's artifacts as the list route pages them.
export const artifactListKey = (botId: number) => ["artifacts", botId];

// sizeLabel is a size in bytes as "812 B", "38 KB" or "2.4 MB".
export function sizeLabel(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}
