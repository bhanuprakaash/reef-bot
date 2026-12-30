import { useMutation } from "@tanstack/react-query";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import type { View } from "@/api.gen";
import { Button } from "@/components/button";
import { Icon } from "@/components/icons";
import { exportView } from "@/lib/api-client";
import { ViewDoc } from "@/modules/artifacts/components/view";

// The app's own styles, but for its fonts, which the file can't load.
const styles = () =>
  [...document.styleSheets]
    .flatMap((sheet) => [...sheet.cssRules])
    .filter((rule) => !(rule instanceof CSSFontFaceRule || rule instanceof CSSImportRule))
    .map((rule) => rule.cssText)
    .join("\n");

// exported is the view as one HTML file that runs no script and loads nothing: the view drawn again,
// off screen. The app's body can't be selected, so the file's own rule comes after.
function exported(botId: number, view: View) {
  const host = document.createElement("div");
  // As wide as a view is at most, so each chart is measured at the size it has on a full page.
  host.className = "fixed top-0 -left-[10000px] w-240";
  document.body.append(host);
  const root = createRoot(host);
  try {
    flushSync(() => root.render(<ViewDoc botId={botId} view={view} mode="export" />));
    return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${view.title.replaceAll("&", "&amp;").replaceAll("<", "&lt;")}</title>
<style>
${styles()}
body { padding: 24px; -webkit-user-select: text; user-select: text; }
</style>
</head>
<body>
${host.innerHTML}
</body>
</html>
`;
  } finally {
    root.unmount();
    host.remove();
  }
}

// ExportView saves a drawn view as a page that opens without Reef, and shows it in Finder.
export function ExportView({ botId, name, view }: { botId: number; name: string; view: View }) {
  const save = useMutation({
    mutationFn: async () => exportView(botId, name, exported(botId, view)),
  });
  return (
    <>
      <Button variant="secondary" busy={save.isPending} onClick={() => save.mutate()}>
        {!save.isPending && <Icon name="arrowUp" size={14} />}
        Export
      </Button>
      {save.error && (
        <p role="alert" className="text-xs text-del">
          {save.error.message}
        </p>
      )}
    </>
  );
}
