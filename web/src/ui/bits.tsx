import { createEffect, createMemo, createSignal, For, on, onCleanup, onMount, Show, untrack, type JSX } from "solid-js";
import type { ApiFailure } from "../lib/api";
import { columns, posterRow } from "../lib/layout";
import { landing } from "../lib/router";
import { nameOf } from "../lib/state";
import { seen } from "../lib/data";
import type { Card, Color, Title } from "../lib/types";
import { CloseIcon, PlayIcon } from "./icons";
import Say from "./Say";

export { PlayIcon as Play } from "./icons";

/** Pictures that were on screen before. They don't fade in again. */
const met = new Set<string>();

/**
 * An <img> that gets its srcset only once it is on the page. Solid builds pages out of <template>
 * contents, which belong to a document of their own until they are put in this one. Chromium registers an
 * image with a srcset in the document it is in, to follow the window's size, and leaves it registered there
 * when it moves. That document lives as long as the app does, so every such image would keep the whole page
 * it was on in memory after leaving. An effect runs after the page is in place, a render effect before.
 */
function Img(props: { src: string; srcset?: string; sizes: string; alt?: string; lazy: boolean; onError: () => void }) {
  let el!: HTMLImageElement;
  createEffect(() => {
    // loading comes before src, which would otherwise start fetching at once and at full size.
    el.loading = props.lazy ? "lazy" : "eager";
    if (props.srcset) { el.sizes = props.sizes; el.srcset = props.srcset; } else { el.removeAttribute("srcset"); el.removeAttribute("sizes"); }
    if (el.getAttribute("src") !== props.src) { el.classList.toggle("new", !met.has(props.src)); el.src = props.src; }
  });
  return <img ref={el} alt={props.alt ?? ""} decoding="async" onLoad={() => { met.add(props.src); el.classList.remove("new"); }} onError={() => props.onError()} />;
}

/** A picture with the cover's colour behind it, and the native title when there is no picture. */
export function Pic(props: { src?: string; small?: string; color?: Color; title?: Title; wide?: boolean; morph?: string; eager?: boolean; sizes?: string; alt?: string; children?: JSX.Element }) {
  const [broken, setBroken] = createSignal(false);
  createEffect(on(() => props.src, () => setBroken(false), { defer: true }));
  const set = () => props.small && props.small !== props.src ? `${props.small} 230w, ${props.src} 460w` : undefined;
  return (
    <span class={props.wide ? "pic wide" : "pic poster"} data-morph={props.morph} style={{ "--h": props.color?.hue, "--t": props.color?.tint, "background-image": props.eager && props.morph && props.small ? `url("${props.small}")` : undefined }}>
      <Show when={props.src && !broken()} fallback={<Show when={props.title}>{(t) => <span class="none" lang={t().native ? "ja" : undefined} aria-hidden="true">{t().native || nameOf(t())}</span>}</Show>}>
        <Img src={props.src!} srcset={set()} sizes={props.sizes ?? "(max-width: 760px) 30vw, 170px"} alt={props.alt} lazy={!props.eager} onError={() => setBroken(true)} />
      </Show>
      {props.children}
    </span>
  );
}

const SEASON = { WINTER: "Winter", SPRING: "Spring", SUMMER: "Summer", FALL: "Fall" };
export const seasonOf = (c: Card) => [c.season && SEASON[c.season], c.year].filter(Boolean).join(" ");

/** One short fact about how much of a show there is. */
export function amount(c: Card): string {
  if (c.status === "NOT_YET_RELEASED") return seasonOf(c) || "Not out yet";
  if (c.format === "MOVIE") return "Film";
  if (c.status === "RELEASING" && c.aired) return c.episodes ? `${c.aired} of ${c.episodes} out` : `${c.aired} episodes`;
  const n = c.episodes ?? c.aired;
  return n ? `${n} episode${n === 1 ? "" : "s"}` : seasonOf(c) || "Length unknown";
}

export function Poster(props: { card: Card; sub?: string; right?: string; eager?: boolean; on?: boolean }) {
  createEffect(() => seen.set(props.card.id, props.card));
  return (
    <a class="card quoted" href={`/title/${props.card.id}`} data-nav aria-current={props.on ? "true" : undefined}>
      <span class={props.on ? "q on" : "q"}><Pic src={props.card.cover} small={props.card.coverSmall} color={props.card.color} title={props.card.title} morph={`cover:${props.card.id}`} eager={props.eager} /></span>
      <b>{nameOf(props.card.title)}</b>
      <span class="sub">
        <span>{props.sub ?? amount(props.card)}</span>
        <Show when={props.right ?? (props.card.score ? `${props.card.score}%` : undefined)}>{(r) => <i>{r()}</i>}</Show>
      </span>
    </a>
  );
}

