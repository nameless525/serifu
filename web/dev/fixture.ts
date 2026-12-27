/**
 * Made-up data behind the real API, for building pages without the Go server and for looking at
 * awkward cases (1,100 episodes, missing covers, endless titles). Only reachable through
 * SERIFU_FILM=/path/to/any.mp4 stands in for every episode, so the player can be looked at too.
 * `SERIFU_FIXTURE=1 npx vite` ("empty" for the first run, "bare" for a first run without ani-cli, "guest" for a page of another computer; SERIFU_PHONES=0 for a computer that lets none in, "gone" for one that can't): nothing in src/ imports it, so it cannot end up in the build.
 */
import { createReadStream, readFileSync, statSync } from "node:fs";
import type { IncomingMessage, ServerResponse } from "node:http";
import type { Plugin } from "vite";
import { match } from "../src/lib/fuzzy.ts";
import type { Airing, Boot, Card, ChainItem, CueTrack, Doctor, Download, DownloadSpace, Episode, Found, Home, Media, PhoneCode, Phones, Quote, Resume, RibbonData, SearchResult, ServerEvent, Session, Settings, Skip } from "../src/lib/types.ts";

const A = "https://s4.anilist.co/file/anilistcdn/media/anime/";
const now = () => Math.floor(Date.now() / 1000);
const H = 3600, D = 86400;

const empty = process.env.SERIFU_FIXTURE === "empty" || process.env.SERIFU_FIXTURE === "bare";
const bare = process.env.SERIFU_FIXTURE === "bare";
const guest = process.env.SERIFU_FIXTURE === "guest";

