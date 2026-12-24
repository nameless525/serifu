import assert from "node:assert/strict";
import { test } from "node:test";
import { indexCues } from "./cues.ts";
import { chainLabel, covers, episodeLabel, furthest, isAhead, linesReached, resumePicture, resumeTitle, shows, showsAfter, stageOf, stageOfResume, visible } from "./spoilers.ts";
import type { Card, Episode, Resume } from "./types.ts";

const ep: Episode = { n: "15", title: "He Dies", synopsis: "He dies.", still: "/dead.jpg", aired: true, filler: true, ribbon: { bars: "1", len: 1 } };
const seen = (stage: Parameters<typeof visible>[1], hide = true) => Object.entries(visible(ep, stage, hide)).filter(([, v]) => v).map(([k]) => k);

test("how far someone is with an episode", () => {
  assert.equal(stageOf(undefined), "new");
  assert.equal(stageOf({ pos: 0, done: false }), "new");
  assert.equal(stageOf({ pos: 3, done: false }), "started");
  assert.equal(stageOf({ pos: 0, done: true }), "done"); // marked by hand
  assert.equal(stageOf({ pos: 60, done: true }), "done"); // watching it again
});
test("an episode shows more the further it was watched", () => {
  assert.deepEqual(seen("new"), []);
  assert.deepEqual(seen("started"), ["title", "ribbon"]);
  assert.deepEqual(seen("done"), ["title", "synopsis", "still", "ribbon"]);
});
test("with the setting off everything is shown", () => {
  for (const s of ["new", "started", "done"] as const) assert.equal(seen(s, false).length, 4);
  assert.deepEqual(visible(undefined, "new", false), { title: undefined, synopsis: undefined, still: undefined, ribbon: undefined });
  assert.equal(shows("text", "new", false), true);
});
test("a way to look is offered only when something is covered", () => {
  assert.equal(covers(ep, "new"), true);
  assert.equal(covers(ep, "started"), true);
  assert.equal(covers(ep, "done"), false);
  assert.equal(covers({ n: "1", aired: true }, "new"), false);
  assert.equal(covers({ n: "1", aired: true, title: "Dawn" }, "started"), false);
});

const r = (o: Partial<Resume>): Resume => ({ card: { cover: "/cover.jpg" } as Card, kind: "paused", ep: "3", epTitle: "He Dies", pos: 300, dur: 1400, at: 0, mode: "sub", still: "/dead.jpg", stillKind: "episode", ...o });
test("Home and history", () => {
  assert.equal(stageOfResume(r({ kind: "next", pos: 0 })), "new");
  assert.equal(stageOfResume(r({})), "started");
  assert.equal(stageOfResume(r({ pos: 1260 })), "done");
  assert.equal(stageOfResume(r({ dur: 0 })), "started");
  assert.equal(resumeTitle(r({ kind: "next" }), true), undefined);
  assert.equal(resumeTitle(r({ kind: "next" }), false), "He Dies");
  assert.equal(resumeTitle(r({}), true), "He Dies");
  assert.deepEqual(resumePicture(r({}), true), { src: "/cover.jpg", cover: true });
  assert.deepEqual(resumePicture(r({ kind: "next" }), true), { src: "/cover.jpg", cover: true });
  assert.deepEqual(resumePicture(r({}), false), { src: "/dead.jpg", cover: false });
  assert.deepEqual(resumePicture(r({ pos: 1390 }), true), { src: "/dead.jpg", cover: false });
  for (const stillKind of ["frame", "banner"] as const) assert.deepEqual(resumePicture(r({ stillKind, still: "/x.jpg" }), true), { src: "/x.jpg", cover: false });
});
test("marks appear only when asked for", () => {
  assert.equal(episodeLabel(ep, false), "");
  assert.equal(episodeLabel(ep, true), "Filler");
  assert.equal(episodeLabel({ recap: true }, false), "");
  assert.equal(episodeLabel({ recap: true }, true), "Recap");
  assert.equal(episodeLabel({}, true), "");
  assert.deepEqual((["main", "side", "alternative", "summary"] as const).map((k) => chainLabel(k, false)), [undefined, "Side story", "Another telling", undefined]);
  assert.equal(chainLabel("summary", true), "Recap, fine to skip");
});

const ix = indexCues([{ s: 10, e: 12, t: "a" }, { s: 20, e: 22, t: "b" }, { s: 30, e: 32, t: "c" }]);
test("lines are readable up to the furthest point", () => {
  assert.equal(furthest(25, 5, false), 25); // went back
  assert.equal(furthest(5, 25, false), 25); // played or jumped on
  assert.equal(furthest(NaN, 0, false), 0);
  assert.deepEqual([0, 9, 10, 25, 30, 99].map((t) => linesReached(ix, t)), [0, 0, 1, 2, 3, 3]);
  assert.equal(linesReached(ix, furthest(0, 0, true)), 3); // finished, or hiding is off
  assert.equal(isAhead(25.4, 25), false);
  assert.equal(isAhead(26, 25), true);
  assert.equal(isAhead(26, furthest(0, 25, true)), false);
});
test("the line after a saved one waits for the end of the episode", () => {
  assert.equal(showsAfter("started", true), false);
  assert.equal(showsAfter("done", true), true);
  assert.equal(showsAfter("new", false), true);
});
