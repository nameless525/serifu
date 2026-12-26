/**
 * What can be known from the lines alone. Pure functions, no DOM, no imports at
 * run time, so `node --test` can run them as they are.
 */
import type { Cue, RibbonData } from "./types";

/** Seeks land a few milliseconds off, so a line counts as started this early. */
const EPS = 0.06;
/** Two people talking at once overlap for longer than this. Anything less is loose timing, and would only flash the old line under the new one. */
const HANDOVER = 0.25;

export interface CueIndex {
  cues: readonly Cue[];
  /** Start of each cue. */
  s: Float64Array;
  /** Latest end among cues 0..i, so overlapping lines can be found by walking back. */
  maxE: Float64Array;
}

export function indexCues(cues: readonly Cue[]): CueIndex {
  const s = new Float64Array(cues.length);
  const maxE = new Float64Array(cues.length);
  let end = -Infinity;
  for (let i = 0; i < cues.length; i++) {
    const c = cues[i]!;
    s[i] = c.s;
    maxE[i] = end = Math.max(end, c.e);
  }
  return { cues, s, maxE };
}

/** Index of the last cue that has started at `t`, or -1. Binary search. */
export function lastStarted(ix: CueIndex, t: number): number {
  const at = t + EPS;
  let lo = 0;
  let hi = ix.s.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (ix.s[mid]! <= at) lo = mid + 1;
    else hi = mid;
  }
  return lo - 1;
}

/** Index of the line being spoken at `t`, or -1. With overlaps, the latest to start. */
export function speakingAt(ix: CueIndex, t: number): number {
  for (let i = lastStarted(ix, t); i >= 0 && ix.maxE[i]! > t; i--) if (ix.cues[i]!.e > t) return i;
  return -1;
}

/** Every moment at which what is on screen changes, in order. Starts are a frame's half early: showing a line takes a moment too. */
export function turnsOf(...lists: (readonly Cue[])[]): Float64Array {
  return Float64Array.from(lists.flatMap((l) => l.flatMap((c) => [c.s - 0.02, c.e]))).sort();
}
/** The first of them after `t`, Infinity after the last. */
export function turnAfter(turns: Float64Array, t: number): number {
  let lo = 0;
  let hi = turns.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (turns[mid]! <= t) lo = mid + 1;
    else hi = mid;
  }
  return turns[lo] ?? Infinity;
}

/** Every cue on screen at `t`, in order. Usually none or one. A line that is done by the time the next one starts leaves as that one comes. */
export function activeAt(ix: CueIndex, t: number): number[] {
  const out: number[] = [];
  const last = lastStarted(ix, t);
  const from = ix.s[last]!;
  for (let i = last; i >= 0 && ix.maxE[i]! > t; i--) {
    const c = ix.cues[i]!;
    if (c.e > t && (c.s === from || c.e > from + HANDOVER)) out.push(i);
  }
  return out.reverse();
}

/** "Hear it again": the current line, or the last one spoken. -1 before the first. */
export const againLine = lastStarted;

/** One line back: before the current line, or the last one if nobody is speaking. */
export function prevLine(ix: CueIndex, t: number): number {
  const i = lastStarted(ix, t);
  if (i < 0) return -1;
  return ix.cues[i]!.e > t ? Math.max(0, i - 1) : i;
}

/** The next line to start, or -1 after the last. */
export function nextLine(ix: CueIndex, t: number): number {
  const i = lastStarted(ix, t) + 1;
  return i < ix.s.length ? i : -1;
}

/**
 * The line a point on the scrubber refers to: the one spoken there, else one that
 * starts or ends within `slack` seconds (what a couple of pixels are worth).
 */
export function lineNear(ix: CueIndex, t: number, slack: number): number {
  const now = speakingAt(ix, t);
  if (now >= 0) return now;
  const prev = lastStarted(ix, t);
  const next = prev + 1;
  const dp = prev >= 0 ? t - ix.maxE[prev]! : Infinity;
  const dn = next < ix.s.length ? ix.s[next]! - t : Infinity;
  if (Math.min(dp, dn) > slack) return -1;
  return dn <= dp ? next : prev;
}

