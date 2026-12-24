import assert from "node:assert/strict";
import { test } from "node:test";
import { minutesLeft, nudge, plan, type Pace } from "../src/lib/tonight.ts";
import type { Card, Resume } from "../src/lib/types.ts";

const card = (id: number, o: Partial<Card> = {}): Card => ({
  id, title: { main: `Show ${id}`, romaji: "", native: "" }, cover: "", coverSmall: "", color: { hue: 0, tint: 0 }, genres: [], minutes: 24, aired: 12, ...o,
});
const paused = (id: number, ep: string, pos: number, at: number, o: Partial<Resume> = {}): Resume => ({
  card: card(id), kind: "paused", ep, pos, dur: 1440, at, mode: "sub", still: "", stillKind: "cover", nextEp: String(Number(ep) + 1), ...o,
});
const next = (id: number, ep: string, at: number, o: Partial<Resume> = {}): Resume => ({ ...paused(id, ep, 0, at, o), kind: "next", dur: 0, nextEp: undefined, ...o });
const pace: Pace = { speed: 1, autoSkip: { op: false, ed: false, recap: false, filler: false } };
const names = (r: Resume[], min: number, p = pace) => plan(r, min, p).slots.map((s) => `${s.id}:${s.ep}`);

test("nothing to watch gives an empty evening", () => {
  assert.deepEqual(plan([], 90, pace), { slots: [], used: 0, spare: 90 });
});

test("paused shows come before finished ones, however recent", () => {
  assert.deepEqual(names([next(1, "3", 900), paused(2, "5", 600, 100)], 45), ["2:5", "1:3"]);
});

test("a nearly finished episode leads straight into the next one", () => {
  // 11 min left of 14, then all of 15, then the next show.
  assert.deepEqual(names([paused(1, "14", 780, 900), next(2, "3", 800)], 60), ["1:14", "1:15", "2:3"]);
});

test("shows take turns", () => {
  assert.deepEqual(names([next(1, "1", 900), next(2, "7", 800)], 24 * 4), ["1:1", "2:7", "1:2", "2:8"]);
});

test("never goes over the time, and spare plus used is the time", () => {
  for (let b = 10; b <= 480; b += 7) {
    const e = plan([paused(1, "14", 780, 900), next(2, "3", 800), paused(3, "1", 60, 700)], b, pace);
    assert.ok(e.used <= b + 0.011, `${b}`);
    assert.ok(Math.abs(e.used + e.spare - b) < 0.02);
  }
});

test("an episode that does not fit is passed over for a shorter one", () => {
  assert.deepEqual(names([next(1, "1", 900, { card: card(1, { minutes: 50 }) }), next(2, "1", 800, { card: card(2, { minutes: 12 }) })], 30), ["2:1", "2:2"]);
});

test("stops at the last episode that is out", () => {
  assert.deepEqual(names([next(1, "11", 900)], 480), ["1:11", "1:12"]);
  // Aired count unknown on a running show: only what the server named.
  assert.deepEqual(names([paused(1, "4", 600, 1, { card: card(1, { aired: undefined, status: "RELEASING" }), nextEp: "5" })], 480), ["1:4", "1:5"]);
  assert.deepEqual(names([paused(1, "4", 600, 1, { card: card(1, { aired: undefined }), nextEp: undefined })], 480), ["1:4"]);
});

test("the same show twice is only counted once", () => {
  assert.deepEqual(names([paused(1, "4", 600, 9), paused(1, "2", 600, 5)], 15), ["1:4"]);
});

test("speed and skipped songs shorten an episode", () => {
  const r = next(1, "1", 1);
  assert.equal(minutesLeft(r, true, 0, pace), 24);
  assert.equal(minutesLeft(r, true, 0, { ...pace, speed: 1.5 }), 16);
  assert.equal(minutesLeft(r, true, 0, { speed: 1, autoSkip: { ...pace.autoSkip, op: true, ed: true } }), 21);
  const known = { ...paused(1, "1", 600, 1), ribbon: { bars: "", len: 1440, op: [90, 180] as [number, number], ed: [1300, 1420] as [number, number] } };
  // The opening is behind us, the ending is not.
  assert.equal(minutesLeft(known, false, 600, { speed: 1, autoSkip: { ...pace.autoSkip, op: true, ed: true } }), (1440 - 600 - 120) / 60);
});

test("nudging changes the evening by one step each way", () => {
  const r = [next(1, "1", 900), next(2, "1", 800)];
  const more = nudge(r, 50, pace, 1);
  assert.equal(more, 72);
  assert.equal(plan(r, more, pace).slots.length, 3);
  assert.equal(plan(r, nudge(r, more, pace, -1), pace).slots.length, 2);
  assert.equal(nudge(r, 24, pace, -1), 24, "one episode is the least");
});
