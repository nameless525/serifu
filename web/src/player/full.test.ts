import { test } from "node:test";
import assert from "node:assert/strict";
import { fullBy } from "./full.ts";

const none = { app: false, pad: false, page: false, video: false, home: false };
test("each phone fills the screen in the way it can", () => {
  assert.equal(fullBy({ ...none, app: true }), "turn", "our app turns");
  assert.equal(fullBy({ ...none, app: true, pad: true }), undefined, "an iPad turns for nobody");
  assert.equal(fullBy({ ...none, page: true }), "page", "Android's browsers");
  assert.equal(fullBy({ ...none, page: true, video: true, pad: true }), "page", "Safari on an iPad");
  assert.equal(fullBy({ ...none, video: true }), "video", "Safari on an iPhone, only the video");
  assert.equal(fullBy({ ...none, video: true, home: true }), undefined, "on the Home Screen the page has it all");
});
