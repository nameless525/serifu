/**
 * Night audio for WebKit. Web Audio hears nothing of video that comes in pieces there, so the usual
 * way (audio.ts) can't work. Instead each piece's sound is unpacked on the side as it arrives, measured,
 * and the video itself is turned down where it gets loud. Nothing is ever heard from here.
 */
import { gainAt, loudGains, STEP } from "./loud.ts";

interface Piece { start: number; init: Uint8Array; data?: Uint8Array; gains?: Float32Array }

/** Seconds of sound kept behind the picture and ahead of it. A little over a megabyte in all. */
const BEHIND = 40;
const BEYOND = 240;

export class Duck {
  #video: HTMLVideoElement;
  #set: (gain: number) => void;
  #init: Uint8Array | undefined;
  #pieces = new Map<number, Piece>();
  #on = false;
  #timer = 0;
  #gain = 1;
  #ctx: OfflineAudioContext | undefined;

  constructor(video: HTMLVideoElement, set: (gain: number) => void) {
    this.#video = video;
    this.#set = set;
    for (const e of ["playing", "pause", "seeked"]) video.addEventListener(e, this.#run);
  }

  /** One piece of sound on its way into the video, or the header all of them share. */
  piece(data: Uint8Array, start: number) {
    if (String.fromCharCode(...data.subarray(4, 8)) === "ftyp") { this.#init = data; return; }
    if (!this.#init) return;
    const t = this.#video.currentTime;
    for (const [k, p] of this.#pieces) if (p.start < t - BEHIND || p.start > t + BEYOND) this.#pieces.delete(k);
    const p: Piece = { start, init: this.#init, data };
    this.#pieces.set(Math.round(start), p);
    if (this.#on) void this.#measure(p);
  }
  /** Another source: what was measured says nothing about it. */
  clear() { this.#pieces.clear(); this.#init = undefined; this.#to(1); }

  turn(on: boolean) {
    if (on === this.#on) return;
    this.#on = on;
    if (on) for (const p of this.#pieces.values()) void this.#measure(p);
    this.#run();
  }
  close() { clearInterval(this.#timer); this.#on = false; this.#pieces.clear(); for (const e of ["playing", "pause", "seeked"]) this.#video.removeEventListener(e, this.#run); }

  async #measure(p: Piece) {
    const { data, init } = p;
    if (!data) return;
    p.data = undefined;
    const whole = new Uint8Array(init.length + data.length);
    whole.set(init);
    whole.set(data, init.length);
    try {
      this.#ctx ??= new OfflineAudioContext(1, 1, 8000);
      const b = await this.#ctx.decodeAudioData(whole.buffer);
      p.gains = loudGains(Array.from({ length: b.numberOfChannels }, (_, i) => b.getChannelData(i)), b.sampleRate);
    } catch { /* a kind of sound it can't unpack stays as loud as it is */ }
  }

  #run = () => {
    clearInterval(this.#timer);
    if (!this.#on) return this.#to(1);
    if (!this.#video.paused) this.#timer = window.setInterval(() => this.#follow(), STEP * 1000);
  };
  #follow() {
    const t = this.#video.currentTime;
    let want = 1;
    // Down before the loud part begins, back up slowly after it.
    for (const at of [t, t + STEP, t + 2 * STEP]) want = Math.min(want, this.#look(at));
    this.#to(want < this.#gain ? this.#gain + (want - this.#gain) * 0.6 : this.#gain + (want - this.#gain) * 0.08);
  }
  #look(t: number): number {
    for (const p of this.#pieces.values()) if (p.gains && t >= p.start && t < p.start + p.gains.length * STEP) return gainAt(p.gains, t - p.start);
    return this.#gain; // not measured: no jump
  }
  #told = 1;
  #to(g: number) {
    this.#gain = g > 0.995 ? 1 : g;
    if (Math.abs(this.#gain - this.#told) < 0.01 && this.#gain !== 1 || this.#gain === this.#told) return;
    this.#told = this.#gain;
    this.#set(this.#gain);
  }
}
