/**
 * The time source. It does not follow the video frame by frame: that costs a wake-up for each of them, and
 * WebKit even copies the whole picture from another process to report one. Instead it sleeps until something
 * is due (a line starts or ends, the seconds change) and in between listens to the element's own timeupdate,
 * four times a second. Nothing here is reactive: listeners write to the page themselves.
 */
export interface Clock {
  on(fn: (t: number) => void): () => void;
  /** Runs the listeners now, for a change that isn't time (a resize, new lines). */
  poke(): void;
  stop(): void;
}

/** `due(t)`: the next moment of the video, after `t`, at which a listener has something to do. */
export function createClock(video: HTMLVideoElement, due: (t: number) => number): Clock {
  const fns = new Set<(t: number) => void>();
  let timer = 0;
  const run = () => {
    clearTimeout(timer);
    const t = video.currentTime;
    for (const f of fns) f(t);
    if (video.paused || video.seeking || video.readyState < 3) return;
    timer = window.setTimeout(run, Math.min(1000, Math.max(4, ((due(t) - t) / video.playbackRate) * 1000 + 1)));
  };
  const evs = ["timeupdate", "seeking", "seeked", "loadedmetadata", "ended", "playing", "pause", "ratechange"] as const;
  for (const e of evs) video.addEventListener(e, run);
  return {
    on(fn) { fns.add(fn); return () => fns.delete(fn); },
    poke: run,
    stop() {
      fns.clear();
      clearTimeout(timer);
      for (const e of evs) video.removeEventListener(e, run);
    },
  };
}
