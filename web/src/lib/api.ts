import { far, inApp } from "./app";
import { guest } from "./platform";
import type {
  Airing, ApiError, Boot, ChainItem, Card, CueTrack, Doctor, Download, DownloadSpace, Entry, Found, Home, ListStatus, Media, Mode,
  PlayerId, PlayRequest, ProgressReport, Quote, Resume, SearchResult, Session, Settings, Skip,
} from "./types";

export type ApiCode = ApiError["error"]["code"];

/** Every failed request. `message` can be shown as it is; `hint` says what to do next. */
export class ApiFailure extends Error {
  code: ApiCode;
  hint?: string;
  status: number;
  constructor(code: ApiCode, message: string, hint?: string, status = 0) {
    super(message);
    this.name = "ApiFailure";
    this.code = code;
    this.hint = hint;
    this.status = status;
  }
}

/** Turns anything thrown into an ApiFailure. Aborts are passed on: check `isAbort` first. */
export function asFailure(e: unknown): ApiFailure {
  if (e instanceof ApiFailure) return e;
  return new ApiFailure("unknown", "Something went wrong.", e instanceof Error ? e.message : undefined);
}
export const isAbort = (e: unknown) => e instanceof DOMException && e.name === "AbortError";

export type DeepPartial<T> = { [K in keyof T]?: T[K] extends object ? DeepPartial<T[K]> : T[K] };
export type SearchParams = {
  q?: string; kind?: string[]; person?: string; from?: string; to?: string; genre?: string[]; year?: string; season?: string; format?: string; status?: string; sort?: string; page?: number;
};

const CHECK = inApp ? "It is being started again. Try once more in a moment." : `Check that it is still open${guest ? " on your computer" : ""}.`;
async function request<T>(path: string, init?: RequestInit, read: (text: string) => unknown = JSON.parse): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, init);
  } catch (e) {
    if (isAbort(e)) throw e;
    throw new ApiFailure("offline", "Serifu isn’t answering.", CHECK);
  }
  if (!res.ok) {
    far.refused?.(res.status);
    let body: ApiError | undefined;
    try { body = await res.json(); } catch { /* not ours */ }
    // Vite's proxy answers 500/502 with no body when the server is down.
    if (!body?.error && res.status >= 500) throw new ApiFailure("offline", "Serifu isn’t answering.", CHECK, res.status);
    throw new ApiFailure(body?.error?.code ?? "unknown", body?.error?.message ?? `The request failed (${res.status}).`, body?.error?.hint, res.status);
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? read(text) : undefined) as T;
}

