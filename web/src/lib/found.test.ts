import { test } from "node:test";
import assert from "node:assert/strict";
import { arrange, mergeFound, pieces, RECENT, remember, type Group, type Recent } from "./found.ts";
import type { Card, Found, FoundShow, Quote } from "./types.ts";

const show = (id: number, main: string, cover = ""): FoundShow => ({ card: { id, title: { main, romaji: "", native: "" }, cover, coverSmall: cover, color: { hue: 0, tint: 0 }, genres: [] } as Card });
const line = (n: number) => ({ key: `1/1/${n}`, line: `line ${n}` }) as Quote;
const found = (o: Partial<Found>): Found => ({ order: (["shows", "kinds", "people", "episodes", "lines"] as const).filter((p) => o[p]?.length), shows: [], kinds: [], people: [], episodes: [], lines: [], more: true, ...o });
const keys = (l: Group<{ key: string }>[]) => l.map((g) => `${g.title}: ${g.rows.map((r) => r.key).join(" ")}`);
const flat = (l: Group<{ key: string }>[]) => l.flatMap((g) => [g.title, ...g.rows.map((r) => r.key)]);

test("groups come in the order of the answer, and the later ones are shorter", () => {
  const f = found({ shows: Array.from({ length: 9 }, (_, i) => show(i, "Fate")), lines: [1, 2, 3, 4, 5].map(line), order: ["lines", "shows"] });
  assert.deepEqual(keys(arrange(f, "fate")), ["Lines: l1/1/1 l1/1/2 l1/1/3 l1/1/4 l1/1/5", "Shows: s0 s1 s2 s3 all"]);
  assert.equal(arrange(found({ shows: f.shows }), "fate")[0]!.rows.length, 7);
  assert.deepEqual(keys(arrange(found({ shows: [show(1, "Fate")] }), "fate")), ["Shows: s1"], "one show needs no way to all of them");
  assert.deepEqual(arrange(found({}), "fate"), []);
});

test("under a kind stand its shows, and the way to all of them leads to the kind", () => {
  const kinds = [{ label: "By MAPPA", query: "kind=studio%3Amappa&name=MAPPA", count: 122 }];
  const shows = Array.from({ length: 8 }, (_, i) => ({ card: show(i, "Any").card }));
  const f = { ...found({ kinds, shows }), order: ["kinds", "shows"] as Found["order"] };
  const all = arrange(f, "mappa")[1]!.rows;
  assert.equal(all.length, 7);
  assert.deepEqual(all.at(-1), { key: "all", kind: "all", of: kinds[0]!.query });
  assert.deepEqual(arrange(found({ shows: Array.from({ length: 5 }, (_, i) => show(i, "Fate")) }), "fate & co")[0]!.rows.at(-1), { key: "all", kind: "all", of: "q=fate+%26+co" });
});

test("a cover is filled in and nothing moves", () => {
  const a = found({ shows: [show(1, "Fate"), show(2, "Fate Zero")] });
  const b = found({ shows: [show(2, "Fate Zero", "two.jpg"), show(1, "Fate", "one.jpg")] });
  const out = mergeFound(arrange(a, "fate"), a, b, "fate");
  assert.deepEqual(keys(out), ["Shows: s1 s2"]);
  assert.deepEqual(out[0]!.rows.map((r) => r.kind === "show" && r.of.card.cover), ["one.jpg", "two.jpg"]);
});

test("new rows go to the end of their group, and what was cut stays cut", () => {
  const many = Array.from({ length: 8 }, (_, i) => show(i, "Fate"));
  const a = found({ shows: many, lines: [line(1)] });
  const b = found({ shows: [...many, show(50, "Fate Fifty")], people: [{ id: 3, name: "Fate", marks: [], role: "character" }], lines: [line(1)] });
  assert.deepEqual(keys(mergeFound(arrange(a, "fate"), a, b, "fate")), ["Shows: s0 s1 s2 s3 s4 s5 s50 all", "People: pc3", "Lines: l1/1/1"]);
});

