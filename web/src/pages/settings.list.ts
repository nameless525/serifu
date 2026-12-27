/**
 * Every setting in Settings.tsx, in its order, for the search window. settings.list.test.ts reads that page and
 * fails when a row is missing here, has another name or is gone.
 */
import type { DeepPartial } from "../lib/api";
import type { Settings } from "../lib/types";

type Value = string | number | boolean;
type Key = Exclude<keyof Settings, "subs" | "autoSkip"> | `subs.${keyof Settings["subs"]}`;
export interface Setting {
  /** The section's id and its name. */
  part: string; under: string;
  /** What its row says, and what it is called where the section isn't seen. */
  row: string; name: string;
  /** Other words for it, between commas. */
  words: string;
  key?: Key;
  /** Not on every page: only on the computer's own, not on a guest's, or only on a guest's phone while Serifu isn't on its Home Screen. */
  only?: "desk" | "own" | "home";
  /** What it is set to, in the words of the page. */
  say?: (v: Value) => string;
}
type Line = [row: string, name: string, words: string, key?: Key, say?: Setting["say"] | Record<string, string>];

/** What Settings.tsx leaves out somewhere: phones have no other programs, folders or keys, and a guest sets nothing up on the computer. */
const ONLY: Record<string, Setting["only"]> = {
  "Play in": "desk", Folder: "desk", "Where ani-cli is": "desk", "Other programs": "desk", "Installed something just now?": "desk", "Share history with ani-cli": "desk", "Watch on your phone": "desk", "Add a phone": "desk",
  "Get the next episode ready": "own", "Keep ani-cli up to date": "own", "Put Serifu on the Home Screen": "home",
};
const percent = (v: Value) => `${Math.round(Number(v) * 100)}%`;
const picture = { auto: "Automatic", best: "Best there is", worst: "Smallest", 1080: "1080p", 720: "720p", 480: "480p" };
const LIST: [id: string, name: string, rows: Line[]][] = [
  ["playback", "Playback", [
    ["Sub or dub", "", "language, preferred language, audio language, voices, japanese, english dub, subbed, dubbed", "mode", { sub: "Sub", dub: "Dub" }],
    ["Picture quality", "", "resolution, video quality, streaming quality, hd, 1080p, 720p, 480p, data", "quality", picture],
    ["Play in", "Play in another player", "external player, default player, mpv, iina, vlc, syncplay, open with", "player", { app: "Serifu", mpv: "mpv", iina: "IINA", vlc: "VLC", syncplay: "Syncplay" }],
    ["Speed", "Playback speed", "rate, faster, slower, tempo", "speed", (v) => `${+Number(v).toFixed(2)}×`],
    ["Play the next episode by itself", "", "autoplay, auto play, automatic, next episode, binge, continue, countdown", "autoNext"],
    ["Skip by itself", "Skip openings and endings", "auto skip, skip intro, skip outro, automatically, intros, outros, credits, theme song, recap, filler"],
    ["Night audio", "", "night mode, quiet, loud, volume, compressor, dynamic range, dialogue, normalize, sound", "nightAudio"],
    ["Get the next episode ready", "", "preload, prefetch, buffer, load ahead, faster start", "prefetch"],
  ]],
  ["subtitles", "Subtitles", [
    ["Show subtitles", "", "captions, cc, turn off subtitles, hide subtitles, subs", "subs.shown"],
    ["Size", "Subtitle size", "caption size, font size, text size, bigger subtitles, smaller, larger subs", "subs.size", percent],
    ["Height", "Subtitle height", "caption position, subtitle position, higher, lower, move subtitles, bottom", "subs.lift", (v) => `${v}%`],
    ["Colour", "Subtitle colour", "subtitle color, caption color, yellow, white", "subs.color", { yellow: "Yellow", white: "White" }],
    ["Lettering", "Subtitle lettering", "subtitle font, caption font, typeface, fansub, subtitle style", "subs.font", { fansub: "Fansub", interface: "Same as the app" }],
    ["Timing", "Subtitle timing", "subtitle delay, sync subtitles, out of sync, offset, early, late", "subs.delay", (v) => (v ? `${Number(v) > 0 ? "+" : "−"}${Math.abs(Number(v)).toFixed(1)} s` : "On time")],
    ["Signs and songs", "", "on screen text, lyrics, karaoke, translations, typesetting", "subs.signs"],
  ]],
  ["spoilers", "Spoilers", [
    ["Hide spoilers", "", "cover titles, blur, thumbnails, episode pictures, descriptions", "hideSpoilers"],
    ["Episode labels", "", "filler, recap, marks", "episodeLabels"],
  ]],
  ["downloads", "Downloads", [
    ["Quality", "Download quality", "file size, resolution, download size, smaller files", "downloadQuality", picture],
    ["Folder", "Download folder", "where downloads go, download location, save to, directory, path, change folder, storage"],
    ["On this computer", "Space for downloads", "disk space, storage, free space, used, open folder, files"],
  ]],
  ["phones", "Your phone", [
    ["Watch on your phone", "", "phone, iphone, android, ipad, tablet, web app, mobile, wi-fi, network, remote, tailscale, let phones in"],
    ["Add a phone", "", "qr, qr code, scan, pair, connect phone, iphone, android, web app, remove phone, tailscale"],
    ["Put Serifu on the Home Screen", "", "home screen, install, app, web app, icon, add to home screen"],
  ]],
  ["appearance", "Appearance", [
    ["Theme", "", "dark mode, light mode, night mode, appearance, colour scheme, color scheme, black, white, system", "theme", { system: "Same as this computer", dark: "Dark", light: "Light" }],
    ["Titles", "Language of titles", "title language, romaji, english titles, japanese names, show names", "titleLang", { english: "English", romaji: "Romaji" }],
  ]],
  ["tools", "ani-cli and tools", [
    ["Keep ani-cli up to date", "", "update, automatic updates, upgrade, version", "keepAniCli"],
    ["Where ani-cli is", "", "path to ani-cli, location, binary, custom ani-cli"],
    ["Other programs", "", "mpv, iina, vlc, syncplay, ffmpeg, players, install"],
    ["Installed something just now?", "Check for programs again", "refresh, doctor, detect, not found, missing"],
  ]],
  ["data", "Your data", [
    ["Share history with ani-cli", "", "sync history, watch history, terminal", "syncHistory"],
    ["Your AniList", "", "import list, account, profile, myanimelist, mal, sync, tracking"],
  ]],
  ["about", "About", [
    ["Serifu", "About Serifu", "version, privacy, credits, licence, license"],
  ]],
];

