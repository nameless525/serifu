import { batch, createComputed, createMemo, createSignal, onCleanup, untrack, type Accessor } from "solid-js";
import { api, asFailure, isAbort, type ApiFailure, type SearchParams } from "./api";
import { share } from "./share";
import { boot, on, settings } from "./state";
import { weekStart } from "./time";
import type { Card, Mode, Quote } from "./types";

/** One cached answer. */
interface Slot<T> {
  data: Accessor<T | undefined>;
  setData: (v: T | undefined) => void;
  error: Accessor<ApiFailure | undefined>;
  setError: (e: ApiFailure | undefined) => void;
  at: number;
  users: number;
  going?: Promise<T>;
}
export interface Live<T> {
  data: Accessor<T | undefined>;
  /** Set only while there is nothing to show. A failed refresh keeps the old answer. */
  error: Accessor<ApiFailure | undefined>;
  refetch: () => void;
}

/** A small stale-while-revalidate cache: show what we have, refresh behind it. */
class Query<K extends string | number, T> {
  private slots = new Map<K, Slot<T>>();
  private get: (k: K) => Promise<T>;
  private ttl: number;
  constructor(get: (k: K) => Promise<T>, ttlSeconds: number) { this.get = get; this.ttl = ttlSeconds * 1000; }

  private slot(k: K): Slot<T> {
    let s = this.slots.get(k);
    if (!s) {
      if (this.slots.size > 80) for (const [old, o] of this.slots) if (!o.users && !o.going) { this.slots.delete(old); break; }
      const [data, setData] = createSignal<T>();
      const [error, setError] = createSignal<ApiFailure>();
      s = { data, setData: (v) => setData(() => v), error, setError, at: 0, users: 0 };
      this.slots.set(k, s);
    }
    return s;
  }
  private fetch(k: K, s = this.slot(k)): Promise<T> {
    return (s.going ??= this.get(k).then(
      (v) => { batch(() => { const old = untrack(s.data); s.setData(old === undefined ? v : share(old, v)); s.setError(undefined); }); s.at = Date.now(); return v; },
      (e) => { if (!isAbort(e) && untrack(s.data) === undefined) s.setError(asFailure(e)); throw e; },
    ).finally(() => { s.going = undefined; }));
  }
  /** Fetches unless a fresh answer is here already. */
  prefetch = (k: K = "" as K): Promise<unknown> => {
    const s = this.slot(k);
    if (untrack(s.data) !== undefined) {
      if (Date.now() - s.at > this.ttl) void this.fetch(k, s).catch(() => {});
      return Promise.resolve();
    }
    return this.fetch(k, s);
  };
  use(key: Accessor<K | undefined> = () => "" as K): Live<T> {
    const cur = createMemo(() => { const k = key(); return k === undefined ? undefined : ([k, this.slot(k)] as const); }, undefined, { equals: (a, b) => a?.[0] === b?.[0] && a?.[1] === b?.[1] });
    createComputed(() => {
      const c = cur();
      if (!c) return;
      c[1].users++;
      untrack(() => { this.prefetch(c[0]).catch(() => {}); });
      onCleanup(() => { c[1].users--; });
    });
    return {
      data: () => cur()?.[1].data(),
      error: () => cur()?.[1].error(),
      refetch: () => { const c = untrack(cur); if (c) { c[1].setError(undefined); void this.fetch(c[0], c[1]).catch(() => {}); } },
    };
  }
  peek = (k: K = "" as K) => { const s = this.slots.get(k); return s && untrack(s.data); };
  /** Puts an answer in place, from a server event or for an optimistic change. */
  put(k: K, v: T) { const s = this.slot(k); const old = untrack(s.data); s.setData(old === undefined ? v : share(old, v)); s.setError(undefined); s.at = Date.now(); }
  patch(k: K, f: (v: T) => T) { const s = this.slots.get(k); const v = s && untrack(s.data); if (s && v !== undefined) s.setData(share(v, f(v))); }
  patchAll(f: (v: T) => T) { batch(() => { for (const k of this.slots.keys()) this.patch(k, f); }); }
  /** Everything here is out of date: refetch what is on screen now, the rest when next asked. */
  stale() { for (const [k, s] of this.slots) { s.at = 0; if (s.users) void this.fetch(k, s).catch(() => {}); } }
}

