import { test } from "node:test";
import assert from "node:assert/strict";
import { parseQueue, restOfQueue, watchAll, watchPath, writeQueue } from "./queue.ts";

test("queue round trip, and rubbish is dropped", () => {
  const q = parseQueue("1:5, 1:12.5,20:3@870,nope,:4,7:,0:3,8:2:dub,8:3:sub@5");
  assert.deepEqual(q, [{ id: 1, ep: "5", mode: "sub" }, { id: 1, ep: "12.5", mode: "sub" }, { id: 20, ep: "3", mode: "sub", at: 870 }, { id: 8, ep: "2", mode: "dub" }, { id: 8, ep: "3", mode: "sub", at: 5 }]);
  assert.equal(writeQueue(q), "1:5,1:12.5,20:3@870,8:2:dub,8:3@5");
  for (const none of [undefined, null, "", "x,:,5"]) assert.deepEqual(parseQueue(none), []);
});

test("a mode we don't know is sub, not a lost episode", () => {
  assert.deepEqual(parseQueue("1:5:raw,1:6:,1:7:dub@30"), [{ id: 1, ep: "5", mode: "sub" }, { id: 1, ep: "6", mode: "sub" }, { id: 1, ep: "7", mode: "dub", at: 30 }]);
});

test("the rest of a queue, with or without the current episode in it", () => {
  const q = parseQueue("1:5,1:6,2:1");
  assert.equal(writeQueue(restOfQueue(q, 1, "5")), "1:6,2:1");
  assert.equal(writeQueue(restOfQueue(q, 9, "1")), "1:5,1:6,2:1");
});

test("addresses", () => {
  assert.equal(watchPath({ id: 1, ep: "5" }), "/watch/1/5");
  const u = new URL(watchPath({ id: 1, ep: "6", mode: "dub", at: 12.4, queue: parseQueue("2:1@30") }), "http://x");
  assert.equal(u.searchParams.get("queue"), "2:1@30");
  assert.equal(u.searchParams.get("t"), "12");
  assert.equal(watchAll([{ id: 1, ep: "12.5", mode: "sub" }, { id: 2, ep: "3", mode: "dub" }]), "/watch/1/12.5?mode=sub&queue=2:3:dub");
});
