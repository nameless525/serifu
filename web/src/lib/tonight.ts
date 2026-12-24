import type { Mode, Resume, Settings } from "./types";

/**
 * Tonight: fills an evening from what is already being watched.
 *
 * Shows left mid-episode come first, then the rest, each group by when it was last watched.
 * They take turns. One turn is one episode, except that a turn which only finishes off
 * a mostly watched episode goes on to the next one, so nobody sits down for four minutes.
 * An episode that does not fit is passed over and a shorter one may still take its place.
 */
export interface Slot {
  id: number;
  ep: string;
  mode: Mode;
  /** Where it starts, seconds. 0 for a fresh episode. */
  from: number;
  /** Minutes of the evening it takes. */
  min: number;
  resume: Resume;
}
export interface Evening { slots: Slot[]; used: number; spare: number }
export type Pace = Pick<Settings, "speed" | "autoSkip">;

export const SHORTEST = 10;
export const LONGEST = 8 * 60;
/** The usual length of an opening or ending when the real one isn't known yet. */
const SONG = 90;

/** Minutes left in an episode from `from`, with skipped openings and endings taken out. */
export function minutesLeft(r: Resume, fresh: boolean, from: number, pace: Pace): number {
  const len = (!fresh && r.dur) || (r.card.minutes ?? 0) * 60 || r.dur || 24 * 60;
  let left = Math.max(0, len - from);
  const song = (known: [number, number] | undefined, guess: [number, number]) => {
    // Another episode's marks tell us how long the song is, near enough where.
    const [s, e] = known ?? guess;
    left -= Math.max(0, Math.min(e, len) - Math.max(s, from));
  };
  if (len >= 15 * 60) {
    if (pace.autoSkip.op) song(r.ribbon?.op, [60, 60 + SONG]);
    if (pace.autoSkip.ed) song(r.ribbon?.ed, [len - SONG - 30, len - 30]);
  }
  return Math.max(1, left / 60 / (pace.speed || 1));
}

/** The episode after `ep`, or undefined when it is not out or the show is over. */
function after(r: Resume, ep: string): string | undefined {
  if (ep === r.ep) {
    if (r.nextEp) return r.nextEp;
    if (r.kind === "paused" && r.card.aired === undefined) return undefined;
  }
  const last = r.card.aired ?? (r.card.status === "FINISHED" ? r.card.episodes : undefined);
  const n = Math.floor(Number(ep)) + 1;
  return last !== undefined && Number.isFinite(n) && n <= last ? String(n) : undefined;
}

export function plan(resume: Resume[], budget: number, pace: Pace): Evening {
  const shows = resume
    .filter((r, i) => resume.findIndex((o) => o.card.id === r.card.id) === i)
    .sort((a, b) => Number(a.kind === "next") - Number(b.kind === "next") || b.at - a.at)
    .map((r) => ({ r, ep: r.ep as string | undefined, from: r.kind === "paused" ? r.pos : 0 }));
  const slots: Slot[] = [];
  let used = 0;

  /** Takes the show's next episode if it fits. Returns its length, or 0. */
  const take = (s: (typeof shows)[number]): number => {
    if (s.ep === undefined) return 0;
    const min = minutesLeft(s.r, s.ep !== s.r.ep, s.from, pace);
    if (used + min > budget + 0.01) { s.ep = undefined; return 0; }
    slots.push({ id: s.r.card.id, ep: s.ep, mode: s.r.mode, from: s.from, min, resume: s.r });
    used += min;
    s.ep = after(s.r, s.ep);
    s.from = 0;
    return min;
  };

  for (let any = true; any && slots.length < 40;) {
    any = false;
    for (const s of shows) {
      const partial = s.from > 0;
      const got = take(s);
      if (!got) continue;
      any = true;
      if (partial && got < minutesLeft(s.r, true, 0, pace) * 0.5) take(s);
    }
  }
  return { slots, used, spare: Math.max(0, budget - used) };
}

/** The budget that lets one more episode in (dir 1) or takes the last one out (dir -1). */
export function nudge(resume: Resume[], budget: number, pace: Pace, dir: 1 | -1): number {
  const now = plan(resume, budget, pace);
  if (dir < 0) {
    if (now.slots.length <= 1) return budget;
    return Math.max(SHORTEST, Math.ceil(now.used) - 1);
  }
  for (let b = Math.floor(budget) + 1; b <= LONGEST; b++) if (plan(resume, b, pace).used > now.used + 0.01) return b;
  return budget;
}
