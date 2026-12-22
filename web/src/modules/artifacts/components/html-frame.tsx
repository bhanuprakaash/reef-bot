// The libraries Reef ships for a page to use: <script src="/artifact-libs/chart.umd.js">.
export const chartLib = "/artifact-libs/chart.umd.js";

// sealed is the page with a Content-Security-Policy first in it, ahead of any script of its own:
// no network, no fonts or images but data and blob, scripts only its own and Reef's library. The
// frame has no origin of its own either (no allow-same-origin), so the page can't reach Reef's API,
// its cookies or this window.
function sealed(html: string) {
  const policy = `default-src 'none'; script-src 'unsafe-inline' ${location.origin}${chartLib}; style-src 'unsafe-inline'; img-src data: blob:; font-src data:`;
  const meta = `<meta http-equiv="Content-Security-Policy" content="${policy}">`;
  return html.replace(/^\s*(<!doctype[^>]*>)?/i, (start) => start + meta);
}

// HtmlFrame runs an HTML artifact sealed. Its background is white, since a page is drawn for paper.
export function HtmlFrame({ html, title = "Page" }: { html: string; title?: string }) {
  return (
    <iframe
      title={title}
      sandbox="allow-scripts"
      srcDoc={sealed(html)}
      className="size-full bg-white"
    />
  );
}
