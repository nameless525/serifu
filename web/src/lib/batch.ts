/** How far a run of downloads has come, for the bar on the taskbar. */
import type { Download } from "./types";

type Item = Pick<Download, "key" | "state" | "pct">;
const GOING: Download["state"][] = ["queued", "finding", "downloading"];

/**
 * What finishes counts as whole until nothing is under way any more. Otherwise the bar would jump back
 * with every episode that is done.
 */
export class Batch {
  #going = new Map<string, number>();
  #done = new Set<string>();

  put(d: Item) {
    if (GOING.includes(d.state)) { this.#going.set(d.key, d.pct ?? 0); this.#done.delete(d.key); }
    else if (this.#going.delete(d.key) && d.state === "done") this.#done.add(d.key);
    this.#settle();
  }
  drop(key: string) { this.#going.delete(key); this.#done.delete(key); this.#settle(); }
  /** The whole list, after a time in which things may have been missed. */
  all(l: Item[]) {
    const there = new Set(l.map((d) => d.key));
    for (const k of [...this.#going.keys(), ...this.#done]) if (!there.has(k)) this.drop(k);
    l.forEach((d) => this.put(d));
  }
  #settle() { if (!this.#going.size) this.#done.clear(); }

  get n() { return this.#going.size; }
  /** 0 to 1, in hundredths. */
  get part() {
    let sum = this.#done.size * 100;
    for (const p of this.#going.values()) sum += p;
    return Math.floor(sum / (this.#done.size + this.#going.size || 1)) / 100;
  }
}
