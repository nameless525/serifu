/**
 * Has the likely next episode ready to start: finds its links, then puts the first piece of video the
 * player will ask for in the browser's cache. Without it the first press waits a second for that piece.
 */
import { nextServer } from "../player/rules";
import { api } from "./api";
import { first, pieces, variants } from "./playlist";
import { settings } from "./state";
import type { Mode } from "./types";

let done = "";
let begun: { src: string; url: string } | undefined;
/** The rendition whose first piece is already here, so the player begins with that one. */
export const readyLevel = (src: string) => (begun?.src === src ? begun.url : undefined);

/** Aborting stops the looking. A piece of video that is on its way is finished: the player may be waiting for it. */
export async function makeReady(req: { id: number; ep: string; mode: Mode }, signal: AbortSignal): Promise<void> {
  try {
    const s = await api.play(req, signal);
    const srv = nextServer(s.servers, new Set());
    if (!srv || srv.kind !== "hls" || (navigator as { connection?: { saveData?: boolean } }).connection?.saveData) return;
    const key = `${srv.src} ${Math.floor(s.resumeAt)}`;
    if (done === key) return;
    const text = async (url: string) => { const r = await fetch(url, { signal }); if (!r.ok) throw r; return r.text(); };
    const src = new URL(srv.src, location.href).href;
    const top = await text(src);
    const v = first(variants(top, src), settings().quality, innerWidth * devicePixelRatio, innerHeight * devicePixelRatio);
    const parts = pieces(v ? await text(v.url) : top, v?.url ?? src, s.resumeAt);
    if (v?.audio) parts.push(...pieces(await text(v.audio), v.audio, s.resumeAt));
    if (signal.aborted || !parts.length) return;
    done = key;
    begun = v && { src: srv.src, url: v.url };
    await Promise.all(parts.map(async (u) => { const r = await fetch(u, { priority: "low" }); await r.arrayBuffer(); }));
  } catch { /* It only saves time. Pressing play says what is wrong, if anything is. */ }
}
