import { test } from "node:test";
import assert from "node:assert/strict";
import { Blessed } from "./bless.ts";

function fake() {
  const did: string[] = [];
  const video = { networkState: 0, load() { did.push("load"); }, play() { did.push("play"); return Promise.reject(new Error("nothing in it")); }, pause() { did.push("pause"); } };
  return { did, video, one: new Blessed(video) };
}

test("the first press anywhere wakes the video, and only the first", () => {
  const { did, one } = fake();
  one.press(false);
  one.press(false);
  assert.deepEqual(did, ["load"]);
});

test("a press on Play counts every time, for as long as nothing is in it", () => {
  const { did, one } = fake();
  one.press(false);
  one.press(true);
  assert.deepEqual(did, ["load", "load", "play", "pause"]);
});

test("a video that is in use is left alone", () => {
  const { did, video, one } = fake();
  video.networkState = 2;
  one.press(true);
  assert.deepEqual(did, []);
});
