/**
 * What the player hands to Home when it is left: the picture it stopped on and where. The server gets both
 * as well, but its answer takes a moment, and until then Home would show the frame before this one.
 */
import { createSignal, untrack } from "solid-js";
import { homeQ } from "./data";
import type { Resume } from "./types";

export interface Frame { id: number; ep: string; canvas: HTMLCanvasElement }
const [frame, put] = createSignal<Frame>();
export { frame };
export function dropFrame() {
  const f = untrack(frame);
  if (!f) return;
  put(undefined);
  // Gives the memory back now instead of at some later collection.
  f.canvas.width = f.canvas.height = 0;
}

export function takeFrame(video: HTMLVideoElement, id: number, ep: string) {
  const canvas = document.createElement("canvas");
  canvas.width = Math.min(1280, video.videoWidth);
  canvas.height = Math.round((canvas.width * video.videoHeight) / video.videoWidth);
  canvas.getContext("2d")!.drawImage(video, 0, 0, canvas.width, canvas.height);
  dropFrame();
  put({ id, ep, canvas });
}

/** Puts a show at the front of Home as it was just left. */
export function leftOff(r: Omit<Resume, "still" | "stillKind"> & Partial<Pick<Resume, "still" | "stillKind">>) {
  homeQ.patch("", (h) => {
    const was = h.resume.find((x) => x.card.id === r.card.id);
    const old = was?.ep === r.ep ? was : undefined;
    const now: Resume = { ...old, still: r.card.cover, stillKind: "cover", ...(old && { still: old.still, stillKind: old.stillKind }), ...r } as Resume;
    return { ...h, resume: [now, ...h.resume.filter((x) => x !== was)] };
  });
}
