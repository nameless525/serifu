/**
 * What the search window draws of an answer, and how a fuller answer goes into the one on screen without
 * moving what somebody is about to press. Pure functions: no DOM, no signals.
 */
import { match } from "./fuzzy.ts";
import type { Found, FoundEpisode, FoundKind, FoundPerson, FoundShow, Mark, Quote } from "./types";

export type Row =
  | { key: string; kind: "show"; of: FoundShow }
  | { key: string; kind: "kind"; of: FoundKind }
  | { key: string; kind: "person"; of: FoundPerson }
  | { key: string; kind: "episode"; of: FoundEpisode }
  | { key: string; kind: "line"; of: Quote }
  /** All that fits, in Browse. `of` goes after /browse?. */
  | { key: "all"; kind: "all"; of: string };
export interface Group<R extends { key: string } = Row> { id: string; title: string; rows: R[] }
type Part = Found["order"][number];

const TITLE: Record<Part, string> = { shows: "Shows", kinds: "Browse", people: "People", episodes: "Episodes", lines: "Lines" };
/** Rows of a group when it leads, and further down. The first screen should have something of every group. */
const MOST: Record<Part, [first: number, later: number]> = { shows: [6, 4], kinds: [5, 3], people: [5, 3], episodes: [5, 3], lines: [6, 3] };
/** From how many shows on there is a way to all of them. */
const MANY = 4;
/** What a fuller answer may add to a group. */
const ADDED = 4;

const rowsOf: { [P in Part]: (f: Found) => Row[] } = {
  shows: (f) => f.shows.map((of) => ({ key: `s${of.card.id}`, kind: "show", of })),
  kinds: (f) => f.kinds.map((of) => ({ key: `k${encodeURIComponent(of.query)}`, kind: "kind", of })),
  people: (f) => f.people.map((of) => ({ key: `p${of.role[0]}${of.id}`, kind: "person", of })),
  episodes: (f) => f.episodes.map((of) => ({ key: `e${of.id}/${of.ep}`, kind: "episode", of })),
  lines: (f) => f.lines.map((of) => ({ key: `l${of.key}`, kind: "line", of })),
};
/** Shows without a mark are there for their kind, not for their name. */
const ofKind = (f: Found) => !!f.kinds.length && f.order[0] === "kinds" && f.shows.some((s) => !s.marks?.length && !s.also);
const all = (f: Found, q: string): Row => ({ key: "all", kind: "all", of: ofKind(f) ? f.kinds[0]!.query : new URLSearchParams({ q }).toString() });

/** The first answer to some words, as groups. */
export function arrange(f: Found, q: string): Group[] {
  const order = f.order.filter((p) => f[p].length);
  return order.map((p, i) => {
    const rows = rowsOf[p](f).slice(0, MOST[p][i && !(p === "shows" && ofKind(f)) ? 1 : 0]);
    return { id: p, title: TITLE[p], rows: p === "shows" && f.shows.length >= MANY ? [...rows, all(f, q)] : rows };
  });
}

/** The names of the first hit. */
export function leading(f: Found): string[] | undefined {
  const s = f.shows[0];
  switch (f.order.find((p) => f[p].length)) {
    case "shows": return [s!.card.title.main, s!.card.title.romaji, s!.card.title.native, s!.also?.name ?? ""];
    case "kinds": return [f.kinds[0]!.label];
    case "people": return [f.people[0]!.name];
    case "episodes": return [f.episodes[0]!.name];
    case "lines": return [f.lines[0]!.line];
  }
}
/** Whether the first hit of a fuller answer is what was meant, and the first one on screen isn't. */
function better(q: string, now: Found, then: Found): boolean {
  const cost = (f: Found) => match(q, leading(f) ?? [])?.cost ?? 3;
  return cost(now) < 0.5 && cost(then) - cost(now) > 0.5;
}

/**
 * Puts a fuller answer to the same words into the groups on screen. Rows keep their place and take what is new
 * about them (a cover). New ones go below: at the end of their group, or in one of their own further down when
 * their group stands above `held`, the row that is chosen or under the pointer. `was` is the answer on screen.
 * Without `held` nobody has touched the list yet, and a clearly better first hit may still come in on top.
 */
