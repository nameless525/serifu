/**
 * The player under a thumb (spec, sections 17 and 18): what taps do, the buttons on the picture, turning and full
 * screen, and what Android is told about what plays. Only phones fetch this, in our apps and in a browser.
 */
import { createEffect, createSignal, onCleanup, onMount, Show, type JSX } from "solid-js";
import { inApp, tell, type Now } from "../lib/app";
import { onHome } from "../lib/home";
import { os } from "../lib/platform";
import { PlayIcon } from "../ui/icons";
import type { Player } from "./core";
import { fullBy } from "./full";
import type { MediaKeys, Playing } from "./platform";
import { sideOf, Taps, TWICE } from "./taps";
import "./touch.css";

/* ---------- taps on the picture ---------- */
const Ahead = () => <svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="m5 5 7 7-7 7M13 5l7 7-7 7" /></svg>;
const Behind = () => <svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="m19 5-7 7 7 7M11 5l-7 7 7 7" /></svg>;
export interface Sign { icon: () => JSX.Element; side?: number; text?: string }

interface Held {
  p: Player; stage: () => HTMLElement; main: () => HTMLElement;
  /** The controls: whether they are here, and how they come and go. */
  shown: () => boolean; wake: (ms: number) => void; sleep: () => void;
  /** A menu is open, so a press only puts that away. */
  busy: () => boolean; onText: (e: Event) => boolean; sign: (s: Sign) => void;
  script: () => boolean; setScript: (on: boolean) => void;
}

/** Everything the player asks of a phone, for as long as it is open. */
export function hold(o: Held) {
  const { down, up, ghosts } = tapping(o);
  const by = fullBy({ app: inApp, pad, page: !!document.documentElement.requestFullscreen, video: "webkitEnterFullscreen" in o.p.video, home: onHome() });
  const [wide, turn] = by === "turn" ? turning() : [];
  if (by === "page") sideways();
  translated(o.p.video, () => o.main());
  const again = () => o.setScript(lines());
  upright.addEventListener("change", again);
  onMount(() => {
    // Taps are counted above. What a browser makes of them would play, pause and fill the screen as well.
    for (const n of ["click", "dblclick"]) o.stage().addEventListener(n, (e) => e.stopPropagation());
    const undo = [ghosts(o.main()), thumbs(o.main(), o.p, o.shown, () => o.wake(4000)), untitled(o.main())];
    o.main().classList.toggle("p-fixed", !by);
    onCleanup(() => undo.forEach((f) => f()));
  });
  onCleanup(() => upright.removeEventListener("change", again));
  // Without `turn` and `wide` the page does it as on a computer.
  return { down, up, wide, turn, over: () => (o.script() && !upright.matches ? "script" as const : undefined) };
}

/* ---------- lines under the picture ---------- */
const upright = matchMedia("(orientation: portrait)");
/** Upright there is room for the lines under the picture, so they are there until somebody closes them. On its side they would lie beside it. */
export const linesKey = () => (upright.matches ? "serifu.script.tall" : "serifu.script");
export const lines = () => (localStorage.getItem(linesKey()) ?? (upright.matches ? "1" : "0")) === "1";

/**
 * One tap shows or hides the controls, two on a side jump. Showing never waits for a second tap; it is taken
 * back if one comes. Only hiding does, and only at the sides.
 */
function tapping(o: Held) {
  const taps = new Taps();
  let from: { x: number; y: number; t: number; id: number } | undefined;
  /** The last tap brought the controls. */
  let brought = false;
  let later = 0;
  /**
   * After a finger lifts, the browser still sends a click, to whatever is there by then: the controls that
   * this very tap brought. Nobody pressed those.
   */
  let ghost = false;
  const hide = () => { if (o.p.playing()) o.sleep(); };
  onCleanup(() => clearTimeout(later));
  return {
    down(e: PointerEvent) { from = o.busy() || !e.isPrimary ? undefined : { x: e.clientX, y: e.clientY, t: e.timeStamp, id: e.pointerId }; },
    up(e: PointerEvent) {
      const d = from;
      from = undefined;
      if (!d || d.id !== e.pointerId || o.onText(e) || Math.hypot(e.clientX - d.x, e.clientY - d.y) > 12 || e.timeStamp - d.t > 350) return;
      ghost = true;
      const r = o.stage().getBoundingClientRect();
      const side = sideOf((e.clientX - r.left) / r.width);
      const n = o.p.phase() === "ready" ? taps.tap(e.timeStamp, side) : 0;
      clearTimeout(later);
      if (n) {
        if (n === 1 && brought) hide();
        o.p.seek(o.p.at() + side * 10);
        return o.sign({ icon: side < 0 ? Behind : Ahead, side, text: `${n * 10} s` });
      }
      brought = !o.shown();
      if (brought) o.wake(4000);
      else if (side) later = window.setTimeout(hide, TWICE);
      else hide();
    },
    ghosts(main: HTMLElement) {
      const press = () => { ghost = false; };
      const click = (e: Event) => { if (ghost) { ghost = false; e.preventDefault(); e.stopPropagation(); } };
      main.addEventListener("pointerdown", press, true);
      main.addEventListener("click", click, true);
      return () => { main.removeEventListener("pointerdown", press, true); main.removeEventListener("click", click, true); };
    },
  };
}