/** Whole rows only: shows as many as fill `rows` rows at this width. */
export function Posters(props: { items: Card[]; rows: number; sub?: (c: Card) => string | undefined; eager?: boolean }) {
  const cols = () => columns();
  const shown = () => {
    const rows = props.rows;
    const full = Math.floor(props.items.length / cols()) * cols();
    return props.items.slice(0, Math.min(rows * cols(), full || props.items.length));
  };
  return (
    <div class="posters" style={{ "--cols": cols() }}>
      <For each={shown()}>{(c) => <Poster card={c} sub={props.sub?.(c)} eager={props.eager} />}</For>
    </div>
  );
}

/* ---------- lists of any length ---------- */
/** Rows in a part. A part is made when it comes near and then stays. */
const ROWS = 2;
const NEAR = 1500;
/** How tall each part turned out, so that going back lands on the same poster. */
const tall = new Map<string, number>();

/** Posters, or what `card` makes of a show, for a list that may hold thousands. What is far away is an empty box of about the right height. */
export function LongPosters(props: { items: Card[]; card?: (c: Card) => JSX.Element }) {
  const size = () => columns() * ROWS;
  const parts = createMemo(() => Array.from({ length: Math.ceil(props.items.length / size()) }, (_, i) => i));
  const made = new WeakMap<Element, () => void>();
  let queue: Element[] = [];
  let frame = 0;
  // One part per frame, so a fast scroll never waits for ten of them.
  const next = () => { frame = 0; made.get(queue.shift()!)?.(); if (queue.length) frame = requestAnimationFrame(next); };
  const io = new IntersectionObserver((es) => {
    for (const e of es) if (e.isIntersecting && !queue.includes(e.target)) queue.push(e.target); else if (!e.isIntersecting) queue = queue.filter((q) => q !== e.target);
    if (queue.length) frame ||= requestAnimationFrame(next);
  }, { rootMargin: `${NEAR}px 0px` });
  onCleanup(() => { io.disconnect(); cancelAnimationFrame(frame); });
  /** Before anything is laid out: which parts the page will open on. */
  const top = landing.y - 300;
  return (
    <div class="parts">
      <For each={parts()}>{(i) => {
        let el!: HTMLDivElement;
        const about = () => posterRow() * ROWS;
        const [here, setHere] = createSignal(i * untrack(about) < top + innerHeight + NEAR / 2 && (i + 1) * untrack(about) > top - NEAR / 2);
        const cards = createMemo(() => (here() ? props.items.slice(i * size(), (i + 1) * size()) : []));
        const name = createMemo(() => `${columns()} ${props.items[i * size()]?.id}`);
        /** The name again, for when the page is left: by then its list may be gone. */
        let known = "";
        createEffect(() => { known = name(); });
        onMount(() => {
          if (!here()) { made.set(el, () => { io.unobserve(el); setHere(true); }); io.observe(el); }
          onCleanup(() => { io.unobserve(el); const h = here() && el.offsetHeight; if (h) tall.set(known, h); });
        });
        return (
          <div class="posters" ref={el} style={{ "--cols": columns(), height: here() ? undefined : `${tall.get(name()) ?? about()}px` }}>
            <For each={cards()}>{(c) => props.card?.(c) ?? <Poster card={c} />}</For>
          </div>
        );
      }}</For>
    </div>
  );
}
export function PosterBones(props: { rows?: number }) {
  return (
    <div class="posters wait" style={{ "--cols": columns() }} aria-hidden="true">
      <For each={Array.from({ length: columns() * (props.rows ?? 1) })}>{() => <div class="card"><span class="bone" style="aspect-ratio:2/3" /><span class="bone" style="height:14px;margin-top:12px;width:82%" /><span class="bone" style="height:12px;margin-top:8px;width:46%" /></div>}</For>
    </div>
  );
}