type Row = [id: number, main: string, native: string, cover: string, score: number | undefined, eps: number | undefined, hue: number, tint: number, banner?: string, extra?: Partial<Card>];
const rows: Row[] = [
  [5114, "Fullmetal Alchemist: Brotherhood", "鋼の錬金術師", "cover/large/bx5114-nSWCgQlmOMtj.jpg", 90, 64, 82, 0.9, "banner/5114-q0V5URebphSG.jpg", { year: 2009, season: "SPRING", genres: ["Action", "Adventure", "Drama"] }],
  [16498, "Attack on Titan", "進撃の巨人", "cover/large/bx16498-buvcRTBx4NSm.jpg", 85, 25, 60, 1, "banner/16498-8jpFCOcDmneX.jpg"],
  [101922, "Demon Slayer: Kimetsu no Yaiba", "鬼滅の刃", "cover/large/bx101922-WBsBl0ClmgYL.jpg", 82, 26, 190, 0.6],
  [113415, "JUJUTSU KAISEN", "呪術廻戦", "cover/large/bx113415-LHBAeoZDIsnF.jpg", 84, 24, 20, 1, "banner/113415-jQBSkxWAAk83.jpg"],
  [1535, "Death Note", "デスノート", "cover/large/bx1535-kUgkcrfOrkUM.jpg", 84, 37, 0, 0, undefined, { year: 2006, season: "FALL" }],
  [21459, "My Hero Academia", "僕のヒーローアカデミア", "cover/large/bx21459-nYh85uj2Fuwr.jpg", 77, 13, 100, 1],
  [11061, "Hunter x Hunter (2011)", "HUNTER×HUNTER", "cover/large/bx11061-y5gsT1hoHuHw.png", 89, 148, 95, 0.9, "banner/11061-8WkkTZ6duKpq.jpg"],
  [21087, "One-Punch Man", "ワンパンマン", "cover/large/bx21087-B5DHjqZ3kW4b.jpg", 82, 12, 80, 0.8, "banner/21087-sHb9zUZFsHe1.jpg"],
  [21, "ONE PIECE", "ワンピース", "cover/large/bx21-ELSYx3yMPcKM.jpg", 87, undefined, 230, 0.9, undefined, { status: "RELEASING", aired: 1124, year: 1999 }],
  [20605, "Tokyo Ghoul", "東京喰種トーキョーグール", "cover/medium/b20605-k665mVkSug8D.jpg", 76, 12, 40, 1],
  [900001, "The Reincarnated Bookkeeper Who Was Exiled From the Guild for Being Too Thorough Now Audits the Demon King’s Accounts in Another World Second Season Part Two", "追放された簿記係は異世界で魔王の帳簿を監査する 第二期", "", undefined, undefined, 300, 0.7, undefined, { status: "RELEASING", aired: 3, minutes: undefined, year: 2026, season: "WINTER" }],
  [153518, "Delicious in Dungeon", "ダンジョン飯", "cover/large/bx153518-IVXPDY5ph3kO.jpg", 85, 24, 49, 1, "banner/153518-7uRvV7SLqmHV.jpg", { year: 2024, season: "WINTER" }],
  [140960, "SPY x FAMILY", "SPY×FAMILY", "cover/large/bx140960-Kb6R5nYQfjmP.jpg", 83, 12, 196, 0.34, "banner/140960-Z7xSvkRxHKfj.jpg", { year: 2022 }],
  [154587, "Frieren: Beyond Journey’s End", "葬送のフリーレン", "cover/large/bx154587-qQTzQnEJJ3oB.jpg", 91, 28, 136, 0.99, "banner/154587-ivXNJ23SM1xB.jpg", { year: 2023, season: "FALL" }],
  [161645, "The Apothecary Diaries", "薬屋のひとりごと", "cover/large/bx161645-QLbzHXiYRgV2.jpg", 88, 24, 41, 1, "banner/161645-oqzTZYIvviWI.jpg", { year: 2023, season: "FALL" }],
  [21519, "Your Name.", "君の名は。", "cover/large/bx21519-SUo3ZQuCbYhJ.png", 85, 1, 238, 1, "banner/21519-1ayMXgNlmByb.jpg", { year: 2016, format: "MOVIE", minutes: 106 }],
  [900002, "Untitled Film", "", "", undefined, 1, 0, 0, undefined, { format: "MOVIE", minutes: 104, status: "NOT_YET_RELEASED", aired: 0, genres: [] }],
];
const cards: Card[] = rows.map(([id, main, native, cover, score, episodes, hue, tint, , extra]) => ({
  id, title: { main, romaji: main, native }, cover: cover && A + cover, coverSmall: cover && A + cover.replace("/large/", "/medium/").replace(/medium\/bx/, "medium/bx"),
  color: { hue, tint }, format: "TV", status: "FINISHED", episodes, aired: episodes, year: 2013, season: "SPRING", score, minutes: 24, genres: ["Action"], ...extra,
}));
const lib = new Map<number, Card["entry"]>(empty ? [] : [
  [5114, { status: "watching", ep: "13", nextEp: "14", updatedAt: now() - 20 * H }], [113415, { status: "watching", ep: "4", nextEp: "5", updatedAt: now() - 2 * D }],
  [11061, { status: "watching", ep: "87", nextEp: "88", updatedAt: now() - 3 * D, score: 90 }], [21087, { status: "watching", ep: "2", nextEp: "3", updatedAt: now() - 4 * D }],
  [16498, { status: "watching", ep: "21", nextEp: "22", updatedAt: now() - 9 * D }], [21, { status: "paused", ep: "1100", nextEp: "1101", updatedAt: now() - 40 * D }],
  [1535, { status: "completed", ep: "37", score: 85, updatedAt: now() - 400 * D }], [20605, { status: "planned", ep: "", nextEp: "1", updatedAt: now() - 30 * D }], [900001, { status: "watching", ep: "2", nextEp: "3", updatedAt: now() - D }],
]);
const card = (id: number): Card => { const c = cards.find((x) => x.id === id) ?? cards[0]; return { ...c, entry: lib.get(id) }; };
const banner = (id: number) => { const b = rows.find((r) => r[0] === id)?.[8]; return b && A + b; };

