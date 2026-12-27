import { test } from "node:test";
import assert from "node:assert/strict";
import { topmost } from "./back.ts";

test("back closes what is on top, one thing at a time", () => {
  const open = { menu: true, sheet: true, script: true, player: true, page: true };
  const closed = [];
  for (;;) {
    const k = topmost(open, false);
    closed.push(k);
    if (!k || k === "home") break;
    open[k] = false;
  }
  assert.deepEqual(closed, ["menu", "sheet", "script", "player", "page", "home"]);
});
test("the first page is the end", () => {
  assert.equal(topmost({}, true), undefined);
  assert.equal(topmost({ page: true }, true), "page");
  assert.equal(topmost({ sheet: true }, true), "sheet");
});
test("a page opened directly leads home first", () => assert.equal(topmost({}, false), "home"));
