/**
 * An iPhone's browser only lets a <video> sound that was asked to play in the very moment of a touch, and here
 * the episode is found seconds after the press on Play. It remembers that for the element, though. So there is one
 * for as long as the page lives: the first press anywhere wakes it while it is still empty, and from then on
 * it may play, also the next episodes, which start by themselves.
 */
type Video = Pick<HTMLVideoElement, "load" | "play" | "pause" | "networkState">;

export class Blessed<V extends Video> {
  readonly video: V;
  #done = false;
  constructor(video: V) { this.video = video; }
  /** Somebody pressed something. `toPlay`: it leads to an episode, so sound is wanted anyway, and it is asked for in full. */
  press(toPlay: boolean) {
    // Something is in it already. Its own Play button is a touch as well.
    if (this.video.networkState !== 0 || (this.#done && !toPlay)) return;
    this.#done = true;
    this.video.load();
    if (!toPlay) return;
    this.video.play().catch(() => {}); // there is nothing to play yet
    this.video.pause();
  }
}