export const SETTINGS: Setting[] = LIST.flatMap(([part, under, rows]) => rows.map(([row, name, words, key, say]) => (
  { part, under, row, name: name || row, words, key, only: ONLY[row], say: typeof say === "object" ? (v: Value) => say[String(v)] ?? String(v) : say })));

/** Those that this page has, in its words. `local` and `self` are the ones of lib/platform.ts. */
export const listed = (o: { desk: boolean; guest: boolean; home: boolean; local: (s: string) => string; self: string }): Setting[] => SETTINGS
  .filter((s) => !s.only || { desk: o.desk, own: !o.guest, home: o.home }[s.only])
  .map((s) => ({ ...s, row: o.local(s.row), under: s.only === "home" ? "Your computer" : s.under, say: s.say && ((v) => s.say!(v).replace("this computer", `this ${o.self}`)) }));

/** Where a setting is: Settings.tsx shows the row and marks it for a moment. */
export const settingPath = (s: Setting) => `/settings#${s.part}/${encodeURIComponent(s.row)}`;
/** What it is set to. A copy of ani-cli is kept up to date unless somebody said no. */
export const valueOf = (s: Setting, all: Settings): Value | undefined => {
  if (!s.key) return;
  const [a, b] = s.key.split(".") as [keyof Settings, string?];
  return ((b ? (all[a] as unknown as Record<string, Value>)[b] : all[a]) ?? (a === "keepAniCli" || undefined)) as Value | undefined;
};
/** The change that turns a switch the other way. */
export const turned = (s: Setting, all: Settings): DeepPartial<Settings> => {
  const [a, b] = s.key!.split(".") as [string, string?];
  const v = !valueOf(s, all);
  return b ? { [a]: { [b]: v } } : { [a]: v };
};