function ribbon(seed: number, len = 1450): RibbonData {
  let s = seed * 7919 + 13;
  const r = () => ((s = Math.imul(s ^ (s >>> 15), 2246822519) + 0x9e3779b9 | 0) >>> 0) / 4294967296;
  const bars = Array.from({ length: 480 }, () => 0);
  let t = 100;
  while (t < len - 95) {
    for (let i = 0; i < 3 + r() * 13 && t < len - 95; i++) { const d = 1.1 + r() * 3.4; for (let x = t; x < t + d; x += 1) bars[Math.min(479, Math.floor(x / len * 480))] = 3 + Math.floor(r() * 7); t += d + 0.15 + r(); }
    t += r() < 0.22 ? 25 + r() * 60 : 3 + r() * 13;
  }
  return { bars: bars.join(""), op: [3, 93], ed: [len - 95, len - 5], len };
}
const res = (id: number, ep: string, pos: number, at: number, o: Partial<Resume> = {}): Resume => ({
  card: card(id), kind: "paused", ep, pos, dur: 1450, at, mode: "sub", still: banner(id) ?? card(id).cover, stillKind: "banner", ribbon: ribbon(Number(ep)), nextEp: String(+ep + 1), ...o,
});
const resume = (): Resume[] => [
  res(5114, "14", 761, now() - 20 * H, { epTitle: "What the River Kept", line: "If we leave the lamp on,\nshe’ll know we meant to come back." }),
  res(113415, "5", 870, now() - 2 * D), res(11061, "88", 400, now() - 3 * D),
  res(21087, "3", 0, now() - 4 * D, { kind: "next", dur: 0, nextEp: undefined }), res(16498, "22", 1210, now() - 9 * D),
  res(900001, "3", 0, now() - D, { kind: "next", dur: 0, ribbon: undefined, still: "", stillKind: "cover", nextEp: undefined }),
];
const today = (): Airing[] => [[21, 1125, -4 * H], [113415, 9, -1.5 * H], [21087, 11, 0.7 * H], [21459, 6, 4.2 * H], [900001, 4, 5 * H], [20605, 3, 6.2 * H], [16498, 8, 7 * H]].map(([id, ep, o]) => ({ card: card(id), ep, at: Math.round((now() + o) / 300) * 300 }));
const many = (n: number, from = 0): Card[] => Array.from({ length: n }, (_, i) => { const c = card(cards[(i + from) % cards.length].id); return { ...c, id: i + from < cards.length ? c.id : c.id * 1000 + i + from }; });
const home = (): Home => ({
  resume: empty ? [] : resume(), today: today(), at: now(),
  shelves: [{ id: "season", title: "Popular this season", items: many(24), query: "season=WINTER&year=2026&sort=popular" }, { id: "trending", title: "Trending", items: many(24, 5), query: "sort=trending" }],
});
const names = ["The Long Way Down", "A Door Left Open", "What the River Kept", "Salt and Smoke", "The Quiet Half of the City, or How Nobody Noticed the Bells Had Stopped Until the Morning After", "Second Breakfast"];
function eps(c: Card): Episode[] {
  const n = Math.max(c.aired ?? 0, c.episodes ?? 0);
  return Array.from({ length: n }, (_, i) => ({
    n: String(i + 1), title: c.id === 900001 ? undefined : names[(i + 1) % names.length], still: (i % 5 !== 4 && rows[i % 4][8] && A + rows[i % 4][8]) || undefined,
    synopsis: i % 3 ? "Two old friends meet on the last train and neither says what both already know." : undefined,
    airedAt: now() - (n - i) * 7 * D, minutes: c.minutes, aired: i < (c.aired ?? 0), filler: i % 17 === 15, recap: i % 40 === 12, ribbon: i < 15 ? ribbon(i + 1) : undefined,
  }));
}
function media(id: number): Media {
  const c = card(id);
  const done = Number(c.entry?.ep || 0);
  const r = empty ? undefined : resume().find((x) => x.card.id === id);
  return {
    ...c, banner: banner(id), studios: ["Bones"], source: "Manga", url: `https://anilist.co/anime/${id}`, trailer: id === 5114 ? "--IcmZkvL0Q" : undefined,
    synopsis: id === 900002 ? "" : "Two brothers search for a way to restore what they lost after an attempt to bring their mother back goes wrong. The search takes them further into their country’s history than anyone wanted them to look.\n\nWhat they find there belongs to everyone, and nobody has asked for it.",
    eps: eps(c), progress: [...Array.from({ length: done }, (_, i) => ({ ep: String(i + 1), pos: 1450, dur: 1450, done: true, at: now() - (done - i) * D, mode: "sub" as const })), ...(r?.kind === "paused" ? [{ ep: r.ep, pos: r.pos, dur: r.dur, done: false, at: r.at, mode: "sub" as const }] : [])],
    resume: r, similar: many(12, 3), next: c.status === "RELEASING" ? { ep: (c.aired ?? 0) + 1, at: now() + 2 * D } : undefined, has: id === 1535 ? { sub: ["1"], dub: [] } : undefined,
  };
}
const quotes: Quote[] = [["If we leave the lamp on, she’ll know we meant to come back.", 5114, 14, 751], ["I keep everything. You know that.", 5114, 14, 706], ["That you were late, not gone.", 113415, 5, 733], ["Then we’d better be quick.", 11061, 88, 402]].map(([line, id, ep, s]) => ({
  key: `${id}/${ep}/${s}`, id: +id, title: card(+id).title, cover: card(+id).coverSmall, color: card(+id).color, ep: String(ep), s: +s, line: String(line), before: "What did you say?", after: "It’s accurate.",
}));
let saved = quotes.slice(0, empty ? 0 : 2).map((q) => ({ ...q, savedAt: now() - D }));
/* ---------- downloads: one at a time, as the real queue does it ---------- */
const heard = new Set<ServerResponse>();
const say = (e: ServerEvent) => { for (const out of heard) out.write(`data: ${JSON.stringify(e)}\n\n`); };
const dl = (id: number, ep: string, state: Download["state"], o: Partial<Download> = {}): Download => ({
  key: `${id}-${ep}-${o.mode ?? "sub"}`, id, title: card(id).title, cover: card(id).coverSmall, ep, mode: "sub", quality: "1080", state, pct: state === "done" ? 100 : null, at: now(),
  ...(state === "done" && { bytes: Math.round(3.1e8 + ((Number(ep) * 7919) % 100) * 1.6e6), file: `/Users/me/Movies/Serifu/${card(id).title.main}/${ep}.mp4` }), ...o,
});
/** SERIFU_DOWNLOADS=24 puts that many finished episodes of every show in the list, "none" leaves it empty. */
const lots = Number(process.env.SERIFU_DOWNLOADS ?? 0);
let downloads: Download[] = empty || process.env.SERIFU_DOWNLOADS === "none" ? [] : lots ? cards.slice(0, 11).flatMap((c, k) => Array.from({ length: lots }, (_, i) => dl(c.id, String(i + 1), "done", { at: now() - k * D }))) : [
  ...["86", "87", "88", "89", "90", "91", "92"].map((ep) => dl(11061, ep, "done", { at: now() - 3 * D })), dl(11061, "85", "done", { at: now() - 5 * D, missing: true }),
  dl(900001, "3", "done", { at: now() - 6 * D }), dl(5114, "13", "done", { at: now() - D }), dl(5114, "13", "done", { at: now() - D, mode: "dub" }),
  dl(5114, "18", "failed", { error: "The server stopped sending.", at: now() - 600 }), dl(5114, "15", "queued"), dl(5114, "16", "queued"), dl(113415, "5", "queued"),
];
const put = (key: string, o: Partial<Download>) => { downloads = downloads.map((d) => (d.key === key ? { ...d, ...o } : d)); const d = downloads.find((x) => x.key === key); if (d) say({ type: "download", item: d }); };
let working: NodeJS.Timeout | undefined;
let looked = 0;
/** Every half second: the first in the queue is found, fills up in about 12 s and is done. Episode 7 fails the first time. */
function work() {
  const d = downloads.find((x) => x.state === "downloading" || x.state === "finding") ?? downloads.find((x) => x.state === "queued");
  if (!d) { clearInterval(working); working = undefined; return; }
  if (d.state === "queued") { looked = 0; put(d.key, { state: "finding" }); }
  else if (d.state === "finding") { if (++looked > 3) put(d.key, { state: "downloading", pct: null }); }
  else if ((d.pct ?? 0) >= 40 && d.ep === "7" && !d.error) put(d.key, { state: "failed", pct: null, speed: undefined, eta: undefined, error: "The server stopped sending.", at: now() });
  else if ((d.pct ?? 0) >= 96) put(d.key, { ...dl(d.id, d.ep, "done", { mode: d.mode, quality: d.quality }), speed: undefined, eta: undefined, error: undefined });
  else if ((d.pct ?? 0) >= 20 && (d.pct ?? 0) < 26 && !d.held) put(d.key, { pct: (d.pct ?? 0) + 6, held: true, speed: undefined, eta: undefined }); // as when a server asks for a pause
  else { const pct = (d.pct ?? 0) + 4.1; put(d.key, { held: undefined, pct, speed: `${(3.4 + (pct % 7) / 5).toFixed(1)} MB/s`, eta: pct > 60 ? `${Math.ceil((100 - pct) / 4)} s` : "2 min" }); }
}
const start = () => { working ??= setInterval(work, Number(process.env.SERIFU_PACE ?? 500)); };
function queue(id: number, eps: string[], mode: Download["mode"], quality: string) {
  for (const ep of eps) {
    const key = `${id}-${ep}-${mode}`;
    const old = downloads.find((d) => d.key === key);
    if (old && (["queued", "finding", "downloading"].includes(old.state) || (old.state === "done" && !old.missing))) continue;
    downloads = [...downloads.filter((d) => d.key !== key), dl(id, ep, "queued", { mode, quality })];
    say({ type: "download", item: downloads.at(-1)! });
  }
  start();
  return downloads;
}
let settings: Settings = {
  theme: "system", titleLang: "english", mode: "sub", quality: "auto", player: "app", autoNext: true, autoSkip: { op: false, ed: false, recap: false, filler: false }, hideSpoilers: true, episodeLabels: false, prefetch: true, speed: 1, nightAudio: false,
  subs: { shown: true, size: 1, color: "yellow", font: "fansub", lift: 6, delay: 0, signs: true }, downloadDir: "/Users/me/Movies/Serifu", downloadQuality: "best", aniCliPath: "", syncHistory: true,
};
const doctor = (): Doctor => ({ ready: !bare, checkedAt: now(), tools: [
  { id: "ani-cli", name: "ani-cli", found: !bare, version: "5.2.4", path: "/opt/homebrew/bin/ani-cli", need: "required", why: "Finds the video. Nothing plays without it.", install: "brew install ani-cli", managed: true },
  { id: "mpv", name: "mpv", found: true, version: "0.40.0", path: "/opt/homebrew/bin/mpv", need: "optional", why: "Plays episodes outside the browser." }, { id: "iina", name: "IINA", found: true, need: "optional", why: "Plays episodes outside the browser." },
  { id: "ffmpeg", name: "ffmpeg", found: true, bundled: true, need: "downloads", why: "Joins downloaded video and sound." },
] });
const film = process.env.SERIFU_FILM;
/** The film, a piece at a time as browsers ask for it. */
function sendFilm(req: IncomingMessage, out: ServerResponse) {
  const size = statSync(film!).size;
  const [, a, b] = /bytes=(\d+)-(\d*)/.exec(req.headers.range ?? "") ?? [, "0", ""];
  const from = Number(a), to = b ? Number(b) : size - 1;
  out.writeHead(req.headers.range ? 206 : 200, { "content-type": "video/mp4", "accept-ranges": "bytes", "content-length": to - from + 1, ...(req.headers.range && { "content-range": `bytes ${from}-${to}/${size}` }) });
  createReadStream(film!, { start: from, end: to }).pipe(out);
}
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
const merge = (a: any, b: any): any => { const o = { ...a }; for (const k in b) o[k] = b[k] && typeof b[k] === "object" ? merge(a[k], b[k]) : b[k]; return o; };

