/** Frames: a small one kept for Home, and a full-size one to keep, with its line drawn in. */
import type { Cue, Settings } from "../lib/types";

const ready = (v: HTMLVideoElement) => v.readyState >= 2 && v.videoWidth > 0;

/** 1280 wide JPEG. The frame is taken at once; scaling and encoding happen off the main thread. */
export async function stillOf(video: HTMLVideoElement): Promise<Blob | undefined> {
  if (!ready(video)) return;
  const w = Math.min(1280, video.videoWidth);
  const h = Math.round((w * video.videoHeight) / video.videoWidth);
  const bmp = await createImageBitmap(video, { resizeWidth: w, resizeHeight: h, resizeQuality: "medium" });
  return encode(bmp);
}

let worker: Worker | undefined;
let idle = 0;
let seq = 0;
/** convertToBlob reads the picture back from the GPU, which can block, so a worker does it. */
function encode(bmp: ImageBitmap): Promise<Blob | undefined> {
  worker ??= new Worker(new URL("./still.worker.ts", import.meta.url), { type: "module" });
  const w = worker;
  const id = ++seq;
  clearTimeout(idle);
  return new Promise((done) => {
    const end = (b?: Blob) => {
      w.removeEventListener("message", got);
      w.removeEventListener("error", bad);
      clearTimeout(idle);
      idle = window.setTimeout(() => { worker?.terminate(); worker = undefined; }, 90_000);
      done(b);
    };
    const got = (e: MessageEvent<{ id: number; blob?: Blob }>) => { if (e.data.id === id) end(e.data.blob); };
    const bad = () => end();
    w.addEventListener("message", got);
    w.addEventListener("error", bad);
    w.postMessage({ id, bmp }, [bmp]);
  });
}

/** The frame at full size as PNG, with the lines on screen drawn the way they look. */
export async function frameWithLines(video: HTMLVideoElement, now: () => { spoken: Cue[]; signs: Cue[] }, subs: Settings["subs"]): Promise<Blob> {
  // Right after a jump the picture is still on its way.
  for (let i = 0; i < 40 && (!ready(video) || video.seeking); i++) await new Promise((r) => setTimeout(r, 100));
  if (!ready(video)) throw new Error("no picture");
  const W = video.videoWidth;
  const H = video.videoHeight;
  const cv = new OffscreenCanvas(W, H);
  const c = cv.getContext("2d")!;
  c.drawImage(video, 0, 0, W, H);
  const lines = now();
  const face = getComputedStyle(document.documentElement);
  const family = face.getPropertyValue(subs.font === "fansub" ? "--say" : "--ui");
  c.textAlign = "center";
  c.lineJoin = "round";
  const put = (cue: Cue, sign: boolean, used: { top: number; bottom: number }) => {
    const size = W * 0.03 * (sign ? 0.72 : subs.size);
    c.font = `${cue.i ? "italic " : ""}700 ${size}px ${family}`;
    c.lineWidth = size * 0.19;
    c.strokeStyle = face.getPropertyValue("--voice-edge");
    c.fillStyle = sign || subs.color === "white" ? "#fff" : face.getPropertyValue("--voice");
    const rows = wrap(c, cue.t, W * 0.8);
    const lh = size * 1.22;
    const top = sign || cue.top;
    let y = top ? H * 0.05 + used.top + size : H * (1 - subs.lift / 100) - used.bottom - (rows.length - 1) * lh - size * 0.24;
    for (const r of rows) { c.strokeText(r, W / 2, y); c.fillText(r, W / 2, y); y += lh; }
    used[top ? "top" : "bottom"] += rows.length * lh;
  };
  const used = { top: 0, bottom: 0 };
  if (subs.shown) {
    if (subs.signs) for (const s of lines.signs) put(s, true, used);
    for (const s of [...lines.spoken].reverse()) put(s, false, used);
  }
  return cv.convertToBlob({ type: "image/png" });
}

function wrap(c: OffscreenCanvasRenderingContext2D, text: string, max: number): string[] {
  const out: string[] = [];
  for (const para of text.split("\n")) {
    const words = para.split(" ");
    const lines = Math.ceil(c.measureText(para).width / max);
    // Even lines, like text-wrap: balance.
    const want = lines > 1 ? Math.min(max, (c.measureText(para).width / lines) * 1.12) : max;
    let row = "";
    for (const w of words) {
      const next = row ? `${row} ${w}` : w;
      if (row && c.measureText(next).width > want) { out.push(row); row = w; } else row = next;
    }
    out.push(row);
  }
  return out;
}

export function download(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
