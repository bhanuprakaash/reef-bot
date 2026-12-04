import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type ProxyOptions } from "vite";

// make dev: reefd listens on 7700 and checks Host and Origin, so the proxy rewrites Host and drops
// Origin. The first key sends the launch URL (/?token=…) to reefd, which swaps it for the cookie.
const reefd: ProxyOptions = {
  target: "http://127.0.0.1:7700",
  changeOrigin: true,
  configure: (proxy) => proxy.on("proxyReq", (req) => req.removeHeader("origin")),
};

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": new URL("./src", import.meta.url).pathname } },
  server: {
    port: 5173,
    strictPort: true,
    proxy: { "^/\\?token=": reefd, "/api": reefd },
  },
});