const bootOf = (): Boot => ({ version: "fixture", demo: false, settings, doctor: doctor(), home: home(), guest: guest ? { computer: "Living room Mac", name: "Kitchen phone" } : undefined });

/* ---------- phones that are let in ---------- */
const letIn: Phones = {
  on: process.env.SERIFU_PHONES !== "0", problem: process.env.SERIFU_PHONES === "problem" ? "Another program is using port 4650. Close it, or turn this off and on again." : undefined,
  ways: [{ kind: "home", url: "http://192.0.2.10:4650" }, { kind: "tailscale", url: "https://living-room.example.ts.net" }],
  phones: empty ? [] : [{ id: "a", name: "iPhone", added: now() - 9 * D, seen: now() - 40, here: true }, { id: "b", name: "Android phone", added: now() - 30 * D, seen: now() - 3 * D, here: false }],
};
/** Looks like a code, with its three corners. No camera can read it. */
const pattern = (n = 29) => Array.from({ length: n }, (_, y) => Array.from({ length: n }, (_, x) => {
  for (const [cx, cy] of [[3, 3], [n - 4, 3], [3, n - 4]]) { const r = Math.max(Math.abs(x - cx!), Math.abs(y - cy!)); if (r <= 4) return r === 4 || r === 2 ? "0" : "1"; }
  return (x * 7 + y * 13 + x * y * 3 + ((x ^ y) * 5)) % 11 < 5 ? "1" : "0";
}).join(""));
let turn = 0;
function door(method: string, p: string, body: any) {
  if (p === "/api/pair") {
    if (body?.code === "123456" || body?.secret === "good") return { next: "/" };
    throw { status: 400, code: "bad_request", message: "That code isn’t right.", hint: "Look at the computer once more. A new one may be showing." };
  }
  if (guest) throw { status: 403, code: "bad_request", message: "That is only for the computer itself." };
  if (process.env.SERIFU_PHONES === "gone") throw { status: 404, code: "not_found", message: "There is nothing here." };
  if (p === "/api/phones/code") {
    const mine = ++turn;
    const join = Number(process.env.SERIFU_JOIN ?? 12);
    // Somebody scans it after a while.
    if (join) setTimeout(() => { if (mine === turn) { letIn.phones.push({ id: `n${mine}`, name: "Pixel 9", added: now(), seen: now(), here: true }); say({ type: "phones", phones: letIn, joined: "Pixel 9" }); } }, join * 1000);
    return { url: `${letIn.ways[0]!.url}/pair#good`, code: "123456", qr: pattern(), until: now() + Number(process.env.SERIFU_UNTIL ?? 600) } satisfies PhoneCode;
  }
  const id = /^\/api\/phones\/(\w+)$/.exec(p)?.[1];
  if (id) letIn.phones = letIn.phones.filter((x) => x.id !== id);
  else if (method === "PUT") letIn.on = !!body.on;
  return letIn;
}