test("nothing at or above the row that is held moves, wherever it is", () => {
  const a = found({ shows: [1, 2, 3, 4].map((i) => show(i, "Fate")), lines: [line(1), line(2)] });
  const b = found({ shows: [show(9, "Fate Nine"), ...a.shows], kinds: [{ label: "Magic", query: "kind=magic", count: 3 }], people: [{ id: 3, name: "Fate", marks: [], role: "person", query: "person=3" }], episodes: [], lines: [line(1), line(2), line(3)] });
  const own = { id: "own", title: "In Serifu", rows: [{ key: "home" }, { key: "week" }] };
  const on: Group<{ key: string }>[] = [...arrange(a, "fate"), own];
  const before = flat(on);
  for (const held of on.flatMap((g) => g.rows.map((r) => r.key))) {
    const now = flat(mergeFound(on, a, b, "fate", held));
    const upTo = before.indexOf(held) + 1;
    assert.deepEqual(now.slice(0, upTo), before.slice(0, upTo), held);
    assert.equal(new Set(now).size, now.length, `${held}: a row twice`);
    for (const k of [...before, "s9", "pp3", "kkind%3Dmagic", "l1/1/3"]) assert.ok(now.includes(k), `${held}: ${k} is gone`);
  }
});

test("a clearly better first show comes in on top, but only while nobody has touched the list", () => {
  const a = found({ shows: [show(1, "Frozen Rain")] });
  const b = found({ shows: [show(7, "Frieren"), show(1, "Frozen Rain")] });
  assert.deepEqual(keys(mergeFound(arrange(a, "frieren"), a, b, "frieren")), ["Shows: s7 s1"]);
  assert.deepEqual(keys(mergeFound(arrange(a, "frieren"), a, b, "frieren", "s1")), ["Shows: s1 s7"]);
  const c = found({ shows: [show(8, "Frieren Two"), show(7, "Frieren")] });
  const d = found({ shows: [show(7, "Frieren")] });
  assert.deepEqual(keys(mergeFound(arrange(d, "frieren"), d, c, "frieren")), ["Shows: s7 s8"], "it was right already");
});

test("so does a person, before shows that only sound like the name", () => {
  const shows = [show(1, "JoJo"), show(2, "Leviathan")];
  const a = found({ shows });
  const b = found({ shows, people: [{ id: 3, name: "Levi", marks: [], role: "character" }], order: ["people", "shows"] });
  assert.deepEqual(keys(mergeFound(arrange(a, "levi"), a, b, "levi")), ["People: pc3", "Shows: s1 s2"]);
  assert.deepEqual(keys(mergeFound(arrange(a, "levi"), a, b, "levi", "s1")), ["Shows: s1 s2", "People: pc3"]);
  const own = { id: "own", title: "In Serifu", rows: [{ key: "home" }] };
  assert.deepEqual(keys(mergeFound<{ key: string }>([own, ...arrange(a, "levi")], a, b, "levi")), ["In Serifu: home", "People: pc3", "Shows: s1 s2"]);
});

test("an empty list takes all of the later answer", () => {
  const a = found({});
  const b = found({ people: [{ id: 3, name: "Levi", marks: [[0, 4]], role: "character" }], shows: [show(1, "Levi")], order: ["people", "shows"] });
  assert.deepEqual(keys(mergeFound([], a, b, "levi")), ["People: pc3", "Shows: s1"]);
});

test("marks cut a text into pieces that make up the text again", () => {
  assert.deepEqual(pieces("Attack on Titan", [[0, 6], [10, 15]]), [{ t: "Attack", on: true }, { t: " on ", on: false }, { t: "Titan", on: true }]);
  assert.deepEqual(pieces("Frieren"), [{ t: "Frieren", on: false }]);
  assert.deepEqual(pieces("", [[0, 3]]), []);
  for (const m of [[[4, 9], [0, 5]], [[-3, 2]], [[5, 99]], [[3, 3]], [[6, 2]]] as [number, number][][]) assert.equal(pieces("進撃の巨人 Titan", m).map((p) => p.t).join(""), "進撃の巨人 Titan");
  assert.deepEqual(pieces("abc", [[0, 2], [1, 3]]).filter((p) => p.on).map((p) => p.t).join(""), "abc");
});

test("recent searches: the newest first, once each, eight at most", () => {
  let l: Recent[] = [];
  for (let i = 0; i < 12; i++) l = remember(l, `show ${i}`, `Show ${i}`);
  assert.equal(l.length, RECENT);
  assert.equal(l[0]!.q, "show 11");
  assert.deepEqual(remember([{ q: "fri", to: "Frieren" }, { q: "fate", to: "Fate" }], "frieren", "Frieren").map((r) => r.q), ["frieren", "fate"]);
  assert.deepEqual(remember([{ q: "fate", to: "Fate" }], "Fate", "Fate Zero"), [{ q: "Fate", to: "Fate Zero" }]);
  assert.deepEqual(remember([], "  ", "Fate"), []);
});
