import { createEffect, on, onCleanup } from "solid-js";
import type { Mode, PlayerId } from "./types";
import { api, asFailure } from "./api";
import { mediaQ, usualMode } from "./data";
import { desk } from "./platform";
import { guardRoutes, navigate } from "./router";
import { demo, doctor, needAniCli, on as onServer, settings, toast } from "./state";

/** On a phone there is only ours, and a guest can't start one on the computer. */
const chosen = () => (desk ? settings().player : "app");
const nameOfPlayer = (id: PlayerId) => doctor()?.tools.find((t) => t.id === id)?.name ?? id;

/** Opens an episode in another program, from where it was left. */
export async function openIn(player: PlayerId, id: number, ep: string, mode: Mode, at?: number, action?: { label: string; run: () => void }): Promise<void> {
  if (needAniCli()) return;
  toast(`Opening episode ${ep} in ${nameOfPlayer(player)}…`, action);
  try {
    const pos = at ?? (await mediaQ.prefetch(id).then(() => mediaQ.peek(id)?.progress.find((x) => x.ep === ep && !x.done)?.pos)) ?? 0;
    await api.external({ id, ep, mode, player, pos });
  } catch (e) { toast(asFailure(e).message, { label: "Try again", run: () => void openIn(player, id, ep, mode, at, action) }); }
}

/** While a page is open, has the episode its play button leads to ready, once the page has been open for a moment. */
export function keepReady(next: () => { id: number; ep: string; mode: Mode } | undefined, after: number): void {
  const what = () => { const n = settings().prefetch && (demo() || doctor()?.ready) ? next() : undefined; return n && `${n.id}/${n.mode}/${n.ep}`; };
  createEffect(on([what, chosen], ([w, player]) => {
    const n = w && next();
    if (!n) return;
    const stop = new AbortController();
    const t = setTimeout(() => {
      if (player === "app") void import("./ready").then((m) => { if (!stop.signal.aborted) return m.makeReady(n, stop.signal); }).catch(() => {});
      else void api.prefetch(n);
    }, after);
    onCleanup(() => { clearTimeout(t); stop.abort(); });
  }));
}

/* ---------- the episode somebody is about to play ---------- */
/** Long enough that a pointer on its way somewhere else asks for nothing. */
const REST = 120;
/** The next one waits for the last, but not for ever. The server gives up an old guess for a new one. */
const APART = 1500;
let looking: { what: string; since: number } | undefined;
let waiting: string | undefined;
let later = 0;
/** What has been asked for lately. The server keeps links for half an hour. */
const asked = new Map<string, number>();
const playable = () => settings().prefetch && !location.pathname.startsWith("/watch/") && (demo() || doctor()?.ready);

/** Has the episode behind a link found, when the pointer rests on it or it is chosen. `now` when it is being pressed. */
export function intend(href: string, now = false): void {
  const url = new URL(href, location.href);
  const m = /^\/watch\/(\d+)\/([^/]+)$/.exec(url.pathname);
  if (!m || !playable()) return;
  const id = Number(m[1]);
  const ep = decodeURIComponent(m[2]!);
  const mode = (url.searchParams.get("mode") as Mode | null) ?? usualMode(id, ep);
  const what = `${id}/${mode}/${ep}`;
  const t = performance.now();
  if (t - (asked.get(what) ?? -Infinity) < 20 * 60_000) return;
  clearTimeout(later);
  const left = looking ? looking.since + APART - t : 0;
  if (!now && left > 0) { waiting = href; later = window.setTimeout(() => intend(href), left); return; }
  waiting = undefined;
  looking = { what, since: t };
  asked.set(what, t);
  void api.prefetch({ id, ep, mode });
}
onServer("resolve", (e) => {
  const what = `${e.id}/${e.mode}/${e.ep}`;
  if (e.state === "running") return;
  if (e.state === "failed") asked.delete(what); // pushed aside by a newer guess, or worth another try
  if (looking?.what !== what) return;
  looking = undefined;
  if (waiting) intend(waiting);
});
/** Listens for links to episodes anywhere on the page. */
export function watchIntent(): void {
  let over: Element | null = null;
  let rest = 0;
  const link = (e: Event) => (e.target as Element).closest?.<HTMLAnchorElement>("a[href^='/watch/']") ?? null;
  const on = (e: Event, ms: number) => {
    const a = link(e);
    if (a === over && ms) return;
    clearTimeout(rest);
    over = a;
    if (!a) { waiting = undefined; clearTimeout(later); }
    else if (ms) rest = window.setTimeout(() => intend(a.href), ms);
    else intend(a.href, true);
  };
  const opt = { passive: true, capture: true };
  document.addEventListener("pointerover", (e) => { if (e.pointerType !== "touch") on(e, REST); }, opt);
  document.addEventListener("pointerdown", (e) => { if (!e.button) on(e, 0); }, opt);
  // Arrow keys move the focus through whole rows of episodes, so this waits a little longer.
  document.addEventListener("focusin", (e) => on(e, REST * 2), opt);
}

let here = false;
/**
 * Every way to play is a link to /watch. Without ani-cli they lead to the panel that gets it,
 * and with another player chosen in settings they open there. A queue only plays in Serifu.
 */
export function guardPlaying(): void {
  guardRoutes((url) => {
    const m = /^\/watch\/(\d+)\/([^/]+)$/.exec(url.pathname);
    if (!m || location.pathname.startsWith("/watch/")) return false;
    if (needAniCli()) return true;
    const player = chosen();
    if (player === "app" || here || url.searchParams.has("queue")) return false;
    const t = url.searchParams.get("t");
    const mode = url.searchParams.get("mode") === "dub" ? "dub" : url.searchParams.has("mode") ? "sub" : settings().mode;
    const path = url.pathname + url.search;
    void openIn(player, Number(m[1]), decodeURIComponent(m[2]), mode, t === null ? undefined : Number(t), {
      label: "Play here instead", run: () => { here = true; void navigate(path); here = false; },
    });
    return true;
  });
}
