import { test } from "node:test";
import assert from "node:assert/strict";
import { QUIET, qrPath } from "./qr.ts";

/** Paints the path again. */
function paint(d: string, size: number) {
  const out = Array.from({ length: size }, () => Array<string>(size).fill("0"));
  for (const [, x, y, w] of d.matchAll(/M(\d+) (\d+)h(\d+)v1h-\d+z/g)) for (let i = 0; i < Number(w); i++) out[Number(y)][Number(x) + i] = "1";
  return out.map((r) => r.join(""));
}

test("the path has every dark square and nothing else, with white all around", () => {
  const rows = ["1101", "0110", "1001", "1111"];
  const { d, size } = qrPath(rows);
  assert.equal(size, 4 + 2 * QUIET);
  const white = "0".repeat(size), side = "0".repeat(QUIET);
  assert.deepEqual(paint(d, size), [...Array(QUIET).fill(white), ...rows.map((r) => side + r + side), ...Array(QUIET).fill(white)]);
  assert.equal(d.match(/M/g)!.length, 6, "a run is one piece");
});
