/** Reads just enough of an HLS playlist to know which piece of video a player will ask for first. */
import { pickLevel, pictureName } from "../player/rules.ts";

export interface Variant { url: string; width: number; height: number; rate: number; audio?: string }
const attr = (line: string, name: string) => new RegExp(`[:,]${name}=("[^"]*"|[^,]*)`).exec(line)?.[1]?.replace(/^"|"$/g, "");

/** The renditions in a master playlist. Empty when it is a playlist of video itself. */
export function variants(text: string, base: string): Variant[] {
  const lines = text.split(/\r?\n/);
  const sound = new Map<string, string>();
  for (const l of lines) {
    if (!l.startsWith("#EXT-X-MEDIA:") || attr(l, "TYPE") !== "AUDIO") continue;
    const group = attr(l, "GROUP-ID");
    const uri = attr(l, "URI");
    if (group && uri && (!sound.has(group) || attr(l, "DEFAULT") === "YES")) sound.set(group, new URL(uri, base).href);
  }
  const out: Variant[] = [];
  lines.forEach((l, i) => {
    if (!l.startsWith("#EXT-X-STREAM-INF:")) return;
    const uri = lines.slice(i + 1).find((x) => x && !x.startsWith("#"));
    const [width, height] = (attr(l, "RESOLUTION") ?? "0x0").split("x").map(Number) as [number, number];
    if (uri) out.push({ url: new URL(uri, base).href, width, height, rate: Number(attr(l, "BANDWIDTH")) || 0, audio: sound.get(attr(l, "AUDIO") ?? "") });
  });
  return out;
}

/** What has to be fetched to show the picture at `at`: the header if there is one, and the piece `at` is in. */
export function pieces(text: string, base: string, at: number): string[] {
  // Parts of one big file, or a stream that is still growing, are left to the player.
  if (text.includes("#EXT-X-BYTERANGE") || !text.includes("#EXT-X-ENDLIST")) return [];
  let head: string | undefined;
  let start = 0;
  let long = 0;
  for (const l of text.split(/\r?\n/)) {
    if (l.startsWith("#EXT-X-MAP:")) { if (attr(l, "BYTERANGE")) return []; head = attr(l, "URI"); }
    else if (l.startsWith("#EXTINF:")) long = parseFloat(l.slice(8));
    else if (l && !l.startsWith("#")) {
      if (at < start + long) return [head, l].filter((x): x is string => !!x).map((x) => new URL(x, base).href);
      start += long;
    }
  }
  return [];
}

/** The rendition to begin with: the one chosen, else the first that fills the window and that a usual line can carry. */
export function first(all: readonly Variant[], want: Parameters<typeof pickLevel>[1], w: number, h: number): Variant | undefined {
  const i = pickLevel(all.map((v) => pictureName(v.width, v.height)), want);
  if (i >= 0) return all[i];
  const up = [...all].sort((a, b) => a.rate - b.rate);
  const fits = up.slice(0, (up.findIndex((v) => v.width >= w || v.height >= h) + 1) || up.length);
  return fits.findLast((v) => v.rate <= 5_600_000) ?? fits[0];
}
