import { createSignal } from "solid-js";

/* The width of the page is worked out from the window, so no shelf has to measure itself. */
const measure = () => {
  const narrow = innerWidth <= 760; // with the scrollbar, as the styles count it
  const gutter = Math.min(40, Math.max(16, innerWidth * 0.026));
  return { narrow, content: document.documentElement.clientWidth - (narrow ? 0 : 84) - 2 * gutter };
};
const [page, setPage] = createSignal(measure(), { equals: (a, b) => a.narrow === b.narrow && a.content === b.content });
let queued = 0;
addEventListener("resize", () => { queued ||= requestAnimationFrame(() => { queued = 0; setPage(measure()); }); }, { passive: true });

export const narrow = () => page().narrow;
const fit = (min: number, gap: number) => Math.max(1, Math.floor((page().content + gap) / (min + gap)));
/** Posters in a row. */
export const columns = () => (narrow() ? fit(100, 12) : fit(150, 18));
/** About how tall a row of posters is with the space under it, for rows that aren't made yet. */
export const posterRow = () => { const gap = narrow() ? 12 : 18; return ((page().content - (columns() - 1) * gap) / columns()) * 1.5 + 90; };
/** 16:9 frames in a row. */
export const frames = () => (narrow() ? Math.max(1, fit(240, 16)) : fit(270, 24));
/** Airing times in a row. */
export const airings = () => Math.max(2, Math.floor(page().content / (narrow() ? 165 : 215)));

/* One clock for every "in 40 min" on screen. */
const [minute, setMinute] = createSignal(Math.floor(Date.now() / 1000));
const tick = () => { setMinute(Math.floor(Date.now() / 1000)); };
setInterval(() => { if (!document.hidden) tick(); }, 30_000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) tick(); });
/** Unix seconds, renewed twice a minute. */
export const now = minute;
