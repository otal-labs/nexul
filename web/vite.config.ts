import { cpSync } from "fs";
import { defineConfig, type Connect, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "path";

// The whiteboard's fonts ship inside the app, so a drawing never fetches from a CDN; dev serves them from node_modules.
// Their licences sit beside them from public/excalidraw/fonts. Liberation Sans 1.x (GPLv2 with Red Hat's terms) stays
// out: the whiteboard loads it only for server-side export, never in a browser.
const droppedDrawingFonts = ["Liberation"];
const drawingFonts = (): Plugin => ({
  name: "drawing-fonts",
  apply: "build",
  writeBundle: ({ dir }) => {
    const fonts = path.resolve(__dirname, "node_modules/@excalidraw/excalidraw/dist/prod/fonts");
    cpSync(fonts, path.join(dir ?? "dist", "excalidraw/fonts"), {
      recursive: true,
      filter: (src) => !droppedDrawingFonts.includes(path.relative(fonts, src).split(path.sep)[0]),
    });
  },
});

// The file a doc's HTML page runs in answers with the policy the Go server gives it (server/webui, ADR 0316), so the
// dev server and the debug stack seal it as production does.
const pageFramePolicy = (): Plugin => {
  const seal: Connect.NextHandleFunction = (req, res, next) => {
    if (req.url?.split("?")[0] === "/html-page-frame.html") res.setHeader("Content-Security-Policy", "sandbox allow-scripts; frame-ancestors 'self'");
    next();
  };
  return {
    name: "page-frame-policy",
    configureServer: (server) => void server.middlewares.use(seal),
    configurePreviewServer: (server) => void server.middlewares.use(seal),
  };
};

const DEV_PROXY_HOST = process.env.VITE_PROXY_HOST || "localhost";

export default defineConfig({
  plugins: [react(), tailwindcss(), drawingFonts(), pageFramePolicy()],
  build: {
    rolldownOptions: {
      output: {
        codeSplitting: {
          // One shell file plus its packages (cached across releases) instead of ~80 shared chunks; icons per page set, not per icon.
          groups: [
            { name: "vendor", tags: ["$initial"], test: /node_modules[\\/].*\.[cm]?js$/, priority: 30 },
            { name: "shell", tags: ["$initial"], priority: 20 },
            { name: "icons", test: /lucide-react/, entriesAware: true, entriesAwareMergeThreshold: 4096, priority: 10 },
          ],
        },
      },
    },
  },
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
      "@nexul/client-core": path.resolve(__dirname, "../client-core"),
    },
  },
  // The gateway serves the SPA same-origin in production (embedded webui), so
  // the Go server sends no CORS headers. Dev mode therefore proxies the API,
  // OAuth, and the WS through Vite instead of calling localhost:8080 cross-
  // origin. Run with VITE_API_URL=/ (df-14).
  //
  // Forwards the paths the server owns, so the SPA reaches it same-origin as it
  // does in production, where the server serves the SPA itself. Host
  // is overridable because bare `bun run dev` needs localhost while the
  // dockerized debug stack needs the `server` service name.
  server: {
    host: true,
    // The debug stack is reached through a Cloudflare tunnel or proxy under a real hostname; Vite 403s unknown hosts by default.
    allowedHosts: true,
    // The modules shared with the phone app live beside web/, outside the project root Vite serves by default.
    fs: { allow: [".", "../client-core"] },
    proxy: {
      "/api": `http://${DEV_PROXY_HOST}:8080`,
      "/auth": `http://${DEV_PROXY_HOST}:8080`,
      "/hooks": `http://${DEV_PROXY_HOST}:8080`,
      "/pub": `http://${DEV_PROXY_HOST}:8080`,
      "/mcp": `http://${DEV_PROXY_HOST}:8080`,
      "/oauth/register": `http://${DEV_PROXY_HOST}:8080`,
      "/oauth/token": `http://${DEV_PROXY_HOST}:8080`,
      "/.well-known/oauth-": `http://${DEV_PROXY_HOST}:8080`,
      "/ws": { target: `ws://${DEV_PROXY_HOST}:8080`, ws: true },
    },
  },
});
