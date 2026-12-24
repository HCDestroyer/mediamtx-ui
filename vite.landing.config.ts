import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// The public website of the Nodo service (apps/landing), built into the landing module
// (agent/modules/landing/dist), which serves it at the root of the service with its files under /sitio/.
// In `vite dev`, NODO_SERVICE=http://127.0.0.1:9971 sends /api/sitio and /sitio/media to a running service;
// without it the page shows the factory content.
const service = process.env.NODO_SERVICE;

export default defineConfig({
  root: fileURLToPath(new URL("./apps/landing", import.meta.url)),
  base: "/sitio/",
  plugins: [react(), tailwindcss()],
  server: service ? { proxy: { "/api/sitio": service, "/sitio/media": service } } : undefined,
  build: {
    target: "es2022",
    sourcemap: false,
    outDir: fileURLToPath(new URL("./agent/modules/landing/dist", import.meta.url)),
    emptyOutDir: true,
  },
});
