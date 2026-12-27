import { test } from "node:test";
import assert from "node:assert/strict";
import { sideOf, Taps, type Side } from "./taps.ts";

const run = (...taps: [at: number, side: Side][]) => { const t = new Taps(); return taps.map(([at, side]) => t.tap(at, side)); };

test("one tap is one tap", () => {
  assert.deepEqual(run([1000, 1]), [0]);
  assert.deepEqual(run([1000, 1], [1400, 1], [1900, 1]), [0, 0, 0]);
});
test("two quick taps on one side jump, and more add up", () => {
  assert.deepEqual(run([1000, 1], [1200, 1], [1500, 1], [2100, 1]), [0, 1, 2, 3]);
  assert.deepEqual(run([1000, -1], [1200, -1]), [0, 1]);
});
test("after a rest it starts again", () => {
  assert.deepEqual(run([1000, 1], [1200, 1], [2000, 1], [2200, 1]), [0, 1, 0, 1]);
});
test("the middle never jumps, and ends a jump", () => {
  assert.deepEqual(run([1000, 0], [1200, 0], [1300, 0]), [0, 0, 0]);
  assert.deepEqual(run([1000, 1], [1200, 1], [1300, 0], [1400, 1], [1500, 1]), [0, 1, 0, 0, 1]);
});
test("from one side to the other", () => {
  assert.deepEqual(run([1000, -1], [1200, 1]), [0, 0], "two thumbs are not a double tap");
  assert.deepEqual(run([1000, 1], [1200, 1], [1400, 1], [1700, -1], [1900, -1]), [0, 1, 2, 1, 2]);
});
test("thirds", () => {
  assert.deepEqual([0, 0.3, 0.34, 0.5, 0.66, 0.7, 1].map(sideOf), [-1, -1, 0, 0, 0, 1, 1]);
});
