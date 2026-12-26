import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// The page of Nodo Enlace (src/enlace), built into the program (apps/enlace/web/dist), which serves it to its window or
// to a browser of the same computer.
export default defineConfig({
  root: fileURLToPath(new URL("./src/enlace", import.meta.url)),
  base: "./",
  plugins: [react(), tailwindcss()],
  build: {
    target: "es2022",
    sourcemap: false,
    outDir: fileURLToPath(new URL("./apps/enlace/web/dist", import.meta.url)),
    emptyOutDir: true,
    chunkSizeWarningLimit: 900, // a local program: no network between it and its window
  },
});
