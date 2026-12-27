import { createSignal, getOwner, onCleanup } from "solid-js";
import { api, asFailure, type DeepPartial } from "./api";
import { far } from "./app";
import type { Boot, Color, Doctor, ServerEvent, Settings, Title } from "./types";

/* ---------- boot ---------- */
function readBoot(): Boot | null {
  try { return JSON.parse(document.getElementById("boot")?.textContent || "null"); } catch { return null; }
}
/** What the server inlined in the page. null under `vite dev`. */
export const boot = readBoot();
export const [version, setVersion] = createSignal(boot?.version ?? "");
/** True when the server is showing its own openly licensed films and needs no ani-cli. */
export const [demo, setDemo] = createSignal(boot?.demo ?? false);

export const defaults: Settings = {
  theme: "system", titleLang: "english", mode: "sub", quality: "auto", player: "app",
  autoNext: true, autoSkip: { op: false, ed: false, recap: false, filler: false },
  hideSpoilers: true, episodeLabels: false, prefetch: true, speed: 1, nightAudio: false,
  subs: { shown: true, size: 1, color: "yellow", font: "fansub", lift: 6, delay: 0, signs: true },
  downloadDir: "", downloadQuality: "best", aniCliPath: "", keepAniCli: true, syncHistory: true,
};

/* ---------- settings ---------- */
const [settings, putLocal] = createSignal<Settings>({ ...defaults, ...boot?.settings });
export { settings };

function merge<T extends object>(a: T, b: DeepPartial<T>): T {
  const o = { ...a };
  for (const k in b) {
    const v = b[k];
    if (v === undefined) continue;
    (o as Record<string, unknown>)[k] = v !== null && typeof v === "object" ? merge(a[k as keyof T] as object, v as object) : v;
  }
  return o;
}

let pending: DeepPartial<Settings> = {};
let timer = 0;
/** Applies at once, then saves. Rapid changes (a slider) are sent together. */
export function setSettings(patch: DeepPartial<Settings>) {
  putLocal((s) => merge(s, patch));
  pending = merge(pending, patch);
  clearTimeout(timer);
  timer = window.setTimeout(flushSettings, 250);
  if (patch.theme) applyTheme();
}
export function flushSettings(): Promise<unknown> | undefined {
  clearTimeout(timer);
  if (!Object.keys(pending).length) return;
  const body = pending;
  pending = {};
  // The server leaves some pictures out while spoilers are hidden, so what is on screen is asked for again.
  return api.putSettings(body).then(() => { if (body.hideSpoilers !== undefined) emit({ type: "library" }); }).catch((e) => toast(`That setting wasn’t saved. ${asFailure(e).message}`));
}
addEventListener("pagehide", () => void flushSettings());
/** Takes settings that came from the server. */
export const adoptSettings = (s: Settings) => { putLocal({ ...defaults, ...s }); applyTheme(); };

/** The title in the language chosen in settings. */
/** The native title set down the side. A Latin tail after Japanese only says the name twice. */
export const sideName = (t: Title) => (/^[\x20-\x7e]*$/.test(t.native) ? t.native : t.native.replace(/\s+[\x20-\x7e]{4,}$/, ""));
export const nameOf = (t: Title) => (settings().titleLang === "romaji" && t.romaji) || t.main || t.romaji || t.native;

/* ---------- theme ---------- */
const light = matchMedia("(prefers-color-scheme: light)");
const [theme, setTheme] = createSignal<"dark" | "light">(document.documentElement.dataset.theme === "light" ? "light" : "dark");
/** The theme on screen now, after "system" is resolved. Canvas painters should depend on it. */
export { theme };
export function applyTheme() {
  const want = settings().theme;
  const next = want === "system" ? (light.matches ? "light" : "dark") : want;
  if (next === "light") document.documentElement.dataset.theme = "light";
  else delete document.documentElement.dataset.theme;
  try { localStorage.setItem("serifu.theme", want); } catch { /* private window */ }
  setTheme(next);
}
light.addEventListener("change", applyTheme);

