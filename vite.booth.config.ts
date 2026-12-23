import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// The booth's interface (src/booth), built into the booth program (apps/radio-encoder/web/dist), which serves it
// to its window and to the cloud booth's browsers.
export default defineConfig({
  root: fileURLToPath(new URL("./src/booth", import.meta.url)),
  base: "./",
  plugins: [react(), tailwindcss()],
  build: {
    target: "es2022",
    sourcemap: false,
    outDir: fileURLToPath(new URL("./apps/radio-encoder/web/dist", import.meta.url)),
    emptyOutDir: true,
    chunkSizeWarningLimit: 900, // a local program: no network between it and its window
  },
});