async function answer(method: string, url: URL, body: any): Promise<unknown> {
  const p = url.pathname;
  const q = url.searchParams;
  let m: RegExpExecArray | null;
  await wait(Number(process.env.SERIFU_DELAY ?? 25));
  if (p === "/api/home") return home();
  if (p === "/api/boot") return bootOf();
  if (p === "/api/pair" || p.startsWith("/api/phones")) return door(method, p, body);
  if (p === "/api/health") return { app: "serifu", version: "fixture" };
  if (p === "/api/settings") { if (method === "PUT") settings = merge(settings, body); return settings; }
  if (p === "/api/doctor" || p === "/api/ani-cli/install") return doctor();
  if (p === "/api/find") return find((q.get("q") ?? "").trim(), q.has("more"));
  if (p === "/api/search") {
    const page = Number(q.get("page") ?? 1);
    const s = (q.get("q") ?? "").toLowerCase();
    const items = s ? cards.filter((c) => c.title.main.toLowerCase().includes(s)).map((c) => card(c.id)) : many(30, (page - 1) * 30);
    return { items, page, more: !s && page < 8 } satisfies SearchResult;
  }
  if ((m = /^\/api\/media\/(\d+)\/chain$/.exec(p))) return cards.slice(0, 5).map((c, i) => ({ card: card(c.id), kind: (["main", "side", "main", "summary", "alternative"] as const)[i], current: c.id === Number(m![1]) })) satisfies ChainItem[];
  if ((m = /^\/api\/media\/(\d+)$/.exec(p))) { if (m[1] === "404") throw { status: 404, code: "not_found", message: "There is no show with that number." }; return media(Number(m[1])); }
  if (p === "/api/play" && film) {
    const c = card(body.id), ep = String(body.ep), n = Number(ep);
    const server = (name: string, label: string, ok: boolean, ms: number | null) => ({ name, label, kind: "mp4" as const, qualities: [1080], src: "/api/film", ok, ms });
    return {
      sid: "s", id: c.id, ep, mode: body.mode ?? settings.mode, title: c.title, epTitle: names[n % names.length], color: c.color, still: banner(c.id), servers: [server("a", "Server 1", true, 90), server("b", "Server 2", true, 240), server("c", "Server 3", false, 0)],
      resumeAt: 0, prev: n > 1 ? String(n - 1) : undefined, next: String(n + 1), nextInfo: { n: String(n + 1), title: names[(n + 1) % names.length], aired: true, still: banner(c.id) }, cues: "/api/cues", tookMs: 900, cached: false,
    } satisfies Session;
  }
  if (p === "/api/cues") { const said = quotes.map((x) => x.line); return { cues: Array.from({ length: 40 }, (_, i) => ({ s: 4 + i * 7, e: 8.5 + i * 7, t: said[i % said.length] })), signs: [{ s: 20, e: 30, t: "Lost property office", top: true }], source: "vtt" } satisfies CueTrack; }
  if (p === "/api/skips") return film ? [{ kind: "op", s: 40, e: 80 }, { kind: "ed", s: 260, e: 290 }] satisfies Skip[] : [];
  if (p === "/api/week") { const from = Number(q.get("from")); return Array.from({ length: 60 }, (_, i) => ({ card: card(cards[(i * 5) % cards.length].id), ep: i + 1, at: from + Math.floor(i / 60 * 7) * D + 9 * H + ((i * 37) % 170) * 300 })).sort((a, b) => a.at - b.at) satisfies Airing[]; }
  if (p === "/api/library") return { items: [...lib.keys()].map(card), history: empty ? [] : [...resume(), ...Array.from({ length: 20 }, (_, i) => res(5114, String(13 - (i % 13)), 1450, now() - (i + 2) * D, { kind: "next" }))] };
  if (p === "/api/library/import") return { added: 41, updated: 3 };
  if ((m = /^\/api\/library\/(\d+)$/.exec(p))) { const id = +m[1]; if (method === "DELETE") { lib.delete(id); return; } const e = { ep: "", updatedAt: now(), status: "planned" as const, ...lib.get(id), ...body }; lib.set(id, e); return e; }
  if (p === "/api/quotes" && empty) return [];
  if (p === "/api/quotes") return said(q.get("q") ?? "");
  if (p === "/api/saved") { if (method === "DELETE") saved = saved.filter((x) => x.key !== q.get("key")); return saved; }
  if (p === "/api/downloads") return method === "POST" ? queue(body.id, body.eps, body.mode ?? settings.mode, body.quality ?? settings.downloadQuality) : downloads;
  if (p === "/api/downloads/space") return { dir: settings.downloadDir, free: 310e9, used: downloads.reduce((n, d) => n + (d.missing ? 0 : d.bytes ?? 0), 0) } satisfies DownloadSpace;
  if ((m = /^\/api\/downloads\/([^/]+)(\/retry|\/reveal)?$/.exec(p))) {
    const key = decodeURIComponent(m[1]);
    const d = downloads.find((x) => x.key === key);
    if (!d) throw { status: 404, code: "not_found", message: "That download isn’t in the list any more." };
    if (m[2] === "/retry") { put(key, { state: "queued", pct: null, at: now() }); start(); }
    else if (method === "DELETE") {
      if (["queued", "finding", "downloading"].includes(d.state)) put(key, { state: "cancelled", pct: null, speed: undefined, eta: undefined });
      else { downloads = downloads.filter((x) => x !== d); say({ type: "download-gone", key }); }
      if (q.get("file")) console.log(`fixture: deleted ${d.file}`);
    }
    return;
  }
  return undefined;
}

