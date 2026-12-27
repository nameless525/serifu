/**
 * Gets one server's video onto one <video>. No interface in here, and no choice of
 * server either: when a source can't go on it says why, and the caller decides.
 */
import type HlsType from "hls.js";
import unpacker from "hls.js/dist/hls.worker.js?url";
import type { Server, Settings } from "../lib/types";
import { readyLevel } from "../lib/ready";
import { pickLevel, pictureName } from "./rules";

let lib: Promise<typeof HlsType> | undefined;
/** hls.js, fetched once. Called early so it arrives while ani-cli is still looking. */
export const loadHls = () => (lib ??= import("hls.js").then((m) => m.default, (e) => { lib = undefined; throw e; }));

export type FailWhy = "network" | "media" | "stall" | "gone" | "unsupported";
export type Quality = Settings["quality"] | `${number}`;
export interface EngineEvents {
  /** The heights on offer, in the order used by `level`. */
  levels(heights: number[]): void;
  /** The height on screen now. */
  level(height: number): void;
  fail(why: FailWhy): void;
  /** Each piece of sound before it goes in, and where it begins. */
  sound?: ((data: Uint8Array, start: number) => void) | undefined;
}

const NUDGES = 3;
/** Seconds of video kept ahead of the picture. */
const AHEAD = 60;

export class Engine {
  #video: HTMLVideoElement;
  #ev: EngineEvents;
  #hls: HlsType | undefined;
  #turn = 0;
  #loaded = false;
  #dead = true;
  #net = 0;
  #media = 0;
  #watch = 0;
  #lastT = -1;
  #lastTick = 0;
  #still = 0;
  #nudged = 0;
  #off: (() => void) | undefined;
  #resting = false;

