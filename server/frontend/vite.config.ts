import { cpSync } from "node:fs";
import { basename, join } from "node:path";
import { fileURLToPath, URL } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// 开发时把接口代理到本机的 agentuse-server(默认 :8080,AGENTUSE_API 可改)。
const target = process.env.AGENTUSE_API || "http://127.0.0.1:8080";
const platformDocs = fileURLToPath(new URL("../../docs/platform/", import.meta.url));

export default defineConfig({
  plugins: [react(), {
    // PDF.js looks up CMaps and decoders by their original names. Serve them
    // from the embedded app on demand, including in offline installations.
    name: "pdfjs-resources",
    apply: "build",
    writeBundle({ dir }) {
      if (!dir) return;
      for (const resource of ["LICENSE", "cmaps", "standard_fonts", "wasm", "iccs"]) {
        cpSync(new URL(`./node_modules/pdfjs-dist/${resource}`, import.meta.url), join(dir, "assets/pdfjs", resource), {
          recursive: true, filter: path => !basename(path).includes("quickjs"),
        });
      }
    },
  }],
  publicDir: fileURLToPath(new URL("../../assets/brand", import.meta.url)),
  // Keep diagrams addressable so readers can open the original SVG.
  build: { assetsInlineLimit: file => file.startsWith(platformDocs) && file.endsWith(".svg") ? false : undefined },
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  server: { proxy: Object.fromEntries(["/api", "/login", "/setup.sh", "/download"].map(p => [p, { target }])) },
});