export interface Pages { items: Card[]; page: number; more: boolean }
/** "genre=Action&sort=trending" as search parameters. */
export function toSearch(query: string): SearchParams {
  const p = new URLSearchParams(query);
  const one = (k: string) => p.get(k) || undefined;
  return { q: one("q"), kind: p.getAll("kind"), person: one("person"), from: one("from"), to: one("to"), genre: p.getAll("genre"), year: one("year"), season: one("season"), format: one("format"), status: one("status"), sort: one("sort") };
}
/** One name for each set of filters. The page promises an order, so it is always sent: the server's own default is another one. */
export function browseKey(q: URLSearchParams): string {
  const p = new URLSearchParams([...q].filter(([, v]) => v));
  p.set("sort", sortOf(p));
  p.delete("name"); // only for the page
  p.sort();
  return p.toString();
}
/** Whether Serifu's own list of titles answers, which knows how well known a show is but not what is trending. */
export const byTitles = (p: URLSearchParams) => ["q", "kind", "person", "from", "to"].some((k) => p.get(k));
/** The order when the address names none: words are asked for the best match. */
export const sortOf = (p: URLSearchParams) => { const s = p.get("sort"); return s && !(s === "trending" && byTitles(p)) ? s : p.get("q") ? "match" : byTitles(p) ? "popular" : "trending"; };
const unique = (items: Card[]) => { const seen = new Set<number>(); return items.filter((c) => !seen.has(c.id) && seen.add(c.id)); };

/** Cards that have been on screen, so a title page can open with its cover and name before its answer is in. */
export const seen = new Map<number, Card>();
export const homeQ = new Query<string, Awaited<ReturnType<typeof api.home>>>(() => api.home(), 120);
export const mediaQ = new Query((id: number) => api.media(id), 300);
export const chainQ = new Query((id: number) => api.chain(id), 3600);
export const weekQ = new Query((from: number) => api.week(from || weekStart(Date.now() / 1000)), 600);
export const libraryQ = new Query<string, Awaited<ReturnType<typeof api.library>>>(() => api.library(), 30);
export const savedQ = new Query<string, Awaited<ReturnType<typeof api.saved>>>(() => api.saved(), 30);
export const downloadsQ = new Query<string, Awaited<ReturnType<typeof api.downloads>>>(() => api.downloads(), 30);
export const searchQ = new Query<string, Pages>(async (query) => { const r = await api.search(toSearch(query)); return { ...r, items: unique(r.items) }; }, 900);

const loadingMore = new Set<string>();
/** Adds the next page to a search. Resolves false when there was nothing to add. */
export async function loadMore(query: string): Promise<boolean> {
  const have = searchQ.peek(query);
  if (!have?.more || loadingMore.has(query)) return false;
  loadingMore.add(query);
  try {
    const next = await api.search({ ...toSearch(query), page: have.page + 1 });
    searchQ.patch(query, (v) => ({ items: unique([...v.items, ...next.items]), page: next.page, more: next.more && next.items.length > 0 }));
    return true;
  } finally { loadingMore.delete(query); }
}

if (boot?.home) homeQ.put("", boot.home);
on("home", (e) => homeQ.put("", e.home));
on("library", () => libraryChanged());
on("download", (e) => downloadsQ.patch("", (l) => (l.some((d) => d.key === e.item.key) ? l.map((d) => (d.key === e.item.key ? e.item : d)) : [e.item, ...l])));
on("download-gone", (e) => downloadsQ.patch("", (l) => l.filter((d) => d.key !== e.key)));
on("has", (e) => mediaQ.patch(e.id, (m) => ({ ...m, has: { ...m.has, [e.mode]: e.eps } })));

/** A line that was just saved, newest first as the server lists them. */
export const keepLine = (q: Quote) => { if (savedQ.peek()) savedQ.patch("", (l) => [q, ...l.filter((x) => x.key !== q.key)]); else savedQ.stale(); };

/** The voices an episode opens with when its link doesn't say. */
export const usualMode = (id: number, ep: string): Mode => {
  const m = mediaQ.peek(id);
  return m?.progress.find((p) => p.ep === ep)?.mode ?? m?.resume?.mode ?? untrack(settings).mode;
};

/** Call after a change to the list or to progress: whatever is on screen catches up. */
export function libraryChanged() { homeQ.stale(); mediaQ.stale(); libraryQ.stale(); }