  constructor(video: HTMLVideoElement, ev: EngineEvents) {
    this.#video = video;
    this.#ev = ev;
    for (const e of ["play", "seeking"]) video.addEventListener(e, this.#wake);
  }
  /** The video may outlive this. */
  close() {
    this.unload();
    for (const e of ["play", "seeking"]) this.#video.removeEventListener(e, this.#wake);
  }

  async load(server: Server, at: number, quality: Quality) {
    this.unload();
    const turn = this.#turn;
    this.#loaded = true;
    this.#dead = false;
    this.#net = this.#media = this.#nudged = this.#still = 0;
    this.#lastT = -1;
    this.#resting = false;
    this.#tick();
    if (server.kind === "mp4") return this.#file(server.src, at);

    let Hls: typeof HlsType;
    try { Hls = await loadHls(); } catch { if (turn === this.#turn) this.#fail("network"); return; }
    if (turn !== this.#turn) return;
    if (!Hls.isSupported()) {
      if (this.#video.canPlayType("application/vnd.apple.mpegurl")) return this.#file(server.src, at);
      return this.#fail("unsupported");
    }

    // A server that has stopped should cost seconds, not the minutes hls.js would give it.
    const policy = (ttfb: number, tries: number) => ({
      default: {
        maxTimeToFirstByteMs: ttfb,
        maxLoadTimeMs: 60_000,
        timeoutRetry: { maxNumRetry: 1, retryDelayMs: 0, maxRetryDelayMs: 0 },
        errorRetry: { maxNumRetry: tries, retryDelayMs: 400, maxRetryDelayMs: 1500 },
      },
    });
    const hls = (this.#hls = new Hls({
      startPosition: at > 0 ? at : -1,
      // Unpacking a piece takes 10 to 30 ms, which would show as a stutter if it happened on the page.
      workerPath: unpacker,
      maxBufferLength: AHEAD,
      maxBufferSize: 30_000_000,
      // Enough to hear a few lines again. What is further back comes from the browser's cache.
      backBufferLength: 30,
      frontBufferFlushThreshold: 120,
      // The relay is on this machine: begin at a good picture and let measurements correct it.
      abrEwmaDefaultEstimate: 8_000_000,
      abrEwmaDefaultEstimateMax: 20_000_000,
      // Without this it first fetches a piece at the lowest quality, only to time it.
      testBandwidth: false,
      capLevelToPlayerSize: quality === "auto",
      enableWebVTT: false,
      enableIMSC1: false,
      enableCEA708Captions: false,
      renderTextTracksNatively: false,
      manifestLoadPolicy: policy(8000, 1),
      playlistLoadPolicy: policy(8000, 2),
      fragLoadPolicy: policy(9000, 3),
      keyLoadPolicy: policy(8000, 2),
    }));
    const E = Hls.Events;
    hls.on(E.MANIFEST_PARSED, (_, d) => {
      const heights = d.levels.map((l) => pictureName(l.width, l.height));
      this.#ev.levels(heights);
      const i = pickLevel(heights, quality);
      if (i >= 0) hls.startLevel = hls.nextLevel = i;
      else {
        // Its first piece was fetched ahead of time, so begin there. Measurements take over from the second one.
        const url = readyLevel(server.src);
        const r = url ? d.levels.findIndex((l) => l.url.includes(url)) : -1;
        if (r >= 0) hls.startLevel = r;
      }
    });
    hls.on(E.LEVEL_SWITCHED, (_, d) => { const l = hls.levels[d.level]; if (l) this.#ev.level(pictureName(l.width, l.height)); });
    const sound = this.#ev.sound;
    if (sound) hls.on(E.BUFFER_APPENDING, (_, d) => { if (d.type === "audio") sound(d.data, d.frag.start); });
    hls.on(E.FRAG_BUFFERED, () => { this.#net = 0; });
    hls.on(E.ERROR, (_, d) => {
      const code = d.response?.code;
      // The session itself has gone, so its other servers won't answer either.
      if (code === 410) return this.#fail("gone");
      if (!d.fatal) return;
      if (d.type === Hls.ErrorTypes.MEDIA_ERROR && this.#media < 2) {
        this.#media++;
        if (this.#media === 2) hls.swapAudioCodec();
        hls.recoverMediaError();
      } else if (d.type === Hls.ErrorTypes.NETWORK_ERROR && this.#net < 1 && this.#video.readyState > 2) {
        // There is still picture in the buffer: one quiet second try while it plays.
        this.#net++;
        hls.startLoad();
      } else this.#fail(d.type === Hls.ErrorTypes.MEDIA_ERROR ? "media" : "network");
    });
    hls.loadSource(server.src);
    hls.attachMedia(this.#video);
  }

  /** Files, and HLS where the browser plays it by itself. */
  #file(src: string, at: number) {
    const v = this.#video;
    const meta = () => {
      if (at > 0) v.currentTime = at;
      this.#ev.level(pictureName(v.videoWidth, v.videoHeight));
    };
    const bad = () => { if (v.error) this.#fail(v.error.code === MediaError.MEDIA_ERR_DECODE ? "media" : "network"); };
    v.addEventListener("loadedmetadata", meta, { once: true });
    v.addEventListener("error", bad);
    this.#off = () => { v.removeEventListener("loadedmetadata", meta); v.removeEventListener("error", bad); };
    this.#ev.levels([]);
    v.src = src;
  }

  setQuality(q: Quality) {
    const hls = this.#hls;
    if (!hls) return;
    this.#wake();
    hls.config.capLevelToPlayerSize = q === "auto";
    // The next segment changes, so the picture never stops for it.
    hls.nextLevel = pickLevel(hls.levels.map((l) => pictureName(l.width, l.height)), q);
  }

  #tick() { clearInterval(this.#watch); this.#watch = window.setInterval(() => this.#check(), 1000); }

  /**
   * hls.js looks at the buffer ten times a second for as long as it lives. Paused with everything loaded there
   * is nothing to look at, so all of it stops until the next play or jump.
   */
  #rest() {
    this.#resting = true;
    clearInterval(this.#watch);
    this.#hls?.stopLoad();
    this.#gaps()?.clearInterval();
  }
  #wake = () => {
    if (!this.#resting || this.#dead) return;
    this.#resting = false;
    this.#tick();
    this.#gaps()?.setInterval(100);
    this.#hls?.startLoad(this.#video.currentTime, true);
  };
  /** The one of its timers that has no switch of its own. */
  #gaps() { return (this.#hls as unknown as { gapController?: { clearInterval(): void; setInterval(ms: number): void } } | undefined)?.gapController; }

  #ahead(): number {
    const v = this.#video;
    const b = v.buffered;
    for (let i = b.length - 1; i >= 0; i--) if (b.start(i) <= v.currentTime + 0.5 && b.end(i) > v.currentTime) return b.end(i) - v.currentTime;
    return 0;
  }

  /** Somebody has to notice when the picture just stops. */
  #check() {
    const v = this.#video;
    if (v.paused && !v.seeking && v.readyState > 2 && (!this.#hls || this.#ahead() >= Math.min(AHEAD - 12, v.duration - v.currentTime - 1))) return this.#rest();
    const now = performance.now();
    const slept = now - this.#lastTick > 5000;
    this.#lastTick = now;
    if (v.paused || v.ended || slept || v.currentTime !== this.#lastT) {
      if (v.currentTime !== this.#lastT && !slept) this.#nudged = 0;
      this.#lastT = v.currentTime;
      this.#still = 0;
      return;
    }
    this.#still++;
    if (this.#ahead() > 1 && !v.seeking) {
      if (this.#still < 3) return;
      if (this.#nudged++ < NUDGES) { v.currentTime += 0.1 * this.#nudged; this.#still = 0; } else this.#fail("stall");
    } else if (this.#still >= 14) this.#fail("stall");
  }

  #fail(why: FailWhy) {
    if (this.#dead) return;
    // The element keeps its last picture: the caller may want it while it finds another source.
    this.#dead = true;
    clearInterval(this.#watch);
    this.#hls?.stopLoad();
    this.#ev.fail(why);
  }

  unload() {
    this.#turn++;
    this.#dead = true;
    clearInterval(this.#watch);
    this.#off?.();
    this.#off = undefined;
    const v = this.#video;
    if (this.#hls) {
      this.#hls.destroy();
      this.#hls = undefined;
    } else if (this.#loaded && v.src) {
      v.removeAttribute("src");
      v.load();
    }
    this.#loaded = false;
  }
}
