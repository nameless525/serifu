/** Decisions the player makes, as pure functions. Nothing here touches the DOM. */
import type { Cue, Episode, Mode, Server, Settings, Skip } from "../lib/types";

/* ---------- episodes ---------- */
/** The episode after `ep`. With `skipFiller`, the first aired one that isn't filler; falls back to `known`. */
export function episodeAfter(eps: readonly Episode[] | undefined, ep: string, known: string | undefined, skipFiller: boolean): string | undefined {
  if (!eps?.length || !skipFiller) return known;
  const i = eps.findIndex((e) => e.n === ep);
  if (i < 0) return known;
  for (const e of eps.slice(i + 1)) if (e.aired && !e.filler) return e.n;
  return undefined;
}

/* ---------- openings, endings ---------- */
export const SKIP_WORD: Record<Skip["kind"], string> = { op: "opening", ed: "ending", recap: "recap" };

/** The part of the episode at `t` that has a skip button. It goes away in the last 3 s, when it no longer helps. */
export const skipAt = (skips: readonly Skip[], t: number): Skip | undefined =>
  skips.find((s) => t >= s.s - 0.1 && t < s.e - Math.min(3, (s.e - s.s) / 4));

/** True when playback ran into `s` between `from` and `to`. Jumping into the middle of one doesn't count. */
export const ranInto = (s: Skip, from: number, to: number): boolean => to >= s.s && to < s.e - 1 && to - s.s < 2 && from <= s.s + 1 && to >= from;

/**
 * When the end card appears. The lines say whether anything still happens after the
 * ending: if somebody speaks after it, the card waits for them to finish.
 */
export function endCardAt(len: number, skips: readonly Skip[], cues: readonly Cue[] | undefined): number {
  if (!(len > 0)) return Infinity;
  const ed = skips.find((s) => s.kind === "ed");
  // Only trust the last line if the track covers this episode.
  let last = cues?.length ? cues.reduce((m, c) => Math.max(m, c.e), 0) : 0;
  if (last > len) last = len;
  const latest = Math.max(0, len - 4);
  if (ed) {
    const after = cues?.some((c) => c.s >= ed.e - 1);
    if (!after) return Math.min(ed.s, latest);
    return Math.min(Math.max(ed.e, last + 0.5), latest);
  }
  // Nothing known about the ending: the last stretch, but never over somebody talking.
  return Math.min(Math.max(len - Math.min(20, len * 0.05), last + 1), latest);
}

/** Seconds of video the countdown lasts, so that it reads 10 s on the clock at any speed. */
export const countdownFor = (from: number, len: number, rate: number): number => Math.max(0.5, Math.min(10 * rate, len - from));

/* ---------- picture and servers ---------- */
const USUAL = [2160, 1440, 1080, 720, 576, 480, 360, 240, 144];
/** What people call a picture of this size: a 1920×800 film is 1080p, though only 800 lines are stored. */
export function pictureName(width: number, height: number): number {
  const h = Math.max(height || 0, Math.round(((width || 0) * 9) / 16));
  if (!h) return 0;
  const off = (u: number) => Math.abs(Math.log(u / h));
  return USUAL.reduce((best, u) => (off(u) < off(best) ? u : best));
}

/** Index into `heights` for a preference, or -1 to let the player decide. */
export function pickLevel(heights: readonly number[], want: Settings["quality"] | `${number}`): number {
  if (want === "auto" || !heights.length) return -1;
  const order = heights.map((h, i) => [h, i] as const).sort((a, b) => b[0] - a[0]);
  if (want === "best") return order[0]![1];
  if (want === "worst") return order[order.length - 1]![1];
  const n = Number(want);
  // The best that isn't above what was asked for, else the smallest there is.
  return (order.find(([h]) => h <= n + 8) ?? order[order.length - 1]!)[1];
}

/** The next server worth trying: healthy first, then unprobed, never one that has failed. */
export function nextServer(servers: readonly Server[], failed: ReadonlySet<string>): Server | undefined {
  const left = servers.filter((s) => !failed.has(s.name));
  return left.find((s) => s.ok) ?? left.find((s) => s.ms === null) ?? left[0];
}

/* ---------- words ---------- */
/** "Episode 14, What the River Kept" */
export const episodeName = (ep: string, title?: string): string => `Episode ${ep}${title ? `, ${title}` : ""}`;

export const rateText = (r: number): string => `${Number(r.toFixed(2))}×`;

/** What the player says while it waits. */
export function waitText(stage: "asking" | "opening", seconds: number, mode: Mode, slowMode: boolean): string {
  if (stage === "opening") return seconds >= 4 ? `Waiting for the first picture, ${seconds} s` : "Opening the video";
  const what = slowMode ? `Asking ani-cli for the ${mode}` : "Asking ani-cli for servers";
  return seconds >= 1 ? `${what}, ${seconds} s` : what;
}
