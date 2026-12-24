/**
 * Every line of the episode. Rows are plain DOM made once per track: a thousand lines
 * have no reactive parts, and a new line only touches the rows between the old and the new.
 * Laying out all of them at once takes too long for one frame, so the rows around the line
 * being said come first and the others follow, some in every frame.
 */
import { createEffect, createMemo, createSignal, on, onCleanup, onMount, Show, untrack } from "solid-js";
import { api, asFailure } from "../lib/api";
import { clock, gapsOf, gapText, plain } from "../lib/cues";
import { keepLine, savedQ } from "../lib/data";
import { settings } from "../lib/state";
import type { Player } from "./core";
import { CloseIcon, SearchIcon } from "../ui/icons";

const row = document.createElement("template");
row.innerHTML = `<li class="p-cue" hidden><button type="button" class="p-cue-go" tabindex="-1"><time></time><span></span></button><button type="button" class="p-cue-keep" tabindex="-1"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6.5 4h11v16L12 15.6 6.5 20z"/></svg></button></li>`;
/** Rows shown at once, and added in each frame after that. */
const AT_ONCE = 80;
const A_FRAME = 60;
const calm = matchMedia("(prefers-reduced-motion: reduce)");

export function Script(props: { p: Player; id: number; ep: string; onClose: () => void }) {
  const p = props.p;
  let box!: HTMLDivElement;
  let list!: HTMLOListElement;
  let input!: HTMLInputElement;
  let rows: HTMLLIElement[] = [];
  /** Silences, by the line they come before. */
  let gaps = new Map<number, HTMLLIElement>();
  let texts: string[] = [];
  let past = 0;
  /** How many rows are open: the rest have not been reached, and are neither shown nor searched. */
  let open = 0;
  /** The rows that may be seen now, in order, and which part of them is laid out. */
  let want: number[] = [];
  let from = 0;
  let to = 0;
  let words: string[] = [];
  let found: Highlight | undefined;
  let flowing = 0;
  /** The lines the rows were made from. */
  let made: readonly unknown[] | undefined;
  let nowRow: HTMLLIElement | undefined;
  /** The one line Tab stops at. Arrows go to the others. */
  let stop: HTMLLIElement | undefined;

  const [following, setFollowing] = createSignal(true);
  const [find, setFind] = createSignal("");
  const [hits, setHits] = createSignal(0);
  const saved = savedQ.use();
  const mine = createMemo(() => (saved.data() ?? []).filter((q) => q.id === props.id && q.ep === props.ep));

  /* ---------- rows ---------- */
  function build() {
    const { cues } = p.ix();
    made = cues;
    const silences = new Map(gapsOf(p.ix(), 30, untrack(p.len)).map((g) => [g.before, g]));
    rows = [];
    gaps = new Map();
    texts = cues.map((c) => plain(c.t));
    past = from = to = 0;
    want = [];
    nowRow = stop = undefined;
    const all = document.createDocumentFragment();
    const silence = (i: number) => {
      const g = silences.get(i);
      if (!g) return;
      const li = document.createElement("li");
      li.className = "p-gap";
      li.hidden = true;
      li.textContent = gapText(g.e - g.s);
      gaps.set(i, li);
      all.append(li);
    };
    cues.forEach((c, i) => {
      silence(i);
      const li = row.content.firstElementChild!.cloneNode(true) as HTMLLIElement;
      const go = li.firstElementChild as HTMLElement;
      go.dataset.i = (li.lastElementChild as HTMLElement).dataset.keep = String(i);
      go.firstElementChild!.textContent = clock(c.s);
      go.lastElementChild!.textContent = c.t.replace(/\n/g, " ");
      if (c.i) go.lastElementChild!.classList.add("it");
      rows.push(li);
      all.append(li);
    });
    silence(cues.length);
    list.replaceChildren(all);
    mark();
    keeps();
    filter();
    if (following()) center(false);
  }
  const reach = (li: HTMLLIElement | undefined) => {
    if (li === stop) return;
    for (const [r, i] of [[stop, -1], [li, 0]] as const) if (r) for (const b of r.children) (b as HTMLElement).tabIndex = i;
    stop = li;
  };
  /** Where Tab lands: on the line being said, or the first one found. Stays put while someone is among the lines. */
  function rest() {
    if (list.contains(document.activeElement)) return;
    const li = rows[Math.max(0, p.started())];
    reach(li && !li.hidden ? li : rows.find((r) => !r.hidden));
  }
  /** More of the episode has been reached: opens just those rows, unless a search has to be done again. */
  function unveil() {
    // A new track changes this number before its rows are there. Making them opens the right ones.
    if (made !== p.ix().cues) return;
    const next = p.known();
    if (find() || next < open) return filter();
    const all = to === want.length;
    for (let i = open; i < next; i++) want.push(i);
    open = next;
    if (all) lay(from, to + Math.min(A_FRAME, want.length - to));
    flow();
  }
  /** Shows the wanted rows from `a` up to `b`. */
  function lay(a: number, b: number) {
    for (let n = a; n < b; n++) {
      if (n >= from && n < to) continue;
      const li = rows[want[n]!]!;
      li.hidden = false;
      if (words.length) underline(li);
    }
    from = a;
    to = b;
    if (!words.length) for (const [i, g] of gaps) g.hidden = !within(i, open) || i < from || i > to;
  }
  /** Adds the rest, some in each frame. What is on screen stays where it is while rows are added above it. */
  function flow() {
    if (flowing || (!from && to === want.length)) return;
    flowing = requestAnimationFrame(() => {
      flowing = 0;
      const above = Math.min(from, A_FRAME >> 1);
      const keep = above ? rows[want[from]!] : undefined;
      const was = keep?.offsetTop ?? 0;
      lay(from - above, Math.min(want.length, to + A_FRAME));
      if (keep) box.scrollTop += keep.offsetTop - was;
      flow();
    });
  }
  /** A silence is known once somebody has spoken after it. The last one has nobody after it, so it waits for the last line. */
  const within = (i: number, to: number) => i < to || to === rows.length;
  function walk(e: KeyboardEvent) {
    const b = (e.target as Element).closest<HTMLElement>("button");
    const li = b?.parentElement as HTMLLIElement | undefined;
    if (!b || !li || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
    let to: HTMLElement | undefined;
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") to = (e.key === "ArrowLeft" ? li.firstElementChild : li.lastElementChild) as HTMLElement;
    else if (["ArrowUp", "ArrowDown", "Home", "End"].includes(e.key)) {
      const can = rows.filter((r) => !r.hidden);
      const i = can.indexOf(li);
      const next = e.key === "Home" ? can[0] : e.key === "End" ? can.at(-1) : can[i + (e.key === "ArrowUp" ? -1 : 1)];
      if (!next && e.key === "ArrowUp") to = input;
      else { to = next?.children[b === li.lastElementChild ? 1 : 0] as HTMLElement | undefined; if (next) reach(next); }
      letGo();
    } else return;
    e.preventDefault();
    to?.focus({ preventScroll: true });
    to?.scrollIntoView({ block: "nearest" });
  }
  /** Colours what has been said, and the line being said. */
  function mark() {
    const to = p.started() + 1;
    for (let i = Math.min(past, to); i < Math.max(past, to); i++) rows[i]?.classList.toggle("past", i < to);
    past = to;
    const n = rows[p.speaking()];
    if (n === nowRow) return;
    nowRow?.classList.remove("now");
    nowRow?.firstElementChild!.removeAttribute("aria-current");
    n?.classList.add("now");
    n?.firstElementChild!.setAttribute("aria-current", "true");
    nowRow = n;
  }
  function keeps() {
    const at = mine().map((q) => q.s);
    const { cues } = p.ix();
    rows.forEach((li, i) => {
      const on = at.some((s) => Math.abs(s - cues[i]!.s) < 0.02);
      const b = li.lastElementChild as HTMLElement;
      if (li.classList.contains("kept") === on && b.title) return;
      li.classList.toggle("kept", on);
      b.title = on ? "Remove from saved lines" : "Save this line";
      b.setAttribute("aria-label", b.title);
      b.setAttribute("aria-pressed", String(on));
    });
  }

  /* ---------- following ---------- */
  function center(smooth: boolean) {
    const li = rows[Math.max(0, p.started())];
    if (!li || !box.clientHeight) return;
    const to = Math.max(0, li.offsetTop - box.clientHeight * 0.42);
    const far = Math.abs(to - box.scrollTop) > box.clientHeight * 1.5;
    box.scrollTo({ top: to, behavior: smooth && !far && !calm.matches ? "smooth" : "instant" });
  }
  const letGo = () => { if (following() && !find()) setFollowing(false); };
  function catchUp() {
    // The button goes away, so whoever pressed it with the keyboard is put on the line being said.
    const keys = !!document.activeElement?.matches(".p-now:focus-visible");
    setFollowing(true);
    rest();
    center(true);
    if (keys) (stop?.firstElementChild as HTMLElement | null)?.focus({ preventScroll: true });
  }

  createEffect(on([p.ix, p.len], build));
  createEffect(on(p.known, unveil, { defer: true }));
  createEffect(on([p.started, p.speaking], () => {
    mark();
    rest();
    if (following() && !find()) center(true);
  }, { defer: true }));
  createEffect(on(mine, keeps, { defer: true }));
  onMount(() => {
    const ro = new ResizeObserver(() => { if (following()) center(false); });
    ro.observe(box);
    onCleanup(() => ro.disconnect());
  });

  /* ---------- finding ---------- */
  function filter() {
    words = plain(find()).split(" ").filter(Boolean);
    open = untrack(p.known);
    const old = want.slice(from, to);
    want = [];
    for (let i = 0; i < open; i++) if (!words.length || words.every((w) => texts[i]!.includes(w))) want.push(i);
    // Found lines are read from the first one, the whole script from the line being said.
    const at = words.length ? 0 : Math.max(0, Math.min(untrack(p.started), want.length) - (AT_ONCE >> 1));
    const end = Math.min(want.length, at + AT_ONCE);
    const stay = new Set(want.slice(at, end));
    for (const i of old) if (!stay.has(i) && rows[i]) rows[i]!.hidden = true;
    if (words.length) for (const g of gaps.values()) g.hidden = true;
    if ("highlights" in CSS) {
      CSS.highlights.delete("p-found");
      if (words.length) CSS.highlights.set("p-found", (found = new Highlight()));
    }
    from = to = at;
    lay(at, end);
    setHits(words.length ? want.length : 0);
    rest();
    flow();
  }
  /** Underlines what matched without touching the text. */
  function underline(li: HTMLLIElement) {
    const t = li.firstElementChild!.lastElementChild!.firstChild as Text;
    const s = t.data.toLowerCase();
    if (!found || s.length !== t.data.length) return;
    for (const w of words) for (let i = s.indexOf(w); i >= 0; i = s.indexOf(w, i + w.length)) {
      found.add(new StaticRange({ startContainer: t, startOffset: i, endContainer: t, endOffset: i + w.length }));
    }
  }
  onCleanup(() => { cancelAnimationFrame(flowing); if ("highlights" in CSS) CSS.highlights.delete("p-found"); });
  createEffect(on(find, () => { filter(); if (!find()) center(false); else box.scrollTop = 0; }, { defer: true }));

  /* ---------- pressing ---------- */
  async function press(e: MouseEvent) {
    const b = (e.target as Element).closest<HTMLElement>("button");
    if (!b) return;
    if (b.dataset.i) {
      p.toLine(Number(b.dataset.i));
      setFollowing(true);
      return;
    }
    const c = p.ix().cues[Number(b.dataset.keep)];
    if (!c) return;
    const had = mine().find((q) => Math.abs(q.s - c.s) < 0.02);
    try {
      if (had) await api.unsave(had.key); else keepLine(await api.save({ id: props.id, ep: props.ep, s: c.s }));
      if (had) savedQ.patch("", (l) => l.filter((q) => q.key !== had.key));
      p.say(had ? "Removed from saved lines." : "Line saved. It’s in your library.");
    } catch (x) { p.say(asFailure(x).message); }
  }
  const empty = () => !p.ix().cues.length;
  /** Some lines are held back. */
  const more = () => p.known() < p.ix().cues.length;

  return (
    <aside class="p-script" aria-label="Script">
      <header>
        <SearchIcon />
        <input
          ref={input}
          type="search"
          class="field"
          placeholder="Find a line in this episode"
          aria-label="Find a line in this episode"
          value={find()}
          disabled={empty()}
          onInput={(e) => setFind(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") { e.stopPropagation(); if (find()) setFind(""); else document.getElementById("main")?.focus(); }
            if (e.key === "ArrowDown" && stop) { e.preventDefault(); rest(); const b = stop.firstElementChild as HTMLElement; b.focus({ preventScroll: true }); b.scrollIntoView({ block: "nearest" }); }
            if (e.key === "Enter") { const i = rows.findIndex((r) => !r.hidden); if (find() && i >= 0) p.toLine(i); }
          }}
        />
        <Show when={find()}><span class="p-hits" role="status">{hits() === 1 ? "1 line" : `${hits()} lines`}</span></Show>
        <button type="button" class="tool" aria-label="Close script" title="Close, T" onClick={() => props.onClose()}><CloseIcon /></button>
      </header>
      <div class="p-lines" ref={box} tabindex="-1" onWheel={letGo} onTouchMove={letGo} onPointerDown={(e) => { if (e.target === box) letGo(); }} onKeyDown={(e) => { if (["PageUp", "PageDown", "Home", "End"].includes(e.key)) letGo(); }}>
        <ol ref={list} onClick={press} onKeyDown={walk} classList={{ white: settings().subs.color === "white" }} />
        <Show when={empty()}>
          <p class="p-none">{p.phase() !== "ready" || (p.session()?.cues && !p.track()) ? "Reading the lines." : `The ${p.mode()} of this episode has no subtitles to read.`}</p>
        </Show>
        <Show when={find() && !hits()}><p class="p-none">{more() ? "Nobody has said that so far." : "Nobody says that in this episode."}</p></Show>
        <Show when={!find() && more()}><p class="p-more">Lines appear as they are spoken</p></Show>
      </div>
      <Show when={!following() && !find() && !empty()}><button type="button" class="btn small p-now" onClick={catchUp}>Back to now</button></Show>
    </aside>
  );
}
