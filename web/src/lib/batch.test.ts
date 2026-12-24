import { test } from "node:test";
import assert from "node:assert/strict";
import { Batch } from "./batch.ts";

test("the bar only goes forward while episodes finish one after another", () => {
  const b = new Batch();
  b.all([{ key: "a", state: "downloading", pct: 50 }, { key: "b", state: "queued", pct: null }, { key: "old", state: "done", pct: 100 }]);
  assert.deepEqual([b.n, b.part], [2, 0.25]);
  b.put({ key: "a", state: "done", pct: 100 });
  assert.deepEqual([b.n, b.part], [1, 0.5]);
  b.put({ key: "b", state: "downloading", pct: 60 });
  assert.equal(b.part, 0.8);
  b.put({ key: "b", state: "done", pct: 100 });
  assert.deepEqual([b.n, b.part], [0, 0]);
  b.put({ key: "c", state: "finding", pct: null });
  assert.deepEqual([b.n, b.part], [1, 0], "the next one starts from nothing");
});

test("what is stopped, fails or is gone does not count", () => {
  const b = new Batch();
  for (const key of ["a", "b", "c", "d"]) b.put({ key, state: "downloading", pct: 40 });
  b.put({ key: "a", state: "failed", pct: 40 });
  b.put({ key: "b", state: "cancelled", pct: 40 });
  b.drop("c");
  assert.deepEqual([b.n, b.part], [1, 0.4]);
  b.all([]);
  assert.equal(b.n, 0);
});
