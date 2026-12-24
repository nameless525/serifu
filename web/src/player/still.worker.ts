/** Turns a frame into a JPEG small enough for the server (800 KB). */
const post = postMessage as unknown as (m: unknown) => void;
addEventListener("message", async (e: MessageEvent<{ id: number; bmp: ImageBitmap }>) => {
  const { id, bmp } = e.data;
  try {
    const cv = new OffscreenCanvas(bmp.width, bmp.height);
    cv.getContext("2d")!.drawImage(bmp, 0, 0);
    bmp.close();
    let blob = await cv.convertToBlob({ type: "image/jpeg", quality: 0.82 });
    if (blob.size > 780_000) blob = await cv.convertToBlob({ type: "image/jpeg", quality: 0.6 });
    post({ id, blob });
  } catch {
    post({ id });
  }
});
