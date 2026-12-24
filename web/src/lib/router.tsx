import { createSignal, splitProps, type Component, type JSX } from "solid-js";

/* ---------- table ---------- */
export type Params = Record<string, string>;
export interface RouteDef {
  /** "/title/:id" */
  path: string;
  /** Which spine label is current. */
  tab?: string;
  load: () => Promise<{ default: Component<never> }>;
  /** Starts fetching what the page needs. Called when its link is touched, and on navigation. */
  data?: (params: Params, query: URLSearchParams) => Promise<unknown> | void;
}
export interface Route { path: string; def: RouteDef | null; params: Params; query: URLSearchParams; key: number }

let table: RouteDef[] = [];
const views = new Map<RouteDef, Component<never>>();
/** The component for a route whose code has arrived. */
export const viewOf = (def: RouteDef | null) => (def ? views.get(def) : undefined);

function match(url: URL): { def: RouteDef | null; params: Params } {
  const parts = url.pathname.replace(/\/+$/, "").split("/");
  for (const def of table) {
    const want = def.path.replace(/\/+$/, "").split("/");
    if (want.length !== parts.length) continue;
    const params: Params = {};
    if (want.every((w, i) => (w[0] === ":" ? ((params[w.slice(1)] = decodeURIComponent(parts[i])), parts[i] !== "") : w === parts[i]))) return { def, params };
  }
  return { def: null, params: {} };
}

/* ---------- current route ---------- */
interface Place { key: number; from?: string }
const place = (): Place => (history.state as Place | null) ?? { key: 0 };
/** Where each history entry was left: how far down, and on which link. */
const left = new Map<number, { y: number; href?: string }>();
const leave = (key: number) => left.set(key, { y: scrollY, href: document.activeElement?.closest?.("main a[href]")?.getAttribute("href") ?? undefined });
let lastKey = Date.now();
/** The newest entry made since the page was loaded. */
let newest = 0;
/** Key of the history entry on screen, so its scroll position can be kept when it is left. */
let at = 0;

function read(url = new URL(location.href)): Route {
  return { path: url.pathname, ...match(url), query: url.searchParams, key: place().key };
}
const [route, setRoute] = createSignal<Route>({ path: location.pathname, def: null, params: {}, query: new URLSearchParams(location.search), key: 0 });
const [settled, setSettled] = createSignal(false);
/** False until the first route's code is in. */
export { settled };
/** The current route. Read it inside JSX or an effect to follow changes. */
export const useRoute = () => route;

/** Where the page being opened will be scrolled to, for long lists that only make what is near. */
export const landing = { y: 0 };

const loadView = (def: RouteDef) => views.has(def) ? Promise.resolve() : def.load().then((m) => { views.set(def, m.default); });
const nap = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** Fetches a route's code and data ahead of time. Safe to call often. */
export function preload(href: string) {
  const url = new URL(href, location.href);
  if (url.origin !== location.origin) return;
  const { def, params } = match(url);
  if (!def) return;
  void loadView(def).catch(() => {});
  void def.data?.(params, url.searchParams)?.catch(() => {});
}

/* ---------- moving ---------- */
export type Transition = boolean | "none";
export interface NavOptions {
  replace?: boolean;
  /** Default true. false changes the page without a view transition. */
  transition?: Transition;
  /** The element that was pressed: its [data-morph] picture is carried into the next page. */
  from?: Element | null;
  /** Keep the scroll position (filters in the URL). */
  keepScroll?: boolean;
}
const still = matchMedia("(prefers-reduced-motion: reduce)");
let turn = 0;

let lost = () => {};
/** `f` runs when a page's code could not be fetched and the old page stays. */
export const onLost = (f: () => void) => { lost = f; };
/** Fetches the code of every page but the player, so the next move waits for nothing. */
export const warm = () => { for (const d of table) if (!d.path.startsWith("/watch")) void loadView(d).catch(() => {}); };

/** Finds the picture to carry between two pages. Pictures are marked data-morph="cover:123". */
function carry(key: string | undefined, within: ParentNode = document): HTMLElement | undefined {
  if (!key) return;
  const all = within.querySelectorAll<HTMLElement>(`[data-morph="${key}"]`);
  for (const el of all) {
    const r = el.getBoundingClientRect();
    if (r.width && r.bottom > 0 && r.top < innerHeight) return el;
  }
}
const morphKeys = (path: string): string[] => {
  const t = /^\/title\/(\d+)/.exec(path);
  if (t) return [`cover:${t[1]}`];
  const w = /^\/watch\/(\d+)/.exec(path);
  return w ? [`still:${w[1]}`] : [];
};

