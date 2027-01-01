import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vite";

// kit-ui's source lives in vendor/kit-ui (a git submodule) and is linked
// into node_modules. Its imports resolve from this app's node_modules, so
// there is one copy of Svelte and the icon set.
//
// `vite build --mode demo` builds the browser demo: the same app, with paths
// relative to where it is hosted (a GitHub Pages sub-path) and written beside
// the program and worker that make demo-wasm puts in dist-demo.
export default defineConfig(({ mode }) => ({
  base: mode === "demo" ? "./" : "/",
  plugins: [svelte()],
  // Added to every file the demo's worker loads, so an update never mixes old and new.
  // __DEMO__ is replaced before bundling, so the normal app contains none of the demo's code.
  define: {
    __DEMO__: JSON.stringify(mode === "demo"),
    __DEMO_VERSION__: JSON.stringify(process.env.DEMO_VERSION ?? String(Date.now())),
  },
  resolve: {
    dedupe: ["svelte", "@lucide/svelte", "dompurify", "marked", "shiki", "@videojs/html"],
  },
  build: {
    outDir: mode === "demo" ? "dist-demo" : "dist",
    // make demo builds the app first and adds the program and worker after.
    emptyOutDir: true,
    sourcemap: false,
  },
  server: {
    port: 5173,
    // `taxfold serve` on its default address; open the printed token link
    // once so the dev server's requests carry the session cookie.
    proxy: { "/api": "http://127.0.0.1:8765" },
  },
}));
