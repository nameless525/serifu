/** What a tap on the picture means: one of its own, or part of a jump back or ahead that grows with every tap. */
export type Side = -1 | 0 | 1;

/** Two taps this close belong together, and once it jumps the next ones may take longer. */
export const TWICE = 300;
const MORE = 700;

/** The left and the right third jump. */
export const sideOf = (x: number): Side => (x < 1 / 3 ? -1 : x > 2 / 3 ? 1 : 0);

export class Taps {
  #at = -Infinity;
  #side: Side = 0;
  #n = 0;
  /** How many jumps this run has come to, or 0 for a tap of its own. */
  tap(at: number, side: Side): number {
    const soon = at - this.#at < (this.#n ? MORE : TWICE);
    // While it jumps, the other side turns it round at once.
    this.#n = !side || !soon || (!this.#n && side !== this.#side) ? 0 : side === this.#side ? this.#n + 1 : 1;
    this.#at = at;
    this.#side = side;
    return this.#n;
  }
}
