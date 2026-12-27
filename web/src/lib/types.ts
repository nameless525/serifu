/**
 * The contract between the Go server and the Solid front end.
 * JSON field names are exactly these. `?` means the key may be absent.
 * Media time is in seconds (float). Instants are unix seconds (int).
 * Episode numbers are strings, as in ani-cli ("1", "12.5").
 */

export type Mode = "sub" | "dub";
export type ListStatus = "watching" | "planned" | "completed" | "paused" | "dropped";

export interface Title { main: string; romaji: string; native: string }
/** OKLCH hue (0-360) and tint (0 grey cover, 1 saturated). Drives --hue and --tint. */
export interface Color { hue: number; tint: number }

export interface Entry {
  status: ListStatus;
  /** Last finished episode, "" if none. */
  ep: string;
  /** First episode after `ep` that has aired, if any. */
  nextEp?: string;
  score?: number;
  updatedAt: number;
}

export interface Card {
  id: number; // AniList id
  malId?: number;
  title: Title;
  cover: string;      // 460px wide
  coverSmall: string; // 230px wide
  color: Color;
  format?: "TV" | "TV_SHORT" | "MOVIE" | "SPECIAL" | "OVA" | "ONA" | "MUSIC";
  status?: "FINISHED" | "RELEASING" | "NOT_YET_RELEASED" | "CANCELLED" | "HIATUS";
  episodes?: number;  // planned total
  aired?: number;     // out so far
  season?: "WINTER" | "SPRING" | "SUMMER" | "FALL";
  year?: number;
  score?: number;     // 0-100
  minutes?: number;   // per episode
  genres: string[];
  next?: { ep: number; at: number };
  entry?: Entry;
}

/** 480 characters '0'-'9': how much is said in each 1/480th of the episode. */
export interface RibbonData { bars: string; op?: [number, number]; ed?: [number, number]; len: number }

export interface Resume {
  card: Card;
  /** "paused": mid-episode. "next": last one finished, this one is unwatched. */
  kind: "paused" | "next";
  ep: string;
  epTitle?: string;
  pos: number;
  dur: number; // 0 if unknown
  at: number;  // when it was last watched
  mode: Mode;
  /** The last line spoken before the pause. */
  line?: string;
  /** Captured frame, else episode still, else banner, else cover. */
  still: string;
  stillKind: "frame" | "episode" | "banner" | "cover";
  ribbon?: RibbonData;
  nextEp?: string;
}

export interface Airing { card: Card; ep: number; at: number }
export interface Shelf { id: "season" | "trending" | "top" | "upcoming"; title: string; items: Card[]; query: string }

/** GET /api/home. Also inlined in the page, see Boot. */
export interface Home { resume: Resume[]; today: Airing[]; shelves: Shelf[]; at: number }

export interface Episode {
  n: string;
  title?: string;
  synopsis?: string;
  still?: string;
  airedAt?: number;
  minutes?: number;
  aired: boolean;
  filler?: boolean;
  recap?: boolean;
  /** Present once its subtitles have been read. */
  ribbon?: RibbonData;
}
export interface Progress { ep: string; pos: number; dur: number; done: boolean; at: number; mode: Mode }

/** GET /api/media/{id} */
export interface Media extends Card {
  banner?: string;
  synopsis: string; // plain text, paragraphs split by \n\n
  studios: string[];
  source?: string;
  url: string; // AniList page
  trailer?: string; // YouTube id
  eps: Episode[];
  progress: Progress[];
  resume?: Resume;
  /** What ani-cli has listed so far. Absent until it has been asked. */
  has?: { sub?: string[]; dub?: string[] };
  similar: Card[];
}

/** GET /api/media/{id}/chain: the franchise in the order to watch it. */
export interface ChainItem {
  card: Card;
  kind: "main" | "side" | "summary" | "alternative";
  current: boolean;
}

