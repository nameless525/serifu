/** The parts of the system around the video: media keys, screen lock, picture in picture. */
import { kit } from "../lib/app";
import type { Cue } from "../lib/types";

export interface MediaKeys { play(): void; pause(): void; by(s: number): void; to(t: number): void; next?: () => void; prev?: () => void }

export interface Playing { title: string; show: string; art: string[] }

export function mediaSession(meta: Playing, k: MediaKeys): () => void {
  if (kit.touch?.android) return kit.touch.nowPlaying(meta, k); // its web view has none of this
  const m = navigator.mediaSession;
  if (!m) return () => {};
  m.metadata = new MediaMetadata({ title: meta.title, artist: meta.show, artwork: meta.art.filter(Boolean).map((src) => ({ src: new URL(src, location.href).href })) });
  const set = (a: MediaSessionAction, f: MediaSessionActionHandler | null) => { try { m.setActionHandler(a, f); } catch { /* not every browser has every action */ } };
  set("play", () => k.play());
  set("pause", () => k.pause());
  set("seekbackward", (d) => k.by(-(d.seekOffset ?? 10)));
  set("seekforward", (d) => k.by(d.seekOffset ?? 10));
  set("seekto", (d) => { if (d.seekTime !== undefined) k.to(d.seekTime); });
  set("nexttrack", k.next ? () => k.next!() : null);
  set("previoustrack", k.prev ? () => k.prev!() : null);
  return () => {
    m.metadata = null;
    m.playbackState = "none";
    for (const a of ["play", "pause", "seekbackward", "seekforward", "seekto", "nexttrack", "previoustrack"] as const) set(a, null);
  };
}

export function mediaPosition(v: HTMLVideoElement) {
  if (kit.touch?.android) return kit.touch.nowAt(v);
  const m = navigator.mediaSession;
  if (!m) return;
  m.playbackState = v.paused ? "paused" : "playing";
  if (Number.isFinite(v.duration) && v.duration > 0) {
    try { m.setPositionState({ duration: v.duration, playbackRate: v.playbackRate, position: Math.min(v.currentTime, v.duration) }); } catch { /* out of range while a source changes */ }
  }
}

/** Keeps the screen on. The browser drops the lock when the tab is hidden, so it is asked for again. */
export class Awake {
  #lock: WakeLockSentinel | undefined;
  #want = false;
  #again = () => { if (!document.hidden && this.#want) void this.#take(); };
  constructor() { document.addEventListener("visibilitychange", this.#again); }
  async #take() {
    if (this.#lock && !this.#lock.released) return;
    try {
      const l = await navigator.wakeLock?.request("screen");
      if (this.#want) this.#lock = l; else void l?.release();
    } catch { /* low battery, or not allowed */ }
  }
  set(on: boolean) {
    this.#want = on;
    if (on) void this.#take();
    else { void this.#lock?.release(); this.#lock = undefined; }
  }
  close() { this.set(false); document.removeEventListener("visibilitychange", this.#again); }
}

interface AppleVideo extends HTMLVideoElement { webkitEnterFullscreen?: () => void }

export async function toggleFullscreen(video: HTMLVideoElement) {
  if (document.fullscreenElement) return document.exitFullscreen();
  // The whole page, so messages and panels outside the player are still seen.
  const page = document.documentElement;
  if (page.requestFullscreen) return page.requestFullscreen({ navigationUI: "hide" });
  (video as AppleVideo).webkitEnterFullscreen?.();
}

export const canPip = (video: HTMLVideoElement) => kit.touch?.canPip(video) || document.pictureInPictureEnabled === true;
export async function togglePip(video: HTMLVideoElement) {
  if (kit.touch?.canPip(video)) return kit.touch.pip(video);
  if (document.pictureInPictureElement) await document.exitPictureInPicture();
  else await video.requestPictureInPicture();
}

/**
 * The browser's own subtitles, for the places ours can't go: the picture-in-picture
 * window and full screen on an iPhone. Off everywhere else.
 */
export function nativeLines(video: HTMLVideoElement, cues: () => readonly Cue[], shown: () => boolean): () => void {
  // One can't be taken out again, and an iPhone's browser keeps its video for the next episodes.
  let track: TextTrack | undefined = video.textTracks[0];
  let filled: readonly Cue[] | undefined;
  const show = () => {
    if (!shown()) return;
    track ??= video.addTextTrack("subtitles", "Subtitles");
    const now = cues();
    if (filled !== now) {
      track.mode = "hidden";
      while (track.cues?.length) track.removeCue(track.cues[0]!);
      for (const c of now) {
        const v = new VTTCue(c.s, c.e, "");
        v.text = c.t.replace(/&/g, "&amp;").replace(/</g, "&lt;");
        track.addCue(v);
      }
      filled = now;
    }
    track.mode = "showing";
  };
  const hide = () => { if (track) track.mode = "disabled"; };
  const pairs = [["enterpictureinpicture", show], ["leavepictureinpicture", hide], ["webkitbeginfullscreen", show], ["webkitendfullscreen", hide]] as const;
  for (const [e, f] of pairs) video.addEventListener(e, f);
  return () => { hide(); for (const [e, f] of pairs) video.removeEventListener(e, f); };
}
