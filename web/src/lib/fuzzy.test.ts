import { test } from "node:test";
import assert from "node:assert/strict";
import { edits, match, pick } from "./fuzzy.ts";

const shown = (q: string, name: string) => match(q, [name])?.marks.map(([a, b]) => name.slice(a, b)).join("|");
const fits = (q: string, name: string) => !!match(q, [name]);

test("letters missing, doubled, wrong and swapped are one edit each", () => {
  for (const w of ["frieren", "friern", "frierren", "frueren", "fireren".replace(" ", ""), "frierne"]) assert.equal(edits(w, "frieren", 2).n, w === "frieren" ? 0 : 1, w);
  assert.equal(edits("frxxren", "frieren", 1).n, Infinity);
  assert.deepEqual(edits("subt", "subtitles", 1), { n: 0, len: 4 });
});

test("one mistake from 4 letters, two from 8", () => {
  assert.ok(fits("hme", "Home") === false);
  assert.ok(fits("hoem", "Home"));
  assert.ok(!fits("dwnload", "Download".slice(0, 3)));
  assert.ok(fits("libary", "Library"));
  assert.ok(!fits("lbary", "Library"));
  assert.ok(fits("sutbitels", "Subtitles"));
  assert.ok(!fits("720p", "1080p"), "numbers are never guessed");
});

test("beginnings, joined and split words, any order", () => {
  assert.ok(fits("sub si", "Subtitle size"));
  assert.ok(fits("size subtitle", "Subtitle size"));
  assert.ok(fits("subtitlesize", "Subtitle size"));
  assert.ok(fits("sub title", "Subtitle size"));
  assert.ok(fits("spyxfamily", "SPY x FAMILY"));
  assert.ok(!fits("size theme", "Subtitle size"));
});

test("little words are not missed, but don't find anything alone", () => {
  assert.ok(fits("where is the library", "Library"));
  assert.ok(fits("attack of titan", "Attack on Titan"));
  assert.ok(!fits("the", "Library"));
});

test("accents, width, apostrophes and other scripts", () => {
  assert.equal(shown("pokemon", "Pokémon"), "Pokémon");
  assert.equal(shown("journeys end", "Frieren: Beyond Journey’s End"), "Journey’s|End");
  assert.equal(shown("spy", "ＳＰＹ×FAMILY"), "ＳＰＹ");
  assert.equal(shown("錬金", "鋼の錬金術師"), "錬金");
  assert.equal(shown("ヒロ", "僕のヒーローアカデミア"), undefined);
});

test("marks are the letters that were asked for", () => {
  assert.equal(shown("att tit", "Attack on Titan"), "Att|Tit");
  assert.equal(shown("atack titan", "Attack on Titan"), "Attack|Titan");
  assert.equal(shown("hxh", "Hunter x Hunter (2011)"), "H|x|H");
  assert.equal(shown("onepunch", "One-Punch Man"), "One|Punch");
});

test("the closest comes first, and a mistake only counts when nothing fits without one", () => {
  const names = (q: string, l: string[]) => pick(q, l, (x) => [x]).map((x) => x.item);
  assert.deepEqual(names("home", ["Homely Things", "At Home", "Home", "Come In"]), ["Home", "At Home", "Homely Things"]);
  assert.deepEqual(names("hpme", ["Homely Things", "Home"]), ["Home", "Homely Things"]);
  assert.deepEqual(names("", ["Home"]), []);
  assert.deepEqual(names("?!", ["Home"]), []);
});

test("a long list is filtered while somebody types", () => {
  const many = Array.from({ length: 3000 }, (_, i) => ({ n: [`The Long Way Down to Number ${i}`, `Nagai Michi ${i}`, `長い道${i}`] }));
  // The best of a few, so that a busy computer doesn't fail it.
  const took = Array.from({ length: 6 }, () => { const t = performance.now(); assert.equal(pick("numbr 299", many, (x) => x.n).length, 11); return performance.now() - t; });
  assert.ok(Math.min(...took) < 120, `${Math.min(...took)} ms`);
});