/** POST /api/play. Slow when cold (ani-cli takes 2-10 s), instant when prefetched. */
export interface PlayRequest { id: number; ep: string; mode: Mode; fresh?: boolean }
export interface Server {
  name: string;
  /** Short human label, "Server 1". */
  label: string;
  kind: "hls" | "mp4";
  /** Heights, best first. Empty when unknown. */
  qualities: number[];
  /** Same-origin URL of a master playlist holding every quality plus the audio track, or a file. */
  src: string;
  /** True for a finished download on this computer. It is then the only server, and ani-cli was not asked. */
  local?: boolean;
  /** Measured time to first segment. null when not probed yet. */
  ms: number | null;
  ok: boolean;
}
export interface Session {
  sid: string;
  id: number;
  ep: string;
  mode: Mode;
  title: Title;
  epTitle?: string;
  color: Color;
  still?: string;
  servers: Server[]; // fastest healthy first
  resumeAt: number;
  prev?: string;
  next?: string;
  /** Title/still/filler info for `next`, for the end card. */
  nextInfo?: Episode;
  /** GET this for a CueTrack. Absent when the source has no text subtitles. */
  cues?: string;
  tookMs: number;
  cached: boolean;
}

export interface Cue {
  s: number;
  e: number;
  t: string;     // plain text, \n between lines
  top?: boolean; // place at the top of the picture
  i?: boolean;   // italic
}
export interface CueTrack {
  cues: Cue[];  // spoken lines, sorted by s
  signs: Cue[]; // on-screen text and lyrics, sorted by s
  source: "vtt" | "ass" | "srt";
}
/** GET /api/skips?id=&ep=&len= */
export interface Skip { kind: "op" | "ed" | "recap"; s: number; e: number }

/** POST /api/progress. Sent every 10 s, on pause, and by sendBeacon on leave. */
export interface ProgressReport { id: number; ep: string; pos: number; dur: number; mode: Mode; line?: string }

/** GET /api/quotes?q=&limit=: lines from everything watched so far. */
export interface Quote {
  key: string; // `${id}/${ep}/${s}`
  id: number;
  title: Title;
  cover: string;
  color: Color;
  ep: string;
  s: number;
  line: string;
  before?: string;
  after?: string;
  savedAt?: number;
  /** Which parts of the line were asked for. Only in search results. */
  marks?: Mark[];
}

export interface SearchResult { items: Card[]; page: number; more: boolean }

/** From and to, as string indices. */
export type Mark = [from: number, to: number];

/** GET /api/find?q=&more=: whatever the words can mean. SPEC, section 16. */
export interface Found {
  /** The groups that have something, the one with the best hit first. */
  order: ("shows" | "kinds" | "people" | "episodes" | "lines")[];
  shows: FoundShow[];
  kinds: FoundKind[];
  people: FoundPerson[];
  episodes: FoundEpisode[];
  lines: Quote[];
  /** AniList could add something: ask again with more=1. In an answer to that, it had no time or couldn’t be reached. */
  more: boolean;
}
export interface FoundShow {
  /** With an empty cover when only the catalogue knows the show. more=1 brings the rest. */
  card: Card;
  marks?: Mark[]; // in the title as it is shown
  /** The name it was found by, when that is not the one shown, and the marks in it. */
  also?: { name: string; marks: Mark[] };
  /** The episode that was asked for, if the show has it. */
  ep?: string;
}
/** "Romance, 2016" or "By MAPPA". `query` goes after /browse?. */
export interface FoundKind { label: string; query: string; count: number }
/** A character, who leads to a show, or somebody who made some: `query` goes after /browse?. */
export interface FoundPerson { id: number; name: string; marks: Mark[]; role: "character" | "person"; show?: { id: number; title: Title; cover: string; color: Color }; does?: string; query?: string }
export interface FoundEpisode { id: number; title: Title; cover: string; color: Color; ep: string; name: string; marks: Mark[] }

export interface Download {
  key: string;
  id: number;
  title: Title;
  cover: string;
  ep: string;
  mode: Mode;
  quality: string;
  state: "queued" | "finding" | "downloading" | "done" | "failed" | "cancelled";
  pct: number | null; // 0 to 100, null while unknown
  speed?: string;
  eta?: string;
  /** The server sends nothing right now. It waits a moment and goes on by itself. */
  held?: boolean;
  file?: string;
  /** Set on a finished one whose file has since been moved or deleted. */
  missing?: boolean;
  bytes?: number;
  error?: string;
  at: number;
}
/** GET /api/downloads/space */
export interface DownloadSpace { dir: string; free: number; used: number }

