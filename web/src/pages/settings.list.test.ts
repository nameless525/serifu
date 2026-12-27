import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { pick } from "../lib/fuzzy.ts";
import { listed, SETTINGS } from "./settings.list.ts";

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
    "subtitle colour": "Subtitle colour", "subtitle color": "Subtitle colour", "playback speed": "Playback speed", "update ani-cli": "Keep ani-cli up to date", romaji: "Language of titles", iphone: "Watch on your phone", android: "Watch on your phone", "qr code": "Add a phone", "home screen": "Put Serifu on the Home Screen", "prefered language": "Sub or dub",
  };
  for (const [q, name] of Object.entries(want)) assert.equal(pick(q, SETTINGS, (s) => [s.name, ...s.words.split(", "), `${s.name} ${s.under} ${s.words}`])[0]?.item.name, name, q);
});

test("each page lists what it has, in its own words", () => {
  const names = (o: Partial<Parameters<typeof listed>[0]>) => listed({ desk: false, guest: false, home: false, local: (s) => s, self: "phone", ...o });
  const has = (l: ReturnType<typeof names>, n: string) => l.some((s) => s.name === n);
  const computer = names({ desk: true, self: "computer" });
  assert.ok(has(computer, "Add a phone") && has(computer, "Play in another player") && !has(computer, "Put Serifu on the Home Screen"));
  const app = names({});
  assert.ok(has(app, "Keep ani-cli up to date") && !has(app, "Add a phone") && !has(app, "Download folder"));
  const guest = names({ guest: true, home: true, local: (s) => s.replace("this computer", "your computer") });
  assert.ok(has(guest, "Put Serifu on the Home Screen") && !guest.some((s) => s.part === "tools" || s.key === "prefetch" || s.key === "syncHistory"));
  assert.equal(guest.find((s) => s.name === "Space for downloads")!.row, "On your computer");
  assert.equal(guest.find((s) => s.key === "theme")!.say!("system"), "Same as this phone");
  assert.ok(!has(names({ guest: true }), "Put Serifu on the Home Screen"), "it is there already");
});