/* ---------- the ribbon ---------- */
/**
 * A thumb that comes down on the ribbon may only be on its way up from the edge of the phone. The ribbon hears
 * of it once it goes to the side, and where it lifts without that is where to go. Any press on the controls keeps them here,
 * or brings them. That has to wait for the click: when something appears before it, an iPhone takes the tap for a look and sends none.
 */
function thumbs(main: HTMLElement, p: Player, shown: () => boolean, wake: () => void): () => void {
  let first: PointerEvent | undefined;
  let passing = false;
  let late = false;
  const rise = () => { if (late) { late = false; wake(); } };
  const down = (e: PointerEvent) => {
    const t = e.target as Element;
    late = !passing && !shown() && !!t.closest(".p-under");
    if (!late && t.closest(".p-under, .p-hand, .p-top")) wake();
    if (passing || !t.closest(".p-track") || p.phase() !== "ready") return;
    e.stopPropagation();
    first = e;
  };
  const move = (e: PointerEvent) => {
    if (e.pointerId !== first?.pointerId) return;
    const dx = Math.abs(e.clientX - first.clientX);
    const dy = Math.abs(e.clientY - first.clientY);
    if (dy > 10 && dy > dx) { first = undefined; return; }
    if (dx < 5) return;
    const from = first;
    first = undefined;
    passing = true;
    from.target!.dispatchEvent(new PointerEvent("pointerdown", from));
    passing = false;
    rise();
  };
  const up = (e: PointerEvent) => {
    if (e.pointerId !== first?.pointerId) return;
    const r = (first.target as Element).closest(".p-track")!.getBoundingClientRect();
    first = undefined;
    if (e.type === "pointerup") p.seek(((e.clientX - r.left) / r.width) * p.len());
  };
  const all = [["pointerdown", down], ["pointermove", move], ["pointerup", up], ["pointercancel", up], ["click", rise]] as const;
  for (const [n, f] of all) main.addEventListener(n, f, true);
  return () => { for (const [n, f] of all) main.removeEventListener(n, f, true); };
}

/** The titles name keys. Nobody sees them here, but a screen reader would read them out. */
function untitled(main: HTMLElement): () => void {
  const bare = (el: Element) => { el.removeAttribute("title"); el.querySelectorAll("[title]").forEach((x) => x.removeAttribute("title")); };
  bare(main);
  const mo = new MutationObserver((ms) => { for (const m of ms) if (m.type === "attributes") { if ((m.target as Element).hasAttribute("title")) bare(m.target as Element); } else m.addedNodes.forEach((n) => { if (n instanceof HTMLElement) bare(n); }); });
  mo.observe(main, { childList: true, subtree: true, attributeFilter: ["title"] });
  return () => mo.disconnect();
}

/** Play and ten seconds either way, on the picture where both thumbs reach. The icons are the player's: imported here, they would become a file of their own for everybody. */
export function Hand(p: Player, waiting: () => boolean, PauseIcon: () => JSX.Element, BackTenIcon: () => JSX.Element, AheadTenIcon: () => JSX.Element) {
  const by = (s: number) => p.seek(p.at() + s);
  return (
    <Show when={p.phase() === "ready" && !p.blocked()}><div class="p-hand">
      <button type="button" class="tool" aria-label="Back 10 seconds" onClick={() => by(-10)}><BackTenIcon /></button>
      <button type="button" class="tool p-main" classList={{ off: waiting() }} aria-label={p.playing() ? "Pause" : "Play"} onClick={p.toggle}>{p.playing() ? <PauseIcon /> : <PlayIcon />}</button>
      <button type="button" class="tool" aria-label="Ahead 10 seconds" onClick={() => by(10)}><AheadTenIcon /></button>
    </div></Show>
  );
}

