import assert from "node:assert/strict";
import { test } from "node:test";
import { first, pieces, variants } from "./playlist.ts";

const MASTER = `#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="a",NAME="en",DEFAULT=NO,URI="en.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="a",NAME="ja",DEFAULT=YES,URI="ja.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=800000,AVERAGE-BANDWIDTH=1,CODECS="avc1.4d,mp4a.40",RESOLUTION=640x360,AUDIO="a"
low.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080
/x/high.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2500000,RESOLUTION=1280x720
mid.m3u8`;
const B = "http://h/r/master.m3u8";

test("a master playlist gives its renditions and the sound that goes with them", () => {
  const v = variants(MASTER, B);
  assert.deepEqual(v.map((x) => [x.url, x.height, x.rate]), [["http://h/r/low.m3u8", 360, 800000], ["http://h/x/high.m3u8", 1080, 5000000], ["http://h/r/mid.m3u8", 720, 2500000]]);
  assert.equal(v[0]!.audio, "http://h/r/ja.m3u8");
  assert.equal(v[1]!.audio, undefined);
  assert.deepEqual(variants("#EXTM3U\n#EXTINF:4,\na.ts\n#EXT-X-ENDLIST", B), []);
});
test("begins with what was chosen, else with what fills the window", () => {
  const v = variants(MASTER, B);
  const h = (...a: [Parameters<typeof first>[1], number, number]) => first(v, ...a)?.height;
  assert.equal(h("best", 100, 100), 1080);
  assert.equal(h("720", 3000, 2000), 720);
  assert.equal(h("auto", 1200, 700), 720);
  assert.equal(h("auto", 3000, 2000), 1080);
  assert.equal(h("auto", 400, 300), 360);
  assert.equal(first(v.map((x) => ({ ...x, rate: x.rate * 2 })), "auto", 3000, 2000)?.height, 720);
  assert.equal(first([], "auto", 1, 1), undefined);
});
test("finds the piece a moment is in", () => {
  const t = `#EXTM3U\n#EXT-X-MAP:URI="init.mp4"\n#EXTINF:4.0,\na.m4s\n#EXTINF:4.5,x\nb.m4s\n#EXTINF:4,\nc.m4s\n#EXT-X-ENDLIST`;
  const at = (n: number) => pieces(t, B, n).map((u) => u.slice(11));
  assert.deepEqual(at(0), ["init.mp4", "a.m4s"]);
  assert.deepEqual(at(4), ["init.mp4", "b.m4s"]);
  assert.deepEqual(at(8.5), ["init.mp4", "c.m4s"]);
  assert.deepEqual(at(99), []);
  assert.deepEqual(pieces(t.replace("#EXT-X-ENDLIST", ""), B, 0), []);
  assert.deepEqual(pieces(t.replace("#EXTINF:4,", "#EXT-X-BYTERANGE:1@0\n#EXTINF:4,"), B, 0), []);
});