/* ---------- search: the shape of the real answers, with the page's own small matcher behind it ---------- */
const best = <T,>(q: string, l: readonly T[], names: (x: T) => string[]) => l.flatMap((x) => { const m = match(q, names(x)); return m ? [{ x, m }] : []; }).sort((a, b) => a.m.cost - b.m.cost);
const said = (q: string) => best(q, quotes, (x) => [x.line]).map(({ x, m }) => ({ ...x, marks: m.marks }));
const topics: Found["kinds"] = [{ label: "Fantasy", query: "kind=fantasy", count: 3120 }, { label: "Romance, 2016", query: "kind=romance&from=2016&to=2016", count: 71 }, { label: "By MAPPA", query: "kind=studio:mappa&name=MAPPA", count: 63 }];
/** The covers these shows had when they were looked for before. */
const met = new Set<number>();
async function find(words: string, more: boolean): Promise<Found> {
  const n = /^(.*\D)\s+(\d+)$/.exec(words), q = n ? n[1]! : words;
  if (more) await new Promise((r) => setTimeout(r, 350));
  const shows = best(q, cards, (c) => [c.title.main, c.title.romaji, c.title.native]).slice(0, 12).map(({ x, m }) => {
    const c = card(x.id), known = more || lib.has(x.id) || met.has(x.id);
    if (more) met.add(x.id);
    return { card: known ? c : { ...c, cover: "", coverSmall: "" }, ep: n && Number(n[2]) <= (c.episodes ?? 0) ? n[2] : undefined, ...(m.at ? { also: { name: [c.title.main, c.title.romaji, c.title.native][m.at]!, marks: m.marks } } : { marks: m.marks }) };
  });
  const people: Found["people"] = !more ? [] : best(q, [{ id: 1, name: "Edward Elric", role: "character" as const, of: 5114 }, { id: 2, name: "Hayao Miyazaki", role: "person" as const, of: 0 }], (x) => [x.name])
    .map(({ x: { of, ...x }, m }) => { const c = of ? card(of) : undefined; return { ...x, marks: m.marks, ...(c ? { show: { id: c.id, title: c.title, cover: c.cover, color: c.color } } : { does: "Director", query: `person=${x.id}&name=${encodeURIComponent(x.name)}` }) }; });
  const f = { shows, kinds: best(q, topics, (x) => [x.label]).map((x) => x.x), people, episodes: [], lines: q.length > 2 ? said(q).slice(0, 6) : [] };
  return { ...f, order: (["shows", "people", "kinds", "lines"] as const).filter((k) => f[k].length), more: !more };
}