/** An episode as its 16:9 picture: a press plays it. `at` is how far it was watched, 0 to 1. */
export function FrameCard(props: { href: string; src?: string; color?: Color; title: Title; name?: string; sub: string; at?: number; morph?: string; page?: string; children?: JSX.Element }) {
  return (
    <div class="fc its" style={{ "--h": props.color?.hue, "--t": props.color?.tint }}>
      <a class="quoted" href={props.href} data-nav aria-label={`Play ${props.name ?? nameOf(props.title)}, ${props.sub}`}>
        <span class="q">
          <Pic wide src={props.src} color={props.color} title={props.title} morph={props.morph} />
          <span class="play" aria-hidden="true"><PlayIcon /></span>
          <Show when={props.at}><span class="prog"><i style={{ "--at": props.at }} /></span></Show>
        </span>
      </a>
      <div class="under">
        <a href={props.page ?? props.href}><b>{props.name ?? nameOf(props.title)}</b><span>{props.sub}</span></a>
        {props.children}
      </div>
    </div>
  );
}

/** What happened, what to do, and a button that does it. */
export function Failed(props: { error: ApiFailure; retry?: () => void; children?: JSX.Element }) {
  return (
    <div class="told" role="alert">
      <h2 class="told-h">{props.error.message}</h2>
      <Show when={props.error.hint}><p>{props.error.hint}</p></Show>
      <div class="acts"><Show when={props.retry}><button class="btn small" onClick={() => props.retry!()}>Try again</button></Show>
        {/* Only when Serifu itself still answers. */}
        <Show when={props.error.code === "offline" && props.error.status}><a class="btn small" href="/downloads">Your downloads</a></Show>{props.children}</div>
    </div>
  );
}
/** An empty place, where the app itself speaks. */
export function Empty(props: { say: string; children?: JSX.Element }) {
  return <div class="told"><Say text={props.say} size="inline" />{props.children}</div>;
}

export interface Option { value: string; label: string; disabled?: boolean }
/** A native select under your own words, so phones and keyboards get their own list. */
export function Pick(props: { label: string; value: string; options: Option[]; onPick: (v: string) => void; class?: string; children: JSX.Element; chevron?: boolean }) {
  let el!: HTMLSelectElement;
  createEffect(() => { void props.options; el.value = props.value; });
  return (
    <span class={`pick ${props.class ?? ""}`}>
      {props.children}
      <Show when={props.chevron !== false}><i class="chev" aria-hidden="true" /></Show>
      <select ref={el} aria-label={props.label} onChange={(e) => { const v = e.currentTarget.value; el.value = props.value; props.onPick(v); }}>
        <For each={props.options}>{(o) => <option value={o.value} disabled={o.disabled} selected={o.value === props.value}>{o.label}</option>}</For>
      </select>
    </span>
  );
}

/** A modal. The browser traps focus, closes on Escape and gives focus back. */
export function Dialog(props: { label: string; onClose: () => void; class?: string; children: JSX.Element }) {
  let el!: HTMLDialogElement;
  onMount(() => {
    const before = document.activeElement as HTMLElement | null;
    el.showModal();
    // Focus goes to the button at the end, but the sheet is read from the top. WebKit scrolls to it a little later.
    el.scrollTop = 0;
    requestAnimationFrame(() => requestAnimationFrame(() => { el.scrollTop = 0; }));
    onCleanup(() => { el.close(); if (before?.isConnected) before.focus({ preventScroll: true }); });
  });
  return (
    // A phone's back closes a sheet without asking when it is pressed twice.
    <dialog ref={el} class={props.class} aria-label={props.label} onCancel={(e) => { e.preventDefault(); props.onClose(); }} onClose={() => { if (el.isConnected) props.onClose(); }} onPointerDown={(e) => { if (e.target === el) props.onClose(); }}>
      {props.children}
    </dialog>
  );
}

/** The top of a sheet: what it is, and the way out. */
export const SheetHead = (props: { title: string; onClose: () => void }) => (
  <header><h2>{props.title}</h2><button class="tool" aria-label="Close" title="Close" onClick={() => props.onClose()}><CloseIcon /></button></header>
);

/** Calls `seen` once when the element comes within `margin` of the window. */
export function whenNear(el: Element, seen: () => void, margin = "600px") {
  const io = new IntersectionObserver((es) => { if (es.some((e) => e.isIntersecting)) { io.disconnect(); seen(); } }, { rootMargin: margin });
  io.observe(el);
  onCleanup(() => io.disconnect());
}
