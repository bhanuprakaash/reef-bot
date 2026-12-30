// The libraries Reef ships for a page to use: <script src="/artifact-libs/chart.umd.js">.
export const chartLib = "/artifact-libs/chart.umd.js";

// The Mac app's window turns WebRTC off (desktop/src-tauri/src/main.rs); a browser doesn't.
export const noWebRTC = !("RTCPeerConnection" in window);

// A link to a part of the page resolves against Reef's address, not about:srcdoc, and would blank the
// frame. location.replace adds no history entry: location.hash = would add one, and closing the
// dialog, which goes one step back, would then not close it.
const partLinks = `<script>addEventListener("click", (e) => {
  const a = e.target.closest?.('a[href^="#"]');
  if (!a || e.defaultPrevented) return;
  e.preventDefault();
  location.replace("about:srcdoc" + a.getAttribute("href"));
});</script>`;

// sealed is the page with a Content-Security-Policy first in it, ahead of any script of its own:
// no fetches, no fonts or images but data and blob, scripts only its own and Reef's library, or none
// when it is still. No policy stops WebRTC or early connections: only the Mac app's window does. The
// frame has no origin of its own either (no allow-same-origin), so the page can't reach Reef's API,
// its cookies or this window; index.html's frame-src keeps it from leaving for another site.
function sealed(html: string, still: boolean) {
  const scripts = still ? "'none'" : `'unsafe-inline' ${location.origin}${chartLib}`;
  const policy = `default-src 'none'; script-src ${scripts}; style-src 'unsafe-inline'; img-src data: blob:; font-src data:`;
  const meta = `<meta http-equiv="Content-Security-Policy" content="${policy}">`;
  const first = still ? meta : meta + partLinks;
  return html.replace(/^\s*(<!doctype[^>]*>)?/i, (start) => start + first);
}

// HtmlFrame shows an HTML artifact sealed, and runs its scripts unless it is still: the Mac's WebKit
// runs a frame's scripts on this window's own thread, so an endless one freezes all of Reef. Its
// background is white, since a page is drawn for paper. A still one never scrolls, so it has no
// scrollbar.
export function HtmlFrame({
  html,
  title = "Page",
  still = false,
}: {
  html: string;
  title?: string;
  still?: boolean;
}) {
  return (
    <iframe
      title={title}
      sandbox={still ? "" : "allow-scripts"}
      scrolling={still ? "no" : undefined}
      srcDoc={sealed(html, still)}
      className="size-full bg-white"
    />
  );
}