export function fixture(): Plugin {
  return {
    name: "serifu-fixture",
    // A guest's page has to know it before its first paint, so there the boot data is in the page, as the real server has it.
    transformIndexHtml: { order: "pre", handler: (html) => (guest ? html.replace(/(<script id="boot"[^>]*>)[^<]*/, (_, tag: string) => tag + JSON.stringify(bootOf()).replace(/</g, "\\u003c")) : html) },
    configureServer(server) {
      server.middlewares.use((req: IncomingMessage, out: ServerResponse, next: () => void) => {
        const url = new URL(req.url ?? "/", "http://x");
        if (url.pathname === "/pair") {
          out.writeHead(200, { "content-type": "text/html; charset=utf-8" });
          return void out.end(readFileSync(new URL("../public/pair.html", import.meta.url), "utf8").replace(">null</script>", `>${JSON.stringify({ computer: "Living room Mac", local: "" })}</script>`));
        }
        if (!url.pathname.startsWith("/api/")) return next();
        if (url.pathname === "/api/events") { out.writeHead(200, { "content-type": "text/event-stream" }); out.write(": hello\n\n"); heard.add(out); req.on("close", () => heard.delete(out)); if (downloads.some((d) => d.state === "queued")) start(); return; }
        if (url.pathname === "/api/film" && film) return sendFilm(req, out);
        let raw = "";
        req.on("data", (c) => { raw += c; });
        req.on("end", () => {
          let body: unknown;
          try { body = raw ? JSON.parse(raw) : undefined; } catch { /* a jpeg */ }
          answer(req.method ?? "GET", url, body).then(
            (v) => { if (v === undefined) { out.writeHead(204); out.end(); } else { out.writeHead(200, { "content-type": "application/json" }); out.end(JSON.stringify(v)); } },
            (e) => { out.writeHead(e.status ?? 500, { "content-type": "application/json" }); out.end(JSON.stringify({ error: { code: e.code ?? "unknown", message: e.message ?? String(e), hint: e.hint } })); },
          );
        });
      });
    },
  };
}
