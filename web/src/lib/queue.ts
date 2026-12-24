/** The player's address: what plays, from where, and what comes after it. Nothing here touches the page. */
import type { Mode } from "./types";

export interface QueueItem { id: number; ep: string; mode: Mode; /** Seconds in. */ at?: number }

/**
 * `1:5,1:6:dub,20:3@870`: what plays after this episode. No mode, or one we don't know,
 * means sub. Anything without a show and an episode is left out.
 */
export function parseQueue(q: string | null | undefined): QueueItem[] {
  const out: QueueItem[] = [];
  for (const part of (q ?? "").split(",")) {
    const m = /^(\d+):([^@,:]+)(?::([^@,:]*))?(?:@(\d+(?:\.\d+)?))?$/.exec(part.trim());
    if (m && Number(m[1]) > 0) out.push({ id: Number(m[1]), ep: m[2]!, mode: m[3] === "dub" ? "dub" : "sub", ...(m[4] && { at: Number(m[4]) }) });
  }
  return out;
}
export const writeQueue = (items: readonly QueueItem[]): string =>
  items.map((i) => `${i.id}:${i.ep}${i.mode === "dub" ? ":dub" : ""}${i.at ? `@${Math.round(i.at)}` : ""}`).join(",");

/** What is left of a queue once `id`/`ep` is playing, whether or not the list still names it. */
export function restOfQueue(items: QueueItem[], id: number, ep: string): QueueItem[] {
  const i = items.findIndex((x) => x.id === id && x.ep === ep);
  return i < 0 ? items : items.slice(i + 1);
}

export function watchPath(to: { id: number; ep: string; mode?: Mode; at?: number; queue?: readonly QueueItem[] }): string {
  const q = new URLSearchParams();
  if (to.mode) q.set("mode", to.mode);
  if (to.at) q.set("t", String(Math.round(to.at)));
  if (to.queue?.length) q.set("queue", writeQueue(to.queue));
  const s = q.toString().replace(/%3A/g, ":").replace(/%2C/g, ",").replace(/%40/g, "@");
  return `/watch/${to.id}/${encodeURIComponent(to.ep)}${s ? `?${s}` : ""}`;
}
/** Plays the first and lets the rest wait. */
export const watchAll = ([first, ...queue]: readonly QueueItem[]): string => watchPath({ ...first!, queue });
