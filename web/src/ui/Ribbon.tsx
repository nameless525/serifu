import { createEffect, on, onCleanup, onMount, type JSX } from "solid-js";
import type { RibbonData } from "../lib/types";
import { fitBars } from "../lib/cues";
import "../player/signature.css";

/**
 * Signature 3: dialogue over time. One canvas, painted when it first comes near the
 * window and again only when its size, data, position, theme or hue changes.
 * All ribbons share one set of observers.
 */

interface Item { host: HTMLElement; big: boolean; near: boolean; stale: boolean; paint: () => void }

const items = new Map<Element, Item>();
/** Kept, because every matchMedia() call answers with a new object and its listeners stay with it. */
const scheme = matchMedia("(prefers-color-scheme: light)");
let near: IntersectionObserver | undefined;
let sizes: ResizeObserver | undefined;
let theme: MutationObserver | undefined;
let queued = 0;
let easingUntil = 0;

function touch(it: Item) {
  it.stale = true;
  if (it.near && !queued) queued = requestAnimationFrame(flush);
}
function flush() {
  queued = 0;
  for (const it of items.values()) {
    if (!it.near || !it.stale) continue;
    it.stale = false;
    it.paint();
  }
  // --hue eases on <html>. The few large ribbons follow it, small ones wait for the end.
  if (easingUntil) {
    const done = performance.now() > easingUntil;
    if (done) easingUntil = 0;
    for (const it of items.values()) if (done || it.big) touch(it);
    if (easingUntil && !queued) queued = requestAnimationFrame(flush);
  }
}
function recolour() {
  easingUntil = performance.now() + 460;
  for (const it of items.values()) if (it.big) touch(it);
  if (!queued) queued = requestAnimationFrame(flush);
}
function onScheme() {
  for (const it of items.values()) touch(it);
}

/** The timer above can be early: easing starts at the next drawn frame, which may be late. This is the real end. */
function onEased(e: TransitionEvent) {
  if (e.target === document.documentElement && e.propertyName.startsWith("--")) onScheme();
}

function add(it: Item) {
  if (!items.size) {
    near = new IntersectionObserver(
      (es) => {
        for (const e of es) {
          const x = items.get(e.target);
          if (!x) continue;
          x.near = e.isIntersecting;
          if (x.near && x.stale) touch(x);
        }
      },
      { rootMargin: "300px" },
    );
    sizes = new ResizeObserver((es) => {
      for (const e of es) {
        const x = items.get(e.target);
        if (x) touch(x);
      }
    });
    theme = new MutationObserver(recolour);
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ["style", "data-theme"] });
    scheme.addEventListener("change", onScheme);
    document.documentElement.addEventListener("transitionend", onEased);
    // The page may have changed the colour just before its first ribbon, too early to be seen here.
    recolour();
  }
  items.set(it.host, it);
  near!.observe(it.host);
  sizes!.observe(it.host);
}
function drop(it: Item) {
  items.delete(it.host);
  near?.unobserve(it.host);
  sizes?.unobserve(it.host);
  if (items.size) return;
  near?.disconnect();
  sizes?.disconnect();
  theme?.disconnect();
  scheme.removeEventListener("change", onScheme);
  document.documentElement.removeEventListener("transitionend", onEased);
  cancelAnimationFrame(queued);
  queued = easingUntil = 0;
}

function paint(cv: HTMLCanvasElement, data: RibbonData | undefined, pos: number, big: boolean) {
  const cw = cv.clientWidth;
  const ch = cv.clientHeight;
  if (!cw || !ch) return;
  const d = Math.min(devicePixelRatio || 1, 2);
  const W = Math.round(cw * d);
  const H = Math.round(ch * d);
  if (cv.width !== W) cv.width = W;
  if (cv.height !== H) cv.height = H;
  const c = cv.getContext("2d")!;
  c.clearRect(0, 0, W, H);
  const cs = getComputedStyle(cv);
  const on = cs.getPropertyValue("--show").trim();
  const off = cs.getPropertyValue("--show-dim").trim();
  const px = (n: number) => Math.round(n * d);
  const base = H - px(big ? 7 : 3);
  const top = base - px(big ? 3 : 2);
  const at = Math.min(1, Math.max(0, pos));

  // Every bar has the same whole number of device pixels, so none looks softer or fatter.
  const pitch = Math.max(px(2) + (d > 1 ? 0 : 1), Math.round(W / 480));
  const gap = Math.max(1, Math.round(pitch * 0.25));
  const n = Math.floor(W / pitch);
  const v = fitBars(data?.bars ?? "", n);
  const split = Math.round(at * n);
  for (const [from, to, fill] of [[0, split, on], [split, n, off]] as const) {
    c.fillStyle = fill;
    for (let i = from; i < to; i++) {
      if (!v[i]) continue;
      const h = Math.max(px(2), Math.round(v[i]! * top));
      c.fillRect(i * pitch, base - h, pitch - gap, h);
    }
  }
  c.fillStyle = off;
  c.fillRect(0, base + px(1), W, px(2));
  if (big && data && data.len > 0) {
    const w = Math.max(1, px(1.5));
    for (const r of [data.op, data.ed]) {
      if (!r) continue;
      const end = (Math.min(r[1], data.len) / data.len) * W;
      for (let x = (r[0] / data.len) * W; x < end; x += px(5)) c.fillRect(Math.round(x), base - px(9), w, px(8));
    }
  }
  if (at > 0) {
    c.fillStyle = on;
    c.fillRect(0, base + px(1), Math.round(W * at), px(2));
    if (at < 1) {
      const w = px(big ? 3 : 2);
      c.fillStyle = cs.getPropertyValue("--now").trim();
      c.fillRect(Math.min(W - w, Math.max(0, Math.round(at * W - w / 2))), 0, w, H);
    }
  }
}

/** Decorative: whatever it sits in should say the position in words. */
export function Ribbon(props: { data: RibbonData | undefined; pos: number; size: "big" | "small"; animate?: boolean }): JSX.Element {
  let host!: HTMLSpanElement;
  let cv!: HTMLCanvasElement;
  onMount(() => {
    const it: Item = {
      host,
      big: props.size === "big",
      near: false,
      stale: true,
      paint: () => paint(cv, props.data, props.pos, props.size === "big"),
    };
    add(it);
    onCleanup(() => drop(it));
    createEffect(on([() => props.data, () => props.pos, () => props.size], () => touch(it), { defer: true }));
  });
  return (
    <span ref={host} class={`ribbon${props.size === "small" ? " ribbon-small" : ""}${props.animate ? " ribbon-in" : ""}`} aria-hidden="true">
      <canvas ref={cv} />
    </span>
  );
}
export default Ribbon;
