import assert from "node:assert/strict";
import { test } from "node:test";
import { ago, agoIn, count, daysApart, dayStart, length, mediaTime, size, until, weekStart } from "../src/lib/time.ts";

const at = (d: number, h: number, m = 0) => new Date(2026, 4, d, h, m).getTime() / 1000; // May 2026
const now = at(20, 21); // Wednesday, 9 pm

test("media time", () => {
  assert.equal(mediaTime(761.9), "12:41");
  assert.equal(mediaTime(3723), "1:02:03");
  assert.equal(mediaTime(-4), "0:00");
});
test("lengths", () => {
  assert.equal(length(90), "1 h 30");
  assert.equal(length(65), "1 h 05");
  assert.equal(length(120), "2 h");
  assert.equal(length(44.6), "45 min");
});
test("past", () => {
  assert.equal(ago(now - 30, now), "just now");
  assert.equal(ago(now - 1200, now), "20 min ago");
  assert.equal(ago(at(20, 9), now), "this morning");
  assert.equal(ago(at(20, 1), now), "last night");
  assert.equal(ago(at(19, 23), now), "last night");
  assert.equal(ago(at(19, 10), now), "yesterday");
  assert.equal(ago(at(17, 10), now), "Sunday");
  assert.equal(agoIn(at(17, 10), now), "on Sunday");
  assert.equal(agoIn(at(19, 23), now), "last night");
});
test("future", () => {
  assert.equal(until(now + 40 * 60, now), "in 40 min");
  assert.equal(until(now + 250 * 60, now), "in 4 h 10");
  assert.match(until(at(21, 18, 30), now), /^tomorrow at/);
  assert.match(until(at(23, 18, 30), now), /^Saturday at/);
  assert.equal(until(now - 1, now), "out now");
});
test("days", () => {
  assert.equal(daysApart(at(21, 0), at(20, 23, 59)), 1);
  assert.equal(dayStart(at(20, 23), 1), at(21, 0));
  assert.equal(weekStart(now), at(18, 0));
  assert.equal(weekStart(at(24, 23)), at(18, 0), "Sunday belongs to the week before it");
});
test("words", () => {
  assert.equal(count(4), "four");
  assert.equal(count(14), "14");
  assert.equal(size(1_240_000_000), "1.2 GB");
});
