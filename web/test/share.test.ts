import assert from "node:assert/strict";
import { test } from "node:test";
import { share } from "../src/lib/share.ts";

test("an equal answer keeps the old object", () => {
  const a = { items: [{ id: 1, t: "x" }, { id: 2, t: "y" }] };
  assert.equal(share(a, structuredClone(a)), a);
});
test("only the changed row is new, also after a reorder", () => {
  const a = [{ id: 1, t: "x" }, { id: 2, t: "y" }, { id: 3, t: "z" }];
  const r = share(a, [{ id: 3, t: "z" }, { id: 1, t: "x" }, { id: 2, t: "changed" }]);
  assert.equal(r[0], a[2]);
  assert.equal(r[1], a[0]);
  assert.deepEqual(r[2], { id: 2, t: "changed" });
});
test("removed keys and lengths count as changes", () => {
  assert.deepEqual(share({ a: 1, b: 2 } as object, { a: 1 }), { a: 1 });
  assert.deepEqual(share([1, 2], [1]), [1]);
  assert.equal(share<unknown>(undefined, null), null);
});