/* ---------- the small window ---------- */
/** Our app for Android. Its web view has no media session and no small window, and the app does both. */
export const android = inApp && os === "android";
interface AppleVideo extends HTMLVideoElement {
  webkitSupportsPresentationMode?: (mode: string) => boolean;
  webkitSetPresentationMode?: (mode: string) => void;
  webkitPresentationMode?: string;
}
const PIP = "picture-in-picture";
/** Android shrinks the whole app. An iPhone takes the video, and may only offer it the older way. */
export const canPip = (v: AppleVideo) => android || !!v.webkitSupportsPresentationMode?.(PIP);
export function pip(v: AppleVideo) {
  if (android) tell({ type: "pip" }); else v.webkitSetPresentationMode!(v.webkitPresentationMode === PIP ? "inline" : PIP);
}
/** nativeLines waits for the names of the newer way. */
const translated = (v: AppleVideo, main: () => HTMLElement) => {
  if (os !== "ios") return;
  const moved = () => {
    const away = v.webkitPresentationMode === PIP;
    main().classList.toggle("p-away", away); // the lines are in the small window then
    v.dispatchEvent(new Event(away ? "enterpictureinpicture" : "leavepictureinpicture"));
  };
  v.addEventListener("webkitpresentationmodechanged", moved);
  onCleanup(() => v.removeEventListener("webkitpresentationmodechanged", moved));
};

/* ---------- turning ---------- */
const WIDE = "serifu.wide";
const pad = os === "ios" && !/iPhone|iPod/.test(navigator.userAgent);
const [wide, setWide] = createSignal(inApp && !pad && localStorage.getItem(WIDE) === "1");
/** Its button is the one for full screen on a computer, and named so. */
const named = (svg: SVGElement) => createEffect(() => { const v = wide(); queueMicrotask(() => svg.closest("button")?.setAttribute("aria-label", v ? "Turn the picture upright" : "Turn the picture on its side")); });
/** Only our app turns. Everywhere else it is the usual one for full screen. */
export const TurnIcon = () => inApp && <svg ref={named} class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 11.5h18V21H3zM6 7.5a7 7 0 0 1 11.6-.6M18 2.8v4.4h-4.4" /></svg>;

/** Whether the picture is kept on its side, and the button for it. What was chosen last holds for the next episode too. */
function turning(): [wide: () => boolean, turn: () => void] {
  if (wide()) tell({ type: "turn", wide: true });
  const keep = (v: boolean) => { try { localStorage.setItem(WIDE, v ? "1" : "0"); } catch { /* full */ } };
  // When it could not be turned, the next episode need not ask again.
  const heard = (e: Event) => { const v = (e as CustomEvent<boolean>).detail; if (v !== wide()) keep(v); setWide(v); };
  addEventListener("serifu:turned", heard);
  onCleanup(() => { removeEventListener("serifu:turned", heard); if (wide()) tell({ type: "turn", wide: false }); });
  return [wide, () => {
    const v = !wide();
    keep(v);
    setWide(v);
    tell({ type: "turn", wide: v });
  }];
}

/** Full screen in a browser on Android lies on its side, like the picture. The browser lets go of it by itself when it ends. */
function sideways() {
  const turned = () => {
    const o = screen.orientation as ScreenOrientation & { lock?: (to: string) => Promise<void> };
    if (document.fullscreenElement) void o?.lock?.("landscape").catch(() => {}); // a tablet may stay as it is held
    else o?.unlock?.();
  };
  document.addEventListener("fullscreenchange", turned);
  onCleanup(() => { document.removeEventListener("fullscreenchange", turned); if (document.fullscreenElement) screen.orientation?.unlock?.(); });
}

/* ---------- what plays, for Android ---------- */
let video: HTMLVideoElement | undefined;
let what: { meta: Playing; k: MediaKeys } | undefined;
let last = "";
let soon = false;
/** Once for all that changes together. */
function say() {
  if (soon) return;
  soon = true;
  queueMicrotask(() => {
    soon = false;
    const v = video;
    const m: Now = !what ? { type: "now", show: null } : {
      type: "now", show: what.meta.show, title: what.meta.title,
      art: what.meta.art.filter(Boolean).map((src) => new URL(src, location.href).href)[0] ?? "",
      pos: v?.currentTime ?? 0, dur: v && Number.isFinite(v.duration) ? v.duration : 0, rate: v?.playbackRate ?? 1, playing: !!v && !v.paused,
      next: !!what.k.next, prev: !!what.k.prev,
    };
    const s = JSON.stringify(m);
    if (s !== last) { last = s; tell(m); }
  });
}
addEventListener("serifu:seek", (e) => what?.k.to((e as CustomEvent<number>).detail));

export function nowPlaying(meta: Playing, k: MediaKeys): () => void {
  const mine = { meta, k };
  what = mine;
  say();
  return () => { if (what === mine) { what = video = undefined; say(); } };
}
export function nowAt(v: HTMLVideoElement) { video = v; say(); }
