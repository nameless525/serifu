// Draws the 「 」 mark as icon.svg and PNGs. No dependencies: the mark is six rectangles.
import { writeFileSync } from "node:fs";
import { deflateSync } from "node:zlib";

const BG = [0x11, 0x17, 0x1b], FG = [0xff, 0xe1, 0x4d];
// On a 64 unit square: two corners, 28 x 34 as in the spine, scaled to sit inside a maskable safe zone.
const T = 5.2, x0 = 18.5, x1 = 45.5, y0 = 15.5, y1 = 48.5, W = 13, H = 18.5;
const bars = [[x0, y0, W, T], [x0, y0, T, H], [x1 - W, y1 - T, W, T], [x1 - T, y1 - H, T, H]];

const rects = bars.map(([x, y, w, h]) => `<rect x="${x}" y="${y}" width="${w}" height="${h}"/>`).join("");
const hex = (c) => "#" + c.map((v) => v.toString(16).padStart(2, "0")).join("");
writeFileSync("public/icon.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="12" fill="${hex(BG)}"/><g fill="${hex(FG)}">${rects}</g></svg>\n`);

const crcTable = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0; });
const crc = (b) => { let c = ~0; for (const v of b) c = crcTable[(c ^ v) & 255] ^ (c >>> 8); return ~c >>> 0; };
const chunk = (type, data) => { const b = Buffer.concat([Buffer.from(type), data]); const o = Buffer.alloc(b.length + 8); o.writeUInt32BE(data.length, 0); b.copy(o, 4); o.writeUInt32BE(crc(b), b.length + 4); return o; };

function png(size) {
  const S = 4, k = 64 / size, raw = Buffer.alloc(size * (size * 3 + 1));
  for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) {
    let on = 0;
    for (let j = 0; j < S; j++) for (let i = 0; i < S; i++) { const u = (x + (i + 0.5) / S) * k, v = (y + (j + 0.5) / S) * k; if (bars.some(([a, b, w, h]) => u >= a && u < a + w && v >= b && v < b + h)) on++; }
    const f = on / S / S, at = y * (size * 3 + 1) + 1 + x * 3;
    for (let c = 0; c < 3; c++) raw[at + c] = Math.round(BG[c] + (FG[c] - BG[c]) * f);
  }
  const head = Buffer.alloc(13); head.writeUInt32BE(size, 0); head.writeUInt32BE(size, 4); head[8] = 8; head[9] = 2;
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", head), chunk("IDAT", deflateSync(raw, { level: 9 })), chunk("IEND", Buffer.alloc(0))]);
}
for (const s of [180, 192, 512]) writeFileSync(`public/icon-${s}.png`, png(s));
