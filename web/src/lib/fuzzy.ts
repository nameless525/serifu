/**
 * Finds the page's own things (commands, settings, a list in the library) also with mistakes in the words.
 * Shows, people and lines are found by the server, which knows far more ways to be wrong. Pure functions.
 */
import type { Mark } from "./types";

export interface Match {
  /** The lower the closer. 0 is the same name. */
  cost: number;
  /** How many letters had to be forgiven. */
  wrong: number;
  /** Which of the names, and the parts of it that were asked for. */
  at: number;
  marks: Mark[];
}
/** One word in the letters that count, and where each of them stood. */
interface Word { t: string; at: number[]; end: number[] }

const LETTER = /[\p{L}\p{N}]/u;
/** Scripts that put no spaces between words, so a word can start anywhere. */
const JOINED = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}\p{Script=Thai}]/u;
/** Words that help a question along. They count when they are there and are not missed. */
const LITTLE = new Set("a an and the of to in on for my me is are do does i it how where what when can change set turn make choose use go with".split(" "));

/** Without accents, case, width or punctuation. An apostrophe doesn't end a word. */
export function words(s: string): Word[] {
  const out: Word[] = [];
  let w: Word | undefined;
  let i = 0;
  for (const c of s) {
    const end = i + c.length;
    const plain = c.normalize("NFKD").replace(/\p{M}/gu, "").toLowerCase();
    if (LETTER.test(plain)) {
      if (!w) out.push((w = { t: "", at: [], end: [] }));
      for (const l of plain) { if (LETTER.test(l)) { w.t += l; for (let k = 0; k < l.length; k++) { w.at.push(i); w.end.push(end); } } }
    } else if (plain && !/^['’ʼ]$/.test(plain)) w = undefined;
    i = end;
  }
  return out;
}

/** Names are asked for again with every letter that is typed. */
const split = new Map<string, Word[]>();
function wordsOf(name: string): Word[] {
  let w = split.get(name);
  if (!w) { if (split.size > 9000) split.clear(); split.set(name, (w = words(name))); }
  return w;
}

/** Edits between `q` and the best beginning of `w`: a letter wrong, missing, too many, or two swapped. Over `most` is Infinity. */
export function edits(q: string, w: string, most: number): { n: number; len: number } {
  const no = { n: Infinity, len: 0 };
  if (q.length > w.length + most) return no;
  w = w.slice(0, q.length + most);
  let before: number[] = [];
  let last = Array.from({ length: w.length + 1 }, (_, j) => j);
  for (let i = 1; i <= q.length; i++) {
    const row = [i];
    let low = i;
    for (let j = 1; j <= w.length; j++) {
      let n = Math.min(last[j]! + 1, row[j - 1]! + 1, last[j - 1]! + Number(q[i - 1] !== w[j - 1]));
      if (i > 1 && j > 1 && q[i - 1] === w[j - 2] && q[i - 2] === w[j - 1]) n = Math.min(n, before[j - 2]! + 1);
      row.push(n);
      if (n < low) low = n;
    }
    if (low > most) return no;
    before = last;
    last = row;
  }
  // The whole word counts first, then the beginning that is about as long as what was typed.
  let len = w.length;
  for (let j = w.length; j >= 0; j--) if (last[j]! < last[len]! || (last[j] === last[len] && len !== w.length && Math.abs(j - q.length) < Math.abs(len - q.length))) len = j;
  return last[len]! > most ? no : { n: last[len]!, len };
}

interface Part { cost: number; wrong: number; hits: [word: number, from: number, to: number][] }
const HALF = 0.1; // only the beginning of the word was typed
const INSIDE = 0.3;
const SKIP = 0.25;

/** What `q` costs against the name's words from `from` on, `n` of them written as one: `w`. */
function one(q: string, name: Word[], from: number, n: number, w: string): Part | undefined {
  const hit = (cost: number, wrong: number, a: number, b: number): Part => {
    const hits: Part["hits"] = [];
    for (let k = from, o = 0; k < from + n; k++) { const l = name[k]!.t.length; const f = Math.max(0, a - o), t = Math.min(l, b - o); if (t > f) hits.push([k, f, t]); o += l; }
    return { cost: cost + (n - 1) * 0.05, wrong, hits };
  };
  if (w.startsWith(q)) return hit(w === q ? 0 : HALF, 0, 0, q.length);
  const inside = q.length > 3 || JOINED.test(q) ? w.indexOf(q) : -1;
  if (inside > 0) return hit(INSIDE, 0, inside, inside + q.length);
  const most = q.length < 4 || /\p{N}/u.test(q) || JOINED.test(q) ? 0 : q.length < 8 ? 1 : 2;
  if (!most) return;
  const e = edits(q, w, most);
  if (e.n > most) return;
  return hit(e.n + (e.len === w.length ? 0 : HALF) + (q[0] === w[0] ? 0 : 0.2), e.n, 0, e.len);
}

function against(q: Word[], name: Word[]): Omit<Match, "at"> | undefined {
  const best = (t: string): Part | undefined => {
    let b: Part | undefined;
    for (let i = 0; i < name.length; i++) {
      // Another word is only joined on while the ones before it are too short.
      for (let n = 1, w = name[i]!.t; ; w += name[i + n++]!.t) {
        const p = one(t, name, i, n, w);
        if (p && (!b || p.cost < b.cost)) b = p;
        if (n > 2 || w.length >= t.length || i + n >= name.length) break;
      }
    }
    return b;
  };
  /** The cheapest way for everything from word `i` on. */
  const from: (Part | undefined)[] = Array(q.length + 1);
  from[q.length] = { cost: 0, wrong: 0, hits: [] };
  for (let i = q.length - 1; i >= 0; i--) {
    const take = (p: Part | undefined, rest: Part | undefined) => { if (p && rest && !(from[i] && from[i]!.cost <= p.cost + rest.cost)) from[i] = { cost: p.cost + rest.cost, wrong: p.wrong + rest.wrong, hits: [...p.hits, ...rest.hits] }; };
    take(best(q[i]!.t), from[i + 1]);
    if (i + 1 < q.length) { const p = best(q[i]!.t + q[i + 1]!.t); take(p && { ...p, cost: p.cost + 0.05 }, from[i + 2]); }
    if (LITTLE.has(q[i]!.t)) take({ cost: SKIP, wrong: 0, hits: [] }, from[i + 1]);
  }
  let all = from[0];
  // "hxh": the first letters. A guess, so it counts as a mistake.
  if (q.length === 1 && q[0]!.t.length > 2 && name.map((w) => w.t[0]).join("").startsWith(q[0]!.t) && !(all && !all.wrong)) all = { cost: 0.5, wrong: 1, hits: [...q[0]!.t].map((_, i) => [i, 0, 1]) };
  if (!all?.hits.length) return;
  const got = new Set<string>();
  for (const [w, a, b] of all.hits) for (let k = a; k < b; k++) got.add(`${w} ${k}`);
  const letters = name.reduce((n, w) => n + w.t.length, 0);
  const marks: Mark[] = [];
  name.forEach((w, i) => w.at.forEach((a, k) => {
    if (!got.has(`${i} ${k}`)) return;
    const last = marks.at(-1);
    if (last && (a <= last[1] || got.has(`${i} ${k - 1}`))) last[1] = Math.max(last[1], w.end[k]!); else marks.push([a, w.end[k]!]);
  }));
  return { cost: all.cost + 0.2 * (1 - got.size / letters) + (all.hits.some(([w]) => !w) ? 0 : 0.05), wrong: all.wrong, marks };
}

/** How well the words fit the best of the names. Undefined when a word fits none of it. */
export function match(query: string, names: readonly string[], q = words(query)): Match | undefined {
  let best: Match | undefined;
  if (q.length) names.forEach((n, at) => { const m = against(q, wordsOf(n)); if (m && !(best && best.cost <= m.cost)) best = { ...m, at }; });
  return best;
}

/** The items that fit, the best first. Those that only fit with a mistake are left out as soon as one fits without. */
export function pick<T>(query: string, items: readonly T[], names: (item: T) => readonly string[]): { item: T; match: Match }[] {
  const q = words(query);
  const all = items.flatMap((item) => { const m = match(query, names(item), q); return m ? [{ item, match: m }] : []; });
  const right = all.filter((x) => !x.match.wrong);
  return (right.length ? right : all).sort((a, b) => a.match.cost - b.match.cost);
}
