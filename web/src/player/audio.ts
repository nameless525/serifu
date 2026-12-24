import { Duck } from "./duck";

/** Safari and the Mac app. Web Audio gets only silence from pieced video there, see duck.ts. */
export const webkit = "GestureEvent" in window;
/** The loudest the volume goes. More than the video's own needs Web Audio. */
export const LOUDEST = webkit ? 1 : 1.5;

/**
 * Night audio, and volume above 100%. Built the first time either is wanted.
 * createMediaElementSource can't be undone, so once the graph exists it stays for the
 * life of the element and night audio is wired in or out of it.
 */
export class Sound {
  #video: HTMLVideoElement;
  #ctx: AudioContext | undefined;
  #src: MediaElementAudioSourceNode | undefined;
  #night: AudioNode[] = [];
  #gain: GainNode | undefined;
  #nightOn = false;
  #volume = 1;
  #wait: (() => void) | undefined;

  #duck: Duck | undefined;
  #down = 1;

  constructor(video: HTMLVideoElement) {
    this.#video = video;
    if (webkit) this.#duck = new Duck(video, (g) => { this.#down = g; this.#apply(); });
  }
  /** Sound on its way into the video. Only wanted where it can't be had from the video itself. */
  get piece() { const d = this.#duck; return d && ((data: Uint8Array, start: number) => d.piece(data, start)); }
  fresh() { this.#duck?.clear(); }


  /** 0 to 1.5 */
  setVolume(v: number) { this.#volume = v; this.#apply(); }
  setNight(on: boolean) { this.#nightOn = on; if (this.#duck) this.#duck.turn(on); else this.#apply(); }

  #apply() {
    const v = this.#volume;
    this.#video.volume = Math.min(1, v) * this.#down;
    if (webkit) return;
    if (!this.#ctx && !this.#nightOn && v <= 1) return;
    if (!this.#ctx) {
      // An audio context made before the first click or key starts suspended, and would mute the video.
      if (navigator.userActivation && !navigator.userActivation.hasBeenActive) return this.#later();
      this.#build();
    }
    const ctx = this.#ctx!;
    void ctx.resume();
    this.#gain!.gain.setTargetAtTime(Math.max(1, v), ctx.currentTime, 0.02);
    this.#wire();
  }

  #later() {
    if (this.#wait) return;
    const go = () => { this.#wait?.(); this.#apply(); };
    this.#wait = () => {
      removeEventListener("pointerup", go, true);
      removeEventListener("keydown", go, true);
      this.#wait = undefined;
    };
    addEventListener("pointerup", go, true);
    addEventListener("keydown", go, true);
  }

  #build() {
    const ctx = (this.#ctx = new AudioContext({ latencyHint: "playback" }));
    this.#src = ctx.createMediaElementSource(this.#video);
    // Rumble down, voices forward, then squeeze the loud parts and lift the whole.
    const low = new BiquadFilterNode(ctx, { type: "lowshelf", frequency: 140, gain: -6 });
    const voice = new BiquadFilterNode(ctx, { type: "peaking", frequency: 2600, Q: 0.8, gain: 3.5 });
    const press = new DynamicsCompressorNode(ctx, { threshold: -36, knee: 18, ratio: 7, attack: 0.004, release: 0.28 });
    const lift = new GainNode(ctx, { gain: 1.25 });
    low.connect(voice).connect(press).connect(lift);
    this.#night = [low, voice, press, lift];
    // Boost and night audio can both push past full scale; this keeps it from cracking.
    const limit = new DynamicsCompressorNode(ctx, { threshold: -2, knee: 0, ratio: 20, attack: 0.002, release: 0.12 });
    this.#gain = new GainNode(ctx, { gain: 1 });
    this.#gain.connect(limit).connect(ctx.destination);
  }

  #wired: boolean | undefined;
  #wire() {
    if (this.#wired === this.#nightOn) return;
    this.#wired = this.#nightOn;
    const out = this.#night[this.#night.length - 1]!;
    this.#src!.disconnect();
    out.disconnect();
    if (this.#nightOn) {
      this.#src!.connect(this.#night[0]!);
      out.connect(this.#gain!);
    } else this.#src!.connect(this.#gain!);
  }

  /** Called on play: browsers suspend contexts when a tab sleeps. */
  wake() { clearTimeout(this.#nap); if (this.#ctx?.state === "suspended") void this.#ctx.resume(); }
  #nap = 0;
  /** A running context costs the same whether anything sounds or not. */
  rest() { clearTimeout(this.#nap); if (this.#ctx) this.#nap = window.setTimeout(() => void this.#ctx?.suspend(), 3000); }
  close() { clearTimeout(this.#nap); this.#duck?.close(); this.#wait?.(); void this.#ctx?.close(); this.#ctx = undefined; }
}