export function mergeFound<R extends { key: string }>(on: Group<R | Row>[], was: Found, f: Found, q: string, held?: string): Group<R | Row>[] {
  const old = new Set(on.flatMap((g) => g.rows.map((r) => r.key)));
  const before = new Set(f.order.flatMap((p) => rowsOf[p](was).map((r) => r.key)));
  const news = new Map(f.order.flatMap((p) => rowsOf[p](f).map((r) => [r.key, r] as const)));
  const out = on.map((g) => ({ ...g, rows: g.rows.map((r) => news.get(r.key) ?? r) }));
  const holds = Math.max(0, out.findIndex((g) => g.rows.some((r) => r.key === held)));
  const parts = f.order.filter((p) => f[p].length);

  // The page's own things lead only when they were asked for by name.
  const top = parts[0] && !held && !(on[0] && !(on[0].id in TITLE)) && better(q, f, was) ? parts[0] : undefined;
  for (const p of parts) {
    // What was cut from the first answer stays cut: "Show all" has it.
    const fresh = rowsOf[p](f).filter((r) => !old.has(r.key) && !before.has(r.key)).slice(0, ADDED);
    if (!fresh.length) continue;
    const i = out.findIndex((g) => g.id === p);
    const g = out[i];
    const end = g ? g.rows.findIndex((r) => r.key === "all") : -1;
    if (g && i >= holds && !(held === "all" && end >= 0)) g.rows.splice(end < 0 ? g.rows.length : end, 0, ...fresh);
    else if (g) out.splice(after(out, holds), 0, { id: `${p}+`, title: `More ${TITLE[p].toLowerCase()}`, rows: fresh });
    else out.splice(after(out, holds, parts.slice(0, parts.indexOf(p))), 0, { id: p, title: TITLE[p], rows: fresh });
  }
  if (top) {
    const i = out.findIndex((g) => g.id === top);
    const g = i < 0 ? { id: top, title: TITLE[top], rows: [] } : out.splice(i, 1)[0]!;
    const best = rowsOf[top](f)[0]!;
    out.unshift({ ...g, rows: [best, ...g.rows.filter((r) => r.key !== best.key)] });
  }
  return out.filter((g) => g.rows.length);
}
/** Where a new group goes: under the one that is held, after the groups that come before it or all that the server found, and above the page's own. */
function after(l: Group<{ key: string }>[], holds: number, first?: string[]): number {
  let at = 0;
  l.forEach((g, i) => { if (first ? first.includes(g.id) : g.id.replace("+", "") in TITLE) at = i + 1; });
  return l.length ? Math.max(holds + 1, at) : 0;
}

/** A text in pieces, those that were asked for marked. Marks that overlap, are out of order or don't fit do no harm. */
export function pieces(text: string, marks: readonly Mark[] = []): { t: string; on: boolean }[] {
  const out: { t: string; on: boolean }[] = [];
  let at = 0;
  for (const [a, b] of [...marks].sort((x, y) => x[0] - y[0])) {
    const from = Math.max(at, a), to = Math.min(text.length, b);
    if (to <= from) continue;
    if (from > at) out.push({ t: text.slice(at, from), on: false });
    out.push({ t: text.slice(from, to), on: true });
    at = to;
  }
  if (at < text.length) out.push({ t: text.slice(at), on: false });
  return out;
}

/* ---------- recent searches ---------- */
/** What was typed, and what it led to. */
export interface Recent { q: string; to: string }
export const RECENT = 8;
/** The newest first. Other words for the same thing, or half of them, are not kept twice. */
export function remember(l: readonly Recent[], q: string, to: string): Recent[] {
  const same = q.trim().toLowerCase();
  return !same ? [...l] : [{ q: q.trim(), to }, ...l.filter((r) => r.to !== to && r.q.toLowerCase() !== same)].slice(0, RECENT);
}
