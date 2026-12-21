import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// kipitid's public page (site/), on GitHub Pages: no part of the app, which is vite.config.ts's.
export default defineConfig({
  root: path.resolve(import.meta.dirname, "site"),
  base: "/kipitid/",
  publicDir: path.resolve(import.meta.dirname, "public"),
  plugins: [react(), tailwindcss()],
  build: { outDir: path.resolve(import.meta.dirname, "pages"), emptyOutDir: true },
});
