import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { pick } from "../lib/fuzzy.ts";
import { SETTINGS } from "./settings.list.ts";

const page = readFileSync(new URL("./Settings.tsx", import.meta.url), "utf8");

/** The rows as the page writes them, under the section each stands in. */
function rows(): string[] {
  const out = new Set<string>();
  // Tools has parts of its own above its section.
  for (const piece of page.split(/(?=<Group id="|\nfunction )/)) {
    const part = /^<Group id="(\w+)"/.exec(piece)?.[1] ?? (/^\nfunction Tools\b/.test(piece) ? "tools" : undefined);
    if (part) for (const m of piece.matchAll(/<(?:Row|Flip|summary class="set"><Words) name=(?:"([^"]+)"|\{`(\w+)\$)/g)) out.add(`${part}: ${m[1] ?? m[2]}`);
  }
  return [...out];
}

test("the search window knows every setting on the page, and no others", () => {
  const listed = SETTINGS.map((s) => `${s.part}: ${s.row}`);
  assert.ok(rows().length > 25, "the page is written in another way now");
  assert.deepEqual([...listed].sort(), rows().sort());
  assert.equal(new Set(SETTINGS.map((s) => s.name)).size, SETTINGS.length, "two have the same name");
});

test("the sections have the names they have on the page", () => {
  const parts = [...page.matchAll(/\["(\w+)", "([^"]+)"\]/g)].map((m) => `${m[1]}: ${m[2]}`);
  for (const s of SETTINGS) assert.ok(parts.includes(`${s.part}: ${s.under}`), s.under);
});

test("a setting is found by its name, by other words and with mistakes", () => {
  const want: Record<string, string> = {
    "subtitle size": "Subtitle size", "subtitel size": "Subtitle size", "bigger subtitles": "Subtitle size", "font size": "Subtitle size", autoplay: "Play the next episode by itself", "auto play": "Play the next episode by itself",
    autpolay: "Play the next episode by itself", "dark mode": "Theme", "drak mode": "Theme", darkmode: "Theme", "where do downloads go": "Download folder", "change download folder": "Download folder", "downlaod folder": "Download folder",
    "skip intro": "Skip openings and endings", "how do i turn off subtitles": "Show subtitles", "subtitles out of sync": "Subtitle timing", "hide spoilers": "Hide spoilers", "nightaudio": "Night audio", "video quality": "Picture quality",
    "subtitle colour": "Subtitle colour", "subtitle color": "Subtitle colour", "playback speed": "Playback speed", "update ani-cli": "Keep ani-cli up to date", romaji: "Language of titles", "prefered language": "Sub or dub",
  };
  for (const [q, name] of Object.entries(want)) assert.equal(pick(q, SETTINGS, (s) => [s.name, ...s.words.split(", "), `${s.name} ${s.under} ${s.words}`])[0]?.item.name, name, q);
});
