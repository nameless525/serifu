import { test } from "node:test";
import assert from "node:assert/strict";
import type { Episode, Server, Skip } from "../lib/types.ts";
import { countdownFor, endCardAt, episodeAfter, nextServer, pickLevel, pictureName, ranInto, skipAt } from "./rules.ts";

const ep = (n: string, o: Partial<Episode> = {}): Episode => ({ n, aired: true, ...o });
test("filler is passed over only when asked", () => {
  const eps = [ep("1"), ep("2", { filler: true }), ep("3", { filler: true }), ep("4"), ep("5", { aired: false })];
  assert.equal(episodeAfter(eps, "1", "2", false), "2");
  assert.equal(episodeAfter(eps, "1", "2", true), "4");
  assert.equal(episodeAfter(eps, "4", undefined, true), undefined);
  assert.equal(episodeAfter(undefined, "1", "2", true), "2");
});

const op: Skip = { kind: "op", s: 60, e: 150 };
const ed: Skip = { kind: "ed", s: 1300, e: 1390 };
test("skip button", () => {
  assert.equal(skipAt([op, ed], 59), undefined);
  assert.equal(skipAt([op, ed], 60), op);
  assert.equal(skipAt([op, ed], 148), undefined);
  assert.equal(skipAt([op, ed], 1310), ed);
});

test("automatic skipping only when playback runs into it", () => {
  assert.ok(ranInto(op, 59.9, 60.02));
  assert.ok(!ranInto(op, 20, 100), "a jump into the middle");
  assert.ok(!ranInto(op, 58, 59));
  assert.ok(!ranInto(op, 100, 60.5), "a jump back to the start is deliberate");
});

test("end card", () => {
  const said = (s: number, e: number) => ({ s, e, t: "x" });
  assert.equal(endCardAt(1450, [op, ed], [said(5, 7), said(1290, 1295)]), 1300);
  assert.equal(endCardAt(1450, [ed], [said(1400, 1410)]), 1410.5, "waits for the scene after the ending");
  assert.equal(endCardAt(1450, [ed], undefined), 1300);
  assert.equal(endCardAt(1450, [], [said(5, 1420)]), 1430);
  assert.equal(endCardAt(1450, [], [said(1440, 1449)]), 1446);
  assert.equal(endCardAt(0, [], []), Infinity);
  assert.equal(countdownFor(1300, 1450, 1), 10);
  assert.equal(countdownFor(1446, 1450, 2), 4);
});

test("quality", () => {
  const h = [360, 1080, 720];
  assert.equal(pickLevel(h, "auto"), -1);
  assert.equal(pickLevel(h, "best"), 1);
  assert.equal(pickLevel(h, "worst"), 0);
  assert.equal(pickLevel(h, "720"), 2);
  assert.equal(pickLevel(h, "480"), 0);
  assert.equal(pickLevel([1080, 720], "480"), 1);
});

test("names of picture sizes", () => {
  assert.equal(pictureName(1920, 750), 1080);
  assert.equal(pictureName(1280, 720), 720);
  assert.equal(pictureName(1680, 750), 1080);
  assert.equal(pictureName(848, 480), 480);
  assert.equal(pictureName(1440, 1080), 1080);
  assert.equal(pictureName(0, 0), 0);
});

test("servers", () => {
  const s = (name: string, ok: boolean, ms: number | null): Server => ({ name, label: name, kind: "hls", qualities: [], src: "", ms, ok });
  const list = [s("a", true, 90), s("b", false, 0), s("c", false, null)];
  assert.equal(nextServer(list, new Set())?.name, "a");
  assert.equal(nextServer(list, new Set(["a"]))?.name, "c");
  assert.equal(nextServer(list, new Set(["a", "c"]))?.name, "b");
  assert.equal(nextServer(list, new Set(["a", "b", "c"])), undefined);
});