/* ---------- room ---------- */
const root = document.documentElement;
/** Without a show: the same warm paper as in tokens.css. */
const rest: Color = { hue: 75, tint: 0.15 };
const [room, putRoom] = createSignal<Color>({ hue: Number(root.style.getPropertyValue("--hue") || rest.hue), tint: Number(root.style.getPropertyValue("--tint") || rest.tint) }, { equals: (a, b) => a.hue === b.hue && a.tint === b.tint });
/** The room's colour now. `hue` can leave 0-360 so that easing takes the short way round. */
export { room };
/** Eases the whole interface to a show's colour. Call with nothing for the resting colour. */
export function setRoom(color: Color = rest) {
  const from = room().hue;
  const turn = ((((color.hue - from) % 360) + 540) % 360) - 180;
  const hue = Math.round((from + turn) * 10) / 10;
  if (hue === from && color.tint === room().tint) return;
  root.style.setProperty("--hue", String(hue));
  root.style.setProperty("--tint", String(color.tint));
  putRoom({ hue, tint: color.tint });
}

/* ---------- toasts ---------- */
export interface ToastAction { label: string; run: () => void }
export interface Toast { id: number; text: string; action?: ToastAction }
const [toasts, putToasts] = createSignal<Toast[]>([]);
export { toasts };
let toastId = 0;
/** One line at the bottom of the window. With an action it stays 8 s, without 4 s. */
export function toast(text: string, action?: ToastAction): () => void {
  const id = ++toastId;
  putToasts((l) => [...l.filter((t) => t.text !== text).slice(-2), { id, text, action }]);
  const drop = () => dropToast(id);
  setTimeout(drop, action ? 8000 : 4000);
  return drop;
}
export const dropToast = (id: number) => putToasts((l) => l.filter((t) => t.id !== id));

/* ---------- server events ---------- */
type Of<K extends ServerEvent["type"]> = Extract<ServerEvent, { type: K }>;
const heard = new Map<string, Set<(e: never) => void>>();
/** Listens for one kind of server event. Stops by itself when the calling component goes. */
export function on<K extends ServerEvent["type"]>(type: K, fn: (e: Of<K>) => void): () => void {
  const set = heard.get(type) ?? heard.set(type, new Set()).get(type)!;
  set.add(fn);
  const off = () => { set.delete(fn); };
  if (getOwner()) onCleanup(off);
  return off;
}
export const emit = (e: ServerEvent) => heard.get(e.type)?.forEach((f) => (f as (e: ServerEvent) => void)(e));

const [connected, setConnected] = createSignal(true);
/** False once the Go server has stopped answering. */
export { connected };
const [online, setOnline] = createSignal(navigator.onLine);
/** False when this computer has no network. The server itself is local and still works. */
export { online };
addEventListener("online", () => setOnline(true));
addEventListener("offline", () => setOnline(false));

let source: EventSource | undefined;
let wait = 0;
let retry = 0;
/** Events went by unheard. */
let missed = false;
const then = (f: () => void, ms: number) => { clearTimeout(retry); retry = window.setTimeout(f, ms); };
export function connect() {
  source?.close();
  const es = (source = new EventSource("/api/events"));
  es.onopen = () => {
    clearTimeout(retry);
    wait = 0;
    setConnected(true);
    if (missed) emit({ type: "library" });
    missed = false;
  };
  es.onmessage = (m) => { try { emit(JSON.parse(m.data)); } catch (e) { console.error("Bad server event", e); } };
  const lost = () => {
    es.close();
    missed = true;
    // One missed connection is a restart, two in a row is gone.
    if (!far.patient?.() && wait) setConnected(false);
    wait = Math.min((wait || 500) * 2, 8000);
    then(connect, wait);
  };
  es.onerror = lost;
  // A computer that sleeps doesn't even refuse.
  then(lost, 8000);
}
/** Starts over with a new connection, without having called the old one lost. */
export function renew() { wait = 0; missed = true; setConnected(true); connect(); }

/* ---------- tools on this machine ---------- */
const [doctor, setDoctor] = createSignal<Doctor | undefined>(boot?.doctor);
export { doctor, setDoctor };
on("doctor", (e) => setDoctor(e.doctor));

const [askAniCli, setAskAniCli] = createSignal(false);
/** The "Get ani-cli" panel. The player can open it with `needAniCli()`. */
export { askAniCli, setAskAniCli };
/** True (and opens the panel) when ani-cli is missing, so callers can stop there. */
export function needAniCli(): boolean {
  if (demo() || doctor()?.ready !== false) return false;
  setAskAniCli(true);
  return true;
}