export interface Tool {
  id: "ani-cli" | "mpv" | "iina" | "vlc" | "syncplay" | "ffmpeg" | "curl-impersonate";
  name: string;
  found: boolean;
  path?: string;
  version?: string;
  need: "required" | "downloads" | "optional";
  why: string;
  /** A command the user can copy. */
  install?: string;
  /** True for ani-cli when Serifu can fetch or update its own copy (POST /api/ani-cli/install). */
  managed?: boolean;
  /** It came with Serifu, so there is nothing to install. */
  bundled?: boolean;
}
export interface Doctor { ready: boolean; tools: Tool[]; checkedAt: number }

export type PlayerId = "app" | "mpv" | "iina" | "vlc" | "syncplay";
export interface Settings {
  theme: "system" | "dark" | "light";
  titleLang: "english" | "romaji";
  mode: Mode;
  quality: "auto" | "best" | "1080" | "720" | "480" | "worst";
  player: PlayerId;
  autoNext: boolean;
  autoSkip: { op: boolean; ed: boolean; recap: boolean; filler: boolean };
  /** On by default. Covers titles, stills, descriptions and lines not reached yet. */
  hideSpoilers: boolean;
  /** Filler and recap marks. Off by default: they give away what an episode is. */
  episodeLabels: boolean;
  prefetch: boolean;
  speed: number;
  nightAudio: boolean;
  subs: {
    shown: boolean;
    size: number;  // 0.7-1.6
    color: "yellow" | "white";
    font: "fansub" | "interface";
    lift: number;  // 0-30, percent from the bottom
    delay: number; // seconds
    signs: boolean;
  };
  downloadDir: string;
  /** What a download takes when it isn't told. */
  downloadQuality: "best" | "1080" | "720" | "480";
  aniCliPath: string; // "" = find it
  keepAniCli?: boolean; // Serifu keeps its own copy of ani-cli up to date, once a day at most; missing = true
  syncHistory: boolean; // share ani-cli's own history file
}

/** Inlined as <script id="boot" type="application/json"> so the first paint needs no request. */
export interface Boot {
  version: string; app?: "android" | "ios"; demo: boolean; settings: Settings; doctor: Doctor; home?: Home;
  /**
   * Only in a window of ours that can't do these itself (Linux). POST /api/pictures?name=Show%205.png with the
   * bytes of a PNG saves it in Pictures/Serifu and answers { file }. With `folder`, POST /api/folder { dir }
   * asks for a folder and answers { dir }, "" when nobody chose one.
   */
  window?: { folder: boolean };
  /** Only for a page that came through the door for phones (spec, section 18): the computer it belongs to, and what that calls this phone. */
  guest?: { computer: string; name: string };
}

/** GET /api/phones: who else may use this Serifu (spec, section 18). Only for this computer's own page. */
export interface Phones {
  on: boolean;
  /** How a phone can reach this computer, best first. Empty without a network. */
  ways: PhoneWay[];
  phones: Phone[];
  /** Why it is not open although it is on, written for the person. */
  problem?: string;
}
export interface PhoneWay {
  kind: "home" | "tailscale";
  /** What to type into a phone's browser, "http://192.168.1.5:4650". */
  url: string;
}
export interface Phone { id: string; name: string; added: number; seen: number; /** A page of it is open now. */ here: boolean }
/** POST /api/phones/code. `qr` has a row of the code per string, "1" is dark; the quiet zone is not in it. */
export interface PhoneCode { url: string; code: string; qr: string[]; until: number }

/** GET /api/events (SSE, one JSON object per `data:` line). */
export type ServerEvent =
  | { type: "download"; item: Download }
  | { type: "download-gone"; key: string }
  | { type: "library" } // entries or progress changed elsewhere, refetch what is on screen
  | { type: "home"; home: Home } // fresher data than the page was given
  | { type: "resolve"; id: number; ep: string; mode: Mode; state: "running" | "ready" | "failed"; ms?: number }
  | { type: "has"; id: number; mode: Mode; eps: string[] }
  | { type: "external"; id: number; ep: string; player: PlayerId; state: "playing" | "paused" | "closed"; pos: number; dur: number }
  | { type: "doctor"; doctor: Doctor }
  | { type: "phones"; phones: Phones; joined?: string }; // only to this computer's own pages

/** Every non-2xx body. `message` is written for the person watching, `hint` says what to do next. */
export interface ApiError {
  error: {
    code: "no_ani_cli" | "no_match" | "no_sources" | "not_out" | "blocked" | "offline" | "timeout" | "expired" | "no_player" | "not_found" | "bad_request" | "unknown";
    message: string;
    hint?: string;
  };
}
