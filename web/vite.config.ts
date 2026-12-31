import { readFileSync } from "node:fs";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin, type ProxyOptions } from "vite";
import app from "../desktop/src-tauri/tauri.conf.json" with { type: "json" };

// make dev: reefd listens on 7700 and checks Host and Origin, so the proxy rewrites Host and drops
// Origin. The first key sends the launch URL (/?token=…) to reefd, which swaps it for the cookie.
const reefd: ProxyOptions = {
  target: "http://127.0.0.1:7700",
  changeOrigin: true,
  configure: (proxy) => proxy.on("proxyReq", (req) => req.removeHeader("origin")),
};

// The libraries a sealed HTML artifact may load (docs/design.md, Artifacts), served at
// /artifact-libs/<name> from their packages, in the build and in make dev.
const libs = { "chart.umd.js": "./node_modules/chart.js/dist/chart.umd.js" };
const artifactLibs = (): Plugin => ({
  name: "artifact-libs",
  configureServer(server) {
    server.middlewares.use("/artifact-libs", (req, res, next) => {
      const lib = libs[req.url?.slice(1) as keyof typeof libs];
      if (!lib) return next();
      res.setHeader("Content-Type", "text/javascript");
      res.end(readFileSync(new URL(lib, import.meta.url)));
    });
  },
  generateBundle() {
    for (const [name, path] of Object.entries(libs)) {
      this.emitFile({
        type: "asset",
        fileName: `artifact-libs/${name}`,
        source: readFileSync(new URL(path, import.meta.url)),
      });
    }
  },
});

// The favicon is the desktop app's own icon, served at /favicon.png from its one file, in the build
// and in make dev, so the two never drift apart.
const icon = new URL("../desktop/src-tauri/icons/32x32.png", import.meta.url);
const favicon = (): Plugin => ({
  name: "favicon",
  configureServer(server) {
    server.middlewares.use("/favicon.png", (_req, res) => {
      res.setHeader("Content-Type", "image/png");
      res.end(readFileSync(icon));
    });
  },
  generateBundle() {
    this.emitFile({ type: "asset", fileName: "favicon.png", source: readFileSync(icon) });
  },
});

export default defineConfig({
  plugins: [react(), tailwindcss(), artifactLibs(), favicon()],
  // Settings › General shows the app's version: the release workflow's, else the desktop app's config's.
  define: { __REEF_VERSION__: JSON.stringify(process.env.REEF_VERSION ?? app.version) },
  // The app loads its one script from reefd on the same Mac, so the size meant for a network is no guide.
  build: { chunkSizeWarningLimit: 1000 },
  resolve: { alias: { "@": new URL("./src", import.meta.url).pathname } },
  server: {
    port: 5173,
    strictPort: true,
    proxy: { "^/\\?token=": reefd, "/api": reefd },
  },
});
