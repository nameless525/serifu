/** How far to turn sound down where it is loud. Plain numbers, so it can be tested. */

/** Seconds between two measurements. */
export const STEP = 0.05;
/** Speech in a mix sits around here (dB below full scale, averaged). Louder than this is turned down, 4 to 1. */
const TALK = -23;
const RATIO = 4;

/** One gain (0 to 1) for every STEP of sound. */
export function loudGains(channels: ArrayLike<number>[], rate: number): Float32Array {
  const n = Math.round(rate * STEP);
  const len = channels[0]?.length ?? 0;
  const out = new Float32Array(Math.ceil(len / n));
  for (let i = 0; i < out.length; i++) {
    let loudest = 0;
    for (const c of channels) {
      let sum = 0;
      const to = Math.min(len, (i + 1) * n);
      for (let k = i * n; k < to; k++) sum += c[k]! * c[k]!;
      loudest = Math.max(loudest, sum / (to - i * n));
    }
    const over = 10 * Math.log10(loudest + 1e-12) - TALK;
    out[i] = over > 0 ? 10 ** ((-over * (1 - 1 / RATIO)) / 20) : 1;
  }
  return out;
}

export const gainAt = (g: Float32Array, t: number): number => g[Math.min(g.length - 1, Math.max(0, Math.floor(t / STEP)))] ?? 1;