export interface Gap { /** Index of the cue after the silence, `cues.length` for the end. */ before: number; s: number; e: number }

/** Silences of at least `min` seconds, counting the start and, if `len` is known, the end. */
export function gapsOf(ix: CueIndex, min = 30, len = 0): Gap[] {
  const out: Gap[] = [];
  let end = 0;
  for (let i = 0; i < ix.s.length; i++) {
    if (ix.s[i]! - end >= min) out.push({ before: i, s: end, e: ix.s[i]! });
    end = Math.max(end, ix.maxE[i]!);
  }
  if (ix.s.length && len - end >= min) out.push({ before: ix.s.length, s: end, e: len });
  return out;
}

export function gapText(seconds: number): string {
  if (seconds < 100) return `${Math.round(seconds)} seconds without dialogue`;
  const m = Math.round(seconds / 60);
  return `${m} ${m === 1 ? "minute" : "minutes"} without dialogue`;
}

/** How fast each line is spoken, 0-1, with the episode's 95th percentile at 1. */
export function lineHeights(cues: readonly Cue[]): Float32Array {
  const v = Float32Array.from(cues, (c) => c.t.length / Math.max(0.5, c.e - c.s));
  if (!v.length) return v;
  const top = Float32Array.from(v).sort()[Math.round((v.length - 1) * 0.95)] || 1;
  return v.map((x) => Math.min(1, Math.max(0.12, x / top)));
}

/**
 * Fits ribbon buckets to `n` bars, keeping peaks: squeezing by average would turn a
 * quick exchange into mush. Returns 0-1.
 */
export function fitBars(bars: string, n: number): Float32Array {
  const out = new Float32Array(Math.max(0, n));
  const len = bars.length;
  if (!len) return out;
  for (let i = 0; i < out.length; i++) {
    const a = Math.floor((i * len) / n);
    const b = Math.max(a + 1, Math.ceil(((i + 1) * len) / n));
    let top = 0;
    for (let j = a; j < b && j < len; j++) top = Math.max(top, bars.charCodeAt(j) - 48);
    out[i] = Math.min(9, top) / 9;
  }
  return out;
}

/** The same shape the server sends, for a track that is already here. */
export function ribbonFrom(cues: readonly Cue[], len: number, op?: [number, number], ed?: [number, number]): RibbonData {
  const N = 480;
  const v = new Float64Array(N);
  if (len > 0) {
    for (const c of cues) {
      const rate = c.t.length / Math.max(0.5, c.e - c.s);
      const a = Math.max(0, Math.floor((c.s / len) * N));
      const b = Math.min(N - 1, Math.floor((c.e / len) * N));
      for (let i = a; i <= b; i++) v[i] = Math.max(v[i]!, rate);
    }
  }
  const said = v.filter((x) => x > 0).sort();
  const top = said[Math.round((said.length - 1) * 0.95)] || 1;
  let bars = "";
  for (const x of v) bars += x ? Math.min(9, Math.max(1, Math.round((x / top) * 9))) : 0;
  return { bars, len, ...(op && { op }), ...(ed && { ed }) };
}

/** Lower case, no accents, no punctuation, single spaces. */
export const plain = (s: string): string =>
  s
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim();

/** 0:07, 12:41, 1:02:03 */
export function clock(t: number): string {
  if (!Number.isFinite(t) || t < 0) t = 0;
  const s = Math.floor(t);
  const h = Math.floor(s / 3600);
  const m = Math.floor(s / 60) % 60;
  const ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

/** "12 minutes 41 seconds", for screen readers. */
export function clockSpoken(t: number): string {
  const s = Math.max(0, Math.floor(Number.isFinite(t) ? t : 0));
  const part = (n: number, w: string) => (n ? `${n} ${w}${n === 1 ? "" : "s"}` : "");
  return (
    [part(Math.floor(s / 3600), "hour"), part(Math.floor(s / 60) % 60, "minute"), part(s % 60, "second")]
      .filter(Boolean)
      .join(" ") || "0 seconds"
  );
}
