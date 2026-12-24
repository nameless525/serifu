import { readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";
import { defineConfig, type Plugin } from "vite";
import solid from "vite-plugin-solid";

/** Where the Go server is. `SERIFU_API=http://127.0.0.1:4654 npx vite --port 4655` for the player. */
const api = process.env.SERIFU_API ?? "http://127.0.0.1:4652";

/** Writes .br and .gz beside every text asset. index.html is left alone: the server fills in its boot data. */
function precompress(): Plugin {
  let out = "dist";
  return {
    name: "precompress",
    apply: "build",
    configResolved: (c) => { out = c.build.outDir; },
    closeBundle() {
      const walk = (dir: string) => {
        for (const f of readdirSync(dir)) {
          const p = join(dir, f);
          if (statSync(p).isDirectory()) { walk(p); continue; }
          if (!/\.(js|css|svg|json|webmanifest|txt)$/.test(f)) continue;
          const raw = readFileSync(p);
          if (raw.length < 512) continue;
          writeFileSync(p + ".gz", gzipSync(raw, { level: 9 }));
          writeFileSync(p + ".br", brotliCompressSync(raw, {
            params: { [constants.BROTLI_PARAM_QUALITY]: 11, [constants.BROTLI_PARAM_SIZE_HINT]: raw.length },
          }));
        }
      };
      walk(out);
    },
  };
}

/**
 * hls.js without the parts Serifu never uses: DRM, its own subtitles, ad breaks, telemetry. Its light build
 * would do, but that one can't play separate sound. Taking them out of the default settings is enough,
 * the bundler then finds nobody asking for them.
 */
function leanHls(): Plugin {
  const out = ["emeController", "cmcdController", "contentSteeringController", "iframeController", "interstitialsController",
    "subtitleStreamController", "subtitleTrackController", "timelineController", "id3TrackController", "fpsController"];
  return {
    name: "lean-hls",
    apply: "build",
    enforce: "pre",
    transform(code, id) {
      if (!id.split("?")[0].endsWith("/hls.js/dist/hls.mjs")) return;
      const from = code.indexOf("const hlsDefaultConfig");
      let conf = code.slice(from);
      for (const name of out) {
        const next = conf.replace(new RegExp(`^(\\s*${name}): [A-Z]\\w+`, "m"), "$1: undefined");
        if (from < 0 || next === conf) this.error(`hls.js has changed: no ${name} in its default settings.`);
        conf = next;
      }
      return { code: code.slice(0, from) + conf, map: null };
    },
  };
}

const proxy = {
  target: api,
  changeOrigin: true,
  // The server only takes writes from its own origin, so present ours as its own.
  configure: (p: { on: (e: "proxyReq", f: (r: { getHeader(n: string): unknown; setHeader(n: string, v: string): void }) => void) => void }) => {
    p.on("proxyReq", (r) => { if (r.getHeader("origin")) r.setHeader("origin", api); });
  },
};

export default defineConfig(async () => ({
  // Two dev servers at once must not share a cache.
  cacheDir: process.env.SERIFU_CACHE ?? "node_modules/.vite",
  // SERIFU_FIXTURE=1 answers /api from dev/fixture.ts instead of the Go server. "empty" is a first run.
  plugins: [solid(), leanHls(), precompress(), process.env.SERIFU_FIXTURE ? (await import("./dev/fixture.ts")).fixture() : undefined],
  server: {
    host: "127.0.0.1",
    port: 4653,
    strictPort: true,
    proxy: { "/api": proxy, "/relay": proxy, "/stills": proxy },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
    reportCompressedSize: false,
    chunkSizeWarningLimit: 900,
  },
}));