export const get = <T,>(path: string, signal?: AbortSignal) => request<T>(path, { signal });
export const send = <T = void,>(method: string, path: string, body?: unknown, signal?: AbortSignal) =>
  request<T>(path, { method, signal, headers: body === undefined ? undefined : { "content-type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });

function qs(o: Record<string, string | number | string[] | undefined>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(o)) {
    if (Array.isArray(v)) for (const x of v) p.append(k, x);
    else if (v !== undefined && v !== "") p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}
const enc = encodeURIComponent;

export const api = {
  // browsing
  home: (signal?: AbortSignal) => get<Home>("/api/home", signal),
  search: (p: SearchParams, signal?: AbortSignal) => get<SearchResult>("/api/search" + qs(p), signal),
  /** Whatever the words can mean. `more` asks AniList as well. */
  find: (q: string, more?: boolean, signal?: AbortSignal) => get<Found>("/api/find" + qs({ q, more: more ? 1 : undefined }), signal),
  media: (id: number, signal?: AbortSignal) => get<Media>(`/api/media/${id}`, signal),
  chain: (id: number, signal?: AbortSignal) => get<ChainItem[]>(`/api/media/${id}/chain`, signal),
  week: (from: number, signal?: AbortSignal) => get<Airing[]>("/api/week" + qs({ from }), signal),

  // playing
  play: (req: PlayRequest, signal?: AbortSignal) => send<Session>("POST", "/api/play", req, signal),
  /** Asks for links ahead of time. Never throws: a prefetch that fails costs nothing. */
  prefetch: (req: PlayRequest) => send("POST", "/api/prefetch", req).catch(() => {}),
  /** `url` is `session.cues`. */
  cues: (url: string, signal?: AbortSignal) => get<CueTrack>(url, signal),
  skips: (id: number, ep: string, len: number, signal?: AbortSignal) => get<Skip[]>("/api/skips" + qs({ id, ep, len: Math.round(len) }), signal),
  progress: (r: ProgressReport) => send("POST", "/api/progress", r),
  /** The same report while the page is going away. Returns false if the browser refused it. */
  beacon: (r: ProgressReport) => navigator.sendBeacon("/api/progress", JSON.stringify(r)),
  still: (id: number, ep: string, jpeg: Blob) => request<void>(`/api/still/${id}/${enc(ep)}`, { method: "PUT", headers: { "content-type": "image/jpeg" }, body: jpeg }),
  external: (r: { id: number; ep: string; mode: Mode; player: PlayerId; pos: number }) => send("POST", "/api/external", r),

  // list and history
  mark: (id: number, ep: string, done: boolean) => send("POST", "/api/mark", { id, ep, done }),
  markUpTo: (id: number, upTo: string) => send("POST", "/api/mark", { id, upTo }),
  library: (signal?: AbortSignal) => get<{ items: Card[]; history: Resume[] }>("/api/library", signal),
  setEntry: (id: number, e: { status?: ListStatus; score?: number }) => send<Entry>("PUT", `/api/library/${id}`, e),
  removeEntry: (id: number) => send("DELETE", `/api/library/${id}`),
  importList: (user: string) => send<{ added: number; updated: number }>("POST", "/api/library/import", { user }),

  // lines
  quotes: (q: string, limit = 20, signal?: AbortSignal) => get<Quote[]>("/api/quotes" + qs({ q, limit }), signal),
  saved: (signal?: AbortSignal) => get<Quote[]>("/api/saved", signal),
  save: (line: { id: number; ep: string; s: number }) => send<Quote>("POST", "/api/saved", line),
  unsave: (key: string) => send("DELETE", "/api/saved" + qs({ key })),

  // downloads
  downloads: (signal?: AbortSignal) => get<Download[]>("/api/downloads", signal),
  download: (r: { id: number; eps: string[]; mode: Mode; quality?: string }) => send<Download[]>("POST", "/api/downloads", r),
  /** `file` deletes the finished file too, for good. */
  removeDownload: (key: string, file = false) => send("DELETE", `/api/downloads/${enc(key)}${file ? "?file=1" : ""}`),
  downloadSpace: (signal?: AbortSignal) => get<DownloadSpace>("/api/downloads/space", signal),
  /** Both only in our window on Linux, see Boot.window. */
  askFolder: (dir: string) => send<{ dir: string }>("POST", "/api/folder", { dir }),
  savePicture: (name: string, png: Blob) => request<{ file: string }>(`/api/pictures?name=${enc(name)}`, { method: "POST", headers: { "content-type": "image/png" }, body: png }),
  openDownloads: () => send("POST", "/api/downloads-folder/open"),
  /** Of everything inside. Only phones have it: elsewhere it is a file beside the app. */
  licences: () => request<string>("/licences.txt", undefined, (t) => t),
  retryDownload: (key: string) => send("POST", `/api/downloads/${enc(key)}/retry`),
  revealDownload: (key: string) => send("POST", `/api/downloads/${enc(key)}/reveal`),

  // the app itself
  /** Only for pages that came from Vite, where nothing is inlined. */
  boot: () => get<Boot>("/api/boot"),
  settings: (signal?: AbortSignal) => get<Settings>("/api/settings", signal),
  putSettings: (p: DeepPartial<Settings>) => send<Settings>("PUT", "/api/settings", p),
  doctor: (signal?: AbortSignal) => get<Doctor>("/api/doctor", signal),
  installAniCli: () => send<Doctor | undefined>("POST", "/api/ani-cli/install"),
  health: (signal?: AbortSignal) => get<{ app: string; version: string }>("/api/health", signal),
};
