import { test } from "node:test";
import assert from "node:assert/strict";
import type { Cue } from "./types.ts";
import {
  activeAt, clock, clockSpoken, fitBars, gapsOf, gapText, indexCues, lastStarted, lineHeights,
  lineNear, nextLine, plain, prevLine, ribbonFrom, speakingAt, turnAfter, turnsOf,
} from "./cues.ts";

const c = (s: number, e: number, t = "line"): Cue => ({ s, e, t });
const ix = indexCues([c(10, 12), c(13, 15), c(14, 20), c(16, 17), c(60, 62)]);

test("lastStarted finds the line by start time", () => {
  assert.equal(lastStarted(ix, 0), -1);
  assert.equal(lastStarted(ix, 10), 0);
  assert.equal(lastStarted(ix, 9.95), 0, "a seek that lands a hair early still counts");
  assert.equal(lastStarted(ix, 12.5), 0);
  assert.equal(lastStarted(ix, 999), 4);
  assert.equal(lastStarted(indexCues([]), 5), -1);
});

test("turns are every start and end, across tracks, in order", () => {
  const t = turnsOf([c(10, 12), c(13, 15)], [c(11, 14)]);
  assert.deepEqual([...t].map((x) => Math.round(x * 100) / 100), [9.98, 10.98, 12, 12.98, 14, 15]);
  assert.equal(turnAfter(t, 0), t[0]);
  assert.equal(turnAfter(t, 12), t[3], "strictly after, so a clock that wakes on one goes on to the next");
  assert.equal(turnAfter(t, 15), Infinity);
  assert.equal(turnAfter(turnsOf([]), 3), Infinity);
});

test("lastStarted agrees with a plain scan over many lines", () => {
  const many = Array.from({ length: 1000 }, (_, i) => c(i * 1.7, i * 1.7 + 1));
  const big = indexCues(many);
  for (let t = -1; t < 1800; t += 3.31) {
    let want = -1;
    for (let i = 0; i < many.length; i++) if (many[i].s <= t + 0.06) want = i;
    assert.equal(lastStarted(big, t), want);
  }
});

test("overlapping lines are all on screen", () => {
  assert.deepEqual(activeAt(ix, 14.5), [1, 2]);
  assert.deepEqual(activeAt(ix, 16.5), [2, 3]);
  assert.deepEqual(activeAt(ix, 18), [2], "an earlier, longer line outlives a later one");
  assert.deepEqual(activeAt(ix, 30), []);
  assert.equal(speakingAt(ix, 18), 2);
  assert.equal(speakingAt(ix, 30), -1);
});

test("the old line is gone when the new one comes", () => {
  const shown = (cues: Cue[], from: number, to: number) => {
    const x = indexCues(cues), out: string[] = [];
    for (let t = from; t < to; t += 0.004) { const now = activeAt(x, t).join("+"); if (now !== out.at(-1)) out.push(now); }
    return out;
  };
  assert.deepEqual(shown([c(10, 12), c(12, 14), c(14, 15)], 11, 14.9), ["0", "1", "2"], "one right after the other");
  assert.deepEqual(shown([c(10, 12), c(12.042, 14)], 11, 13), ["0", "1"], "a frame between them");
  assert.deepEqual(shown([c(10, 12.2), c(12, 14)], 11, 13), ["0", "1"], "a little too long");
  assert.deepEqual(shown([c(10, 12.2), c(12, 12.1), c(13, 14)], 11, 13.5), ["0", "1", "", "2"], "and it doesn't come back after a very short one");
  assert.deepEqual(shown([c(10, 12), c(13, 14)], 11, 13.5), ["0", "", "1"], "silence stays silent");
  assert.deepEqual(shown([c(10, 13), c(12, 14)], 11, 13.5), ["0", "0+1", "1"], "two people at once");
  assert.deepEqual(shown([c(10, 12), c(10, 12.1), c(12.1, 13)], 11, 12.9), ["0+1", "1", "2"], "a line each, from the same moment");
});

test("stepping line by line", () => {
  assert.equal(prevLine(ix, 5), -1);
  assert.equal(prevLine(ix, 61), 3, "inside a line goes to the one before");
  assert.equal(prevLine(ix, 40), 3, "in silence goes to the last one spoken");
  assert.equal(prevLine(ix, 10.5), 0, "stops at the first");
  assert.equal(nextLine(ix, 0), 0);
  assert.equal(nextLine(ix, 10), 1, "standing on a start moves on");
  assert.equal(nextLine(ix, 61), -1);
  let t = 0;
  const seen: number[] = [];
  for (let i = nextLine(ix, t); i >= 0; i = nextLine(ix, t)) { seen.push(i); t = ix.cues[i].s; }
  assert.deepEqual(seen, [0, 1, 2, 3, 4]);
});

test("the line under a point of the scrubber", () => {
  assert.equal(lineNear(ix, 11, 1), 0);
  assert.equal(lineNear(ix, 59, 1.5), 4);
  assert.equal(lineNear(ix, 21, 1.5), 3);
  assert.equal(lineNear(ix, 40, 1.5), -1);
});

test("gaps", () => {
  assert.deepEqual(gapsOf(ix, 30, 120).map((g) => [g.before, g.s, g.e]), [[4, 20, 60], [5, 62, 120]]);
  assert.deepEqual(gapsOf(indexCues([]), 30, 120), []);
  assert.equal(gapText(42.2), "42 seconds without dialogue");
  assert.equal(gapText(130), "2 minutes without dialogue");
});

test("bar heights are 0-1 and follow how fast a line is spoken", () => {
  const h = lineHeights([c(0, 2, "a".repeat(40)), c(3, 5, "a".repeat(20)), c(6, 8, "a")]);
  assert.equal(h[0], 1);
  assert.ok(h[1] < h[0] && h[2] < h[1] && h[2] >= 0.119);
  assert.equal(lineHeights([]).length, 0);
});

test("fitting buckets keeps peaks", () => {
  assert.deepEqual([...fitBars("0900", 2)], [1, 0]);
  assert.deepEqual([...fitBars("09", 4)], [0, 0, 1, 1]);
  assert.equal(fitBars("", 5).length, 5);
});

test("ribbonFrom gives 480 digits", () => {
  const r = ribbonFrom([c(0, 10, "a".repeat(100)), c(50, 60, "a".repeat(50))], 100, [0, 5]);
  assert.match(r.bars, /^\d{480}$/);
  assert.equal(r.bars[2], "9");
  assert.equal(r.bars[200], "0");
  assert.deepEqual(r.op, [0, 5]);
});

test("words", () => {
  assert.equal(plain("  Édward—WAIT, please! "), "edward wait please");
  assert.equal(plain("鋼の錬金術師"), "鋼の錬金術師");
  assert.equal(clock(761), "12:41");
  assert.equal(clock(3723), "1:02:03");
  assert.equal(clock(NaN), "0:00");
  assert.equal(clockSpoken(761), "12 minutes 41 seconds");
  assert.equal(clockSpoken(61), "1 minute 1 second");
  assert.equal(clockSpoken(0), "0 seconds");
});
