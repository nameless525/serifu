/**
 * The ribbon at full detail, and the way to move through it. Two canvases with the
 * same bars, dim and bright, painted only when the size or the lines change. Playing
 * slides a window over the bright one: transforms only, so no layout and no paint.
 */
import { createEffect, createMemo, createSignal, on, onCleanup, onMount, Show } from "solid-js";
import { clock, clockSpoken, fitBars, gapText, lineHeights, lineNear, speakingAt } from "../lib/cues";
import { isAhead } from "../lib/spoilers";
import { settings } from "../lib/state";
import type { Player } from "./core";
import { SKIP_WORD } from "./rules";

/** How far above the bar a held pointer starts to move slowly, and how slowly. */
const FINE_AT = 70;
const FINE = 0.2;

export function Scrubber(props: { p: Player; onBusy: (b: boolean) => void }) {
  const p = props.p;
  let root!: HTMLDivElement;
  let dim!: HTMLCanvasElement;
  let lit!: HTMLCanvasElement;
  let win!: HTMLSpanElement;
  let head!: HTMLSpanElement;
  let buf!: HTMLSpanElement;
  let w = 0;
  let H = 0;
  let left = 0;
  let drag: { t: number; x: number; id: number; was: boolean } | undefined;

  /** Said again when only the height has changed: then too it has to be painted. */
  const [width, setWidth] = createSignal(0, { equals: false });
  /** The place pointed at: where, when, and the line there. */
  const [peek, setPeek] = createSignal<{ x: number; t: number; line: number; fine: boolean }>();
  const delay = () => settings().subs.delay;
  const len = () => p.len() || p.early().len;
  const bars = createMemo(() => p.ix().cues.length > 0 || !!p.early().ribbon);

  /* ---------- painting ---------- */
  function paint() {
    if (!w) return;
    const d = Math.min(devicePixelRatio || 1, 3);
    const W = Math.round(w * d);
    const L = len();
    const px = (n: number) => Math.round(n * d);
    for (const cv of [dim, lit]) { cv.width = W; cv.height = px(H); }
    const base = px(H - 7);
    const max = base - px(4);
    const cues = p.ix().cues;
    const rects: [number, number, number, number][] = [];
    if (L > 0 && cues.length) {
      const v = lineHeights(cues);
      const gap = Math.max(1, px(0.6));
      cues.forEach((c, i) => {
        const x = Math.round(((c.s + delay()) / L) * W);
        const h = Math.max(px(2), Math.round(v[i]! * max));
        rects.push([x, base - h, Math.max(px(1), Math.round(((c.e - c.s) / L) * W) - gap), h]);
      });
    } else {
      // Not read yet: the coarse ribbon, if there is one from before.
      const pitch = Math.max(px(2), Math.round(W / 480));
      const v = fitBars(p.early().ribbon?.bars ?? "", Math.floor(W / pitch));
      v.forEach((k, i) => k && rects.push([i * pitch, base - Math.max(px(2), Math.round(k * max)), pitch - Math.max(1, px(0.6)), Math.max(px(2), Math.round(k * max))]));
    }
    if (L > 0) {
      const t = Math.max(1, px(1.5));
      const marks = p.skips().length ? p.skips() : [p.early().ribbon?.op, p.early().ribbon?.ed].flatMap((r) => (r ? [{ s: r[0], e: r[1] }] : []));
      for (const s of marks) for (let x = (s.s / L) * W; x < (Math.min(s.e, L) / L) * W - 1; x += px(5)) rects.push([Math.round(x), base - px(8), t, px(8)]);
    }
    for (const [cv, a] of [[dim, 0.34], [lit, 0.94]] as const) {
      const c = cv.getContext("2d")!;
      c.fillStyle = `rgb(255 255 255 / ${a})`;
      for (const r of rects) c.fillRect(...r);
    }
  }

  /* ---------- moving ---------- */
  let lastX = -1;
  function place(t: number) {
    const L = len();
    const x = L > 0 ? Math.min(1, Math.max(0, t / L)) * w : 0;
    if (Math.abs(x - lastX) < 0.1) return;
    lastX = x;
    win.style.transform = `translateX(${x - w}px)`;
    lit.style.transform = `translateX(${w - x}px)`;
    head.style.transform = `translateX(${x}px)`;
  }
  const settle = () => { lastX = -1; place(drag ? drag.t : p.shown() ? p.at() : p.early().pos); };

  onMount(() => {
    const ro = new ResizeObserver((es) => {
      const r = es[0]!.contentRect;
      if (r.width === w && r.height === H) return;
      w = r.width;
      H = r.height;
      setWidth(w);
    });
    ro.observe(root);
    onCleanup(() => ro.disconnect());
    onCleanup(p.clock.on((t) => { if (!drag && p.phase() === "ready") { place(t); say(t); } }));
  });
  createEffect(on([width, p.ix, len, p.skips, delay, () => p.early().ribbon], () => { paint(); settle(); }));
  createEffect(on([() => p.early().pos, p.phase], settle));
  createEffect(() => {
    const [a, b] = p.buffered();
    const L = len();
    buf.style.transform = L > 0 ? `translateX(${(a / L) * width()}px) scaleX(${Math.min(1, b / L) - a / L})` : "scaleX(0)";
  });

  /* ---------- what a screen reader hears ---------- */
  let said = -100;
  function say(t: number, now = false) {
    // While it plays, now and then is enough: every change is read out when the slider has focus.
    if (!now && Math.abs(t - said) < 15) return;
    said = t;
    const spoken = speakingAt(p.ix(), t - delay());
    const i = spoken < p.known() ? spoken : -1;
    root.setAttribute("aria-valuenow", String(Math.round(t)));
    root.setAttribute("aria-valuetext", `${clockSpoken(t)}${len() ? ` of ${clockSpoken(len())}` : ""}${i >= 0 ? `. ${p.ix().cues[i]!.t.replace(/\n/g, " ")}` : ""}`);
  }
  createEffect(on([len, p.phase], () => { root.setAttribute("aria-valuemax", String(Math.round(len()))); say(p.shown() ? p.at() : p.early().pos, true); }));

  /* ---------- pointing ---------- */
  function look(t: number, x: number, exact: boolean, fine = false) {
    const L = len();
    t = Math.max(0, Math.min(L, t));
    // Within three pixels of a line, the line is what was meant.
    const near = lineNear(p.ix(), t - delay(), (3 / w) * L);
    // Past the furthest point there is only the time.
    const line = near < p.known() ? near : -1;
    if (line >= 0 && !exact && !fine) {
      const s = p.ix().cues[line]!.s + delay();
      if (Math.abs(s - t) < (3 / w) * L) t = s + 0.02;
    }
    setPeek({ x: Math.max(0, Math.min(w, x)), t, line, fine });
    return t;
  }
  const measure = () => { left = root.getBoundingClientRect().left; };
  const able = () => p.phase() === "ready" && len() > 0;

  function move(e: PointerEvent) {
    if (!able()) return;
    const x = e.clientX - left;
    if (!drag) { if (e.pointerType !== "touch") look((x / w) * len(), x, e.altKey); return; }
    if (e.pointerId !== drag.id) return;
    const fine = root.getBoundingClientRect().top - e.clientY > FINE_AT;
    if (fine) drag.t += ((x - drag.x) / w) * len() * FINE;
    else drag.t = (x / w) * len();
    drag.x = x;
    drag.t = look(drag.t, fine ? (drag.t / len()) * w : x, e.altKey, fine);
    place(drag.t);
    // Follow live only where the picture is already here, and has been seen: looking ahead is not going there.
    const [a, b] = p.buffered();
    if (drag.t > a && drag.t < b - 1 && drag.t <= p.reached() && !p.video.seeking) p.seek(drag.t);
  }
  function down(e: PointerEvent) {
    if (e.button || !able()) return;
    measure();
    e.preventDefault();
    root.focus({ preventScroll: true });
    root.setPointerCapture(e.pointerId);
    drag = { t: 0, x: e.clientX - left, id: e.pointerId, was: !p.video.paused };
    props.onBusy(true);
    root.dataset.drag = "";
    if (drag.was) p.video.pause();
    move(e);
  }
  function up(e: PointerEvent) {
    if (!drag || e.pointerId !== drag.id) return;
    const d = drag;
    drag = undefined;
    delete root.dataset.drag;
    props.onBusy(false);
    if (e.type !== "pointercancel") p.seek(d.t);
    say(d.t, true);
    if (d.was) p.play();
    if (e.pointerType === "touch") setPeek(undefined);
  }
  function key(e: KeyboardEvent) {
    const by: Record<string, number> = { ArrowUp: 1, ArrowDown: -1, PageUp: 60, PageDown: -60 };
    let t: number;
    if (e.key in by) t = p.at() + by[e.key]!;
    else if (e.key === "Home") t = 0;
    else if (e.key === "End") t = len();
    else return;
    e.preventDefault();
    e.stopPropagation();
    p.seek(t);
    say(p.at(), true);
  }

  /* ---------- words above it ---------- */
  const line = () => { const k = peek(); return k && k.line >= 0 ? p.ix().cues[k.line] : undefined; };
  const remark = () => {
    const k = peek();
    if (!k) return "";
    if (k.fine) return "Moving slowly";
    if (isAhead(k.t, p.reached())) return "";
    const s = p.skips().find((x) => k.t >= x.s && k.t < x.e);
    if (s) return SKIP_WORD[s.kind][0]!.toUpperCase() + SKIP_WORD[s.kind].slice(1);
    if (k.line >= 0 || !p.ix().cues.length) return "";
    const cues = p.ix().cues;
    let a = 0;
    let b = len();
    for (const c of cues) { if (c.e <= k.t) a = Math.max(a, c.e); if (c.s > k.t) { b = c.s; break; } }
    return b - a >= 30 ? gapText(b - a) : "";
  };

  return (
    <div class="p-scrub" classList={{ plain: !bars() }}>
      <Show when={peek()}>
        {(k) => (
          <div class="p-peek" aria-hidden="true" style={{ "--x": `${k().x}px` }}>
            <Show when={line()}>{(c) => <span class="voice p-peek-line" classList={{ white: settings().subs.color === "white" }}>{c().t}</span>}</Show>
            <span class="p-peek-time"><b>{clock(k().t)}</b><Show when={remark()}>{(r) => <span>{r()}</span>}</Show></span>
          </div>
        )}
      </Show>
      <div
        ref={root}
        class="p-track"
        role="slider"
        tabindex="0"
        aria-label="Position"
        aria-valuemin="0"
        aria-disabled={!able()}
        onPointerEnter={measure}
        onPointerMove={move}
        onPointerDown={down}
        onPointerUp={up}
        onPointerCancel={up}
        onPointerLeave={() => { if (!drag) setPeek(undefined); }}
        onKeyDown={key}
      >
        <canvas ref={dim} />
        <span class="p-base" />
        <span class="p-buf" ref={buf} />
        <span class="p-win" ref={win}><canvas ref={lit} /><span class="p-done" /></span>
        <Show when={peek()}>{(k) => <span class="p-ghost" style={{ transform: `translateX(${k().x}px)` }} />}</Show>
        <span class="p-head" ref={head} />
      </div>
    </div>
  );
}