async function go(next: Route, commit: () => void, o: NavOptions & { scroll: number; focus?: string }) {
  const mine = ++turn;
  const prev = route();
  if (next.def) {
    const data = next.def.data?.(next.params, next.query);
    // Code is local and fast. Data gets a moment, then the page shows its own skeleton.
    try { await Promise.all([loadView(next.def), data ? Promise.race([data.catch(() => {}), nap(90)]) : undefined]); }
    catch { if (mine === turn) lost(); return; }
  }
  if (mine !== turn) return;
  const change = () => {
    landing.y = o.scroll;
    commit();
    setRoute(next);
    setSettled(true);
    if (!o.keepScroll) scrollTo(0, o.scroll);
  };
  const smooth = o.transition !== false && o.transition !== "none" && !still.matches && document.visibilityState === "visible" && "startViewTransition" in document && prev.path !== next.path;
  const moving = document.documentElement.dataset;
  /** The styles need to know the kind of move, before the old page is captured. */
  moving.moving = next.path.startsWith("/watch/") ? "enter" : prev.path.startsWith("/watch/") ? "leave" : "page";
  const arrived = () => { if (mine === turn) delete moving.moving; };
  if (!smooth) { change(); focusPage(o); requestAnimationFrame(() => requestAnimationFrame(arrived)); setTimeout(arrived, 100); return; }

  const keys = [...morphKeys(next.path), ...morphKeys(prev.path)];
  let out: HTMLElement | undefined;
  let key: string | undefined;
  for (key of keys) if ((out = (o.from && carry(key, o.from)) || carry(key))) break;
  if (out) out.style.viewTransitionName = "carried";
  let into: HTMLElement | undefined;
  const vt = document.startViewTransition(() => {
    clearTimeout(late);
    change();
    if (out) out.style.viewTransitionName = "";
    if (out && (into = carry(key))) into.style.viewTransitionName = "carried";
  });
  // A window that isn't being drawn never starts its transition. Move on without it.
  const late = setTimeout(() => vt.skipTransition(), 400);
  vt.ready.catch(() => {});
  vt.finished.catch(() => {}).finally(() => { if (into) into.style.viewTransitionName = ""; arrived(); });
  await vt.updateCallbackDone.catch(() => {});
  focusPage(o);
}

/** Moves focus to the new page, or going back to the link it was left by, so the keyboard carries on from there. */
function focusPage(o: NavOptions & { focus?: string }) {
  const main = document.querySelector<HTMLElement>("main");
  // A tab of the page (Library's lists): the new page has the same tab, and the arrows go on from it.
  const tab = o.from?.closest("main nav a")?.getAttribute("href");
  const same = tab && main?.querySelector<HTMLElement>(`nav a[href="${CSS.escape(tab)}"]`);
  if (same) { same.focus({ preventScroll: true }); return; }
  if (o.keepScroll) return;
  const link = o.focus && main?.querySelector<HTMLElement>(`a[href="${CSS.escape(o.focus)}"]:not([tabindex="-1"])`);
  (link || main)?.focus({ preventScroll: true });
}

let guard: (url: URL) => boolean = () => false;
/** `stop` is asked before every move. Returning true cancels it. */
export const guardRoutes = (stop: (url: URL) => boolean) => { guard = stop; };

export function navigate(path: string, o: NavOptions = {}): Promise<void> {
  const url = new URL(path, location.href);
  if (guard(url)) return Promise.resolve();
  if (url.origin !== location.origin) { location.href = url.href; return Promise.resolve(); }
  const same = url.pathname + url.search === location.pathname + location.search;
  const replace = o.replace || same;
  const here = place();
  const key = replace ? here.key : (newest = ++lastKey);
  leave(here.key);
  const state: Place = { key, from: replace ? here.from : location.pathname + location.search };
  const next: Route = { path: url.pathname, ...match(url), query: url.searchParams, key };
  return go(next, () => { history[replace ? "replaceState" : "pushState"](state, "", url); at = key; }, { ...o, scroll: o.keepScroll ? scrollY : 0 });
}

/** Back to the page this one was opened from, or to `fallback` when it was opened directly. */
export function back(fallback = "/") {
  if (place().from) history.back();
  else void navigate(fallback, { replace: true });
}

/** Whether there is somewhere to go back or forward to. The Mac app has no buttons of its own for that. */
export const trail = () => { const { key } = route(); return { back: !!place().from, forward: key < newest }; };

/* ---------- start ---------- */
export function startRouter(routes: RouteDef[]) {
  table = routes;
  history.scrollRestoration = "manual";
  if (!history.state) history.replaceState({ key: 0 } satisfies Place, "");
  at = place().key;
  addEventListener("popstate", () => {
    leave(at);
    at = place().key;
    const next = read();
    const was = left.get(next.key);
    void go(next, () => {}, { scroll: was?.y ?? 0, focus: was?.href });
  });

  document.addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = (e.target as Element).closest?.("a");
    if (!a || !a.href || a.target || a.hasAttribute("download") || a.origin !== location.origin || !match(new URL(a.href)).def) return;
    e.preventDefault();
    void navigate(a.href, { from: a, keepScroll: a.dataset.scroll === "keep" });
  });

  // Touching a link fetches where it leads. The dwell keeps a sweep across a shelf from asking for all of it.
  let dwell = 0;
  let over: HTMLAnchorElement | null = null;
  const touch = (e: Event, delay: number) => {
    const a = (e.target as Element).closest?.<HTMLAnchorElement>("a[href^='/']") ?? null;
    if (a === over && delay) return;
    clearTimeout(dwell);
    over = a;
    if (!a) return;
    const url = a.href;
    if (delay) dwell = window.setTimeout(() => preload(url), delay);
    else preload(url);
  };
  const opt = { passive: true, capture: true };
  document.addEventListener("pointerover", (e) => { if (e.pointerType !== "touch") touch(e, 70); }, opt);
  document.addEventListener("focusin", (e) => touch(e, 120), opt);
  document.addEventListener("touchstart", (e) => touch(e, 0), opt);
  document.addEventListener("pointerdown", (e) => touch(e, 0), opt);

  const first = read();
  return go(first, () => {}, { scroll: 0, transition: false, keepScroll: true });
}

/* ---------- link ---------- */
/** A real link. Marks itself aria-current when it points at the page on screen. */
export function A(props: JSX.AnchorHTMLAttributes<HTMLAnchorElement> & { href: string; current?: boolean }) {
  const [own, rest] = splitProps(props, ["current"]);
  const on = () => own.current ?? route().path === new URL(props.href, location.href).pathname;
  return <a {...rest} aria-current={on() ? "page" : undefined} />;
}
