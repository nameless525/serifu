import assert from "node:assert/strict";
import { test } from "node:test";
import { gainAt, loudGains, STEP } from "./loud.ts";

const tone = (amp: number, s: number, rate = 8000) => Float32Array.from({ length: s * rate }, (_, i) => amp * Math.sin(i * 0.3));

test("speech stays as it is, loud scenes come down and stay above the quiet ones", () => {
  const talk = loudGains([tone(0.08, 1)], 8000);
  const boom = loudGains([tone(0.8, 1)], 8000);
  assert.equal(talk.length, Math.round(1 / STEP));
  assert.equal(talk[5], 1);
  assert.ok(boom[5]! < 0.35 && boom[5]! > 0.15, String(boom[5]));
  assert.ok(0.8 * boom[5]! > 0.08, "loud is still louder than speech");
});

test("the louder channel counts, and silence is left alone", () => {
  const quiet = tone(0, 1);
  assert.equal(loudGains([quiet], 8000)[0], 1);
  assert.ok(loudGains([quiet, tone(0.8, 1)], 8000)[3]! < 0.4);
});

test("a place outside the piece takes its nearest end", () => {
  const g = Float32Array.from([1, 0.5]);
  assert.equal(gainAt(g, -1), 1);
  assert.equal(gainAt(g, STEP * 1.5), 0.5);
  assert.equal(gainAt(g, 9), 0.5);
});
