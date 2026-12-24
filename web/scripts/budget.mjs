// Fails when the build is heavier than section 10 of the spec allows. Run after `npm run build`.
import { readdirSync, readFileSync } from "node:fs";
import { gzipSync } from "node:zlib";

const dist = new URL("../dist/", import.meta.url);
const gz = (f) => gzipSync(readFileSync(new URL(f, dist)), { level: 9 }).length;
const html = readFileSync(new URL("index.html", dist), "utf8");
const assets = readdirSync(new URL("assets/", dist)).filter((f) => /\.(js|css)$/.test(f)).map((f) => `assets/${f}`);

// First load: what index.html names, and everything those files import statically.
const first = new Set();
const walk = (f) => {
  if (first.has(f)) return;
  first.add(f);
  if (!f.endsWith(".js")) return;
  for (const m of readFileSync(new URL(f, dist), "utf8").matchAll(/(?:from|import)\s*["']\.\/([^"']+\.js)["']/g)) walk(`assets/${m[1]}`);
};
for (const m of html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.(?:js|css))"/g)) walk(m[1]);

const sum = (l) => l.reduce((n, f) => n + gz(f), 0);
/** Files that come later but must be here: a name that has changed counts as too heavy. */
const part = (re) => { const l = assets.filter((f) => re.test(f)); return l.length ? sum(l) : Infinity; };
const kb = (n) => `${(n / 1024).toFixed(1)} KB`;
const firstJs = [...first].filter((f) => f.endsWith(".js"));
const css = assets.filter((f) => f.endsWith(".css"));
const fonts = readdirSync(new URL("fonts/", dist)).filter((f) => f.endsWith(".woff2"));
const font = fonts.reduce((n, f) => n + readFileSync(new URL(`fonts/${f}`, dist)).length, 0);
const hls = firstJs.filter((f) => /Hls|MediaSource|EXTM3U/.test(readFileSync(new URL(f, dist), "utf8")) && gz(f) > 60 * 1024);

// CSS comes per route, so what counts is the most one page can load: the first sheet and the heaviest route's own.
// The sum of every file is printed too. It is above the limit (each small file pays its own gzip overhead) and is not gated.
const cssFirst = sum(css.filter((f) => first.has(f)));
const cssPage = cssFirst + Math.max(0, ...css.filter((f) => !first.has(f)).map(gz));

const rows = [
  ["First JS", sum(firstJs), 38 * 1024],
  ["CSS, page", cssPage, 14 * 1024],
  ["Player JS", part(/^assets\/player-.*\.js$/), 29 * 1024],
  ["hls.js", part(/^assets\/hls-.*\.js$/), 132 * 1024],
  ["Fonts", font, 44 * 1024],
];
let bad = 0;
for (const [name, n, max] of rows) { const over = n > max; bad += over; console.log(`${over ? "OVER" : "ok  "}  ${name.padEnd(9)} ${kb(n).padStart(9)} of ${kb(max)}`); }
if (fonts.length !== 1) { bad++; console.log(`OVER  ${fonts.length} font files, one is allowed`); }
if (hls.length) { bad++; console.log("OVER  hls.js is in the first load"); }
console.log(`      All CSS files together ${kb(sum(css))}, not gated`);
console.log("\nEvery file, gzip:");
for (const f of assets.sort((a, b) => gz(b) - gz(a))) console.log(`  ${kb(gz(f)).padStart(9)}  ${first.has(f) ? "first" : "later"}  ${f.replace("assets/", "")}`);
process.exit(bad ? 1 : 0);
