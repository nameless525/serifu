/**
 * Everything the player knows and can do. Signals hold what changes rarely; anything
 * that moves with the picture listens to `clock` and writes to the page itself.
 */
import { batch, createEffect, createMemo, createSignal, on, onCleanup, untrack } from "solid-js";
import { inApp, kit } from "../lib/app";
import { desk, guest, phone, REVEAL } from "../lib/platform";
import { api, asFailure, isAbort, type ApiFailure, ApiFailure as Failure } from "../lib/api";
import { activeAt, clock as clockText, indexCues, lastStarted, nextLine, prevLine, speakingAt, turnAfter, turnsOf } from "../lib/cues";
import { homeQ, libraryChanged, mediaQ, usualMode } from "../lib/data";
import { again as tryAgain, download as queueUp, downloadOf, isGoing, isHere, progressText, reveal } from "../lib/downloads";
import { parseQueue, restOfQueue, watchPath } from "../lib/queue";
import { leftOff, takeFrame } from "../lib/leftoff";
import { makeReady } from "../lib/ready";
import { navigate } from "../lib/router";
import { furthest, linesReached, resumePicture, resumeTitle, shows, stageOf, visible, type Stage } from "../lib/spoilers";
import { connected, doctor, dropToast, nameOf, on as onServer, setRoom, setSettings, settings, toasts } from "../lib/state";
import type { Cue, CueTrack, Episode, Media, Mode, PlayerId, ProgressReport, RibbonData, Server, Session, Skip } from "../lib/types";
import { LOUDEST, Sound, webkit } from "./audio";
import { stillOf } from "./capture";
import { createClock } from "./clock";
import { Engine, loadHls, type FailWhy, type Quality } from "./engine";
import { Awake, mediaPosition, mediaSession, nativeLines } from "./platform";
import { countdownFor, endCardAt, episodeAfter, episodeName, nextServer, ranInto, rateText, SKIP_WORD, skipAt } from "./rules";

export interface PlayerProps { id: number; ep: string; mode?: Mode; t?: number; queue?: string }
/**
 * asking: ani-cli is looking. opening: a server was found, no picture yet.
 * away: playing in another player on this computer.
 */
export type Phase = "asking" | "opening" | "ready" | "error" | "away";
export interface Note { text: string; action?: { label: string; run: () => void } }
export interface NextUp { id: number; ep: string; mode: Mode; at?: number; queued: boolean; show?: string; title?: string; /** Its own picture, if that may be seen. */ still?: string; /** A picture of the show. */ art?: string; path: string }
export interface Away { player: PlayerId; name: string; state: "starting" | "playing" | "paused" | "closed"; pos: number; dur: number }
/** What is known before ani-cli answers. */
export interface Early { still?: string; /** The still is the very picture the video starts on. */ exact?: boolean; line?: string; ribbon?: RibbonData; pos: number; len: number }

const VOL = "serifu.volume";
/** The narrowest picture worth keeping as the paused frame. */
const CLEAR = 640;
const same = (a: Cue[], b: Cue[]) => a.length === b.length && a.every((x, i) => x === b[i]);

/** The furthest point played in each episode since the app was opened. The server only knows where one was left. */
const played = new Map<string, { t: number }>();

export type Player = ReturnType<typeof createPlayer>;

export function createPlayer(props: PlayerProps) {
  void loadHls().catch(() => {});

  /* ---------- the element, one for as long as the page is open ---------- */
  const video = kit.video ?? document.createElement("video");
  video.muted = false;
  video.playsInline = true;
  video.preload = "auto";
  video.disableRemotePlayback = false;
  video.tabIndex = -1;
  const held = document.createElement("canvas");
  const clock = createClock(video, (t) => untrack(() => due(t)));
  const sound = new Sound(video);
  const awake = new Awake();

  /* ---------- state ---------- */
  const [phase, setPhase] = createSignal<Phase>("asking");
  const [failure, setFailure] = createSignal<ApiFailure>();
  const [session, setSession] = createSignal<Session>();
  const [mode, setMode] = createSignal<Mode>("sub");
  const [swapping, setSwapping] = createSignal<Mode>();
  const [waited, setWaited] = createSignal(0);
  const [server, setServer] = createSignal<Server>();
  const [heights, setHeights] = createSignal<number[]>([]);
  const [height, setHeight] = createSignal(0);
  const [quality, putQuality] = createSignal<Quality>(settings().quality);
  const [track, setTrack] = createSignal<CueTrack>();
  const [skips, setSkips] = createSignal<Skip[]>([]);
  const [len, setLen] = createSignal(0);
  const [playing, setPlaying] = createSignal(false);
  const [stalled, setStalled] = createSignal(false);
  const [blocked, setBlocked] = createSignal(false);
  const [holding, setHolding] = createSignal(false);
  /** True once this episode has had a picture. Until then its still is shown. */
  const [shown, setShown] = createSignal(false);
  const [buffered, setBuffered] = createSignal<readonly [number, number]>([0, 0], { equals: (a, b) => a[0] === b[0] && a[1] === b[1] });
  const [started, setStarted] = createSignal(-1);
  const [speaking, setSpeaking] = createSignal(-1);
  const [lines, setLines] = createSignal<Cue[]>([], { equals: same });
  const [signs, setSigns] = createSignal<Cue[]>([], { equals: same });
  const [skip, setSkip] = createSignal<Skip>();
  const [card, setCard] = createSignal(false);
  const [sleep, setSleep] = createSignal(false);
  const [note, setNote] = createSignal<Note>();
  const [away, setAway] = createSignal<Away>();
  const [volume, putVolume] = createSignal(clampVol(Number(localStorage.getItem(VOL) ?? 1)));
  const [muted, setMuted] = createSignal(false);

  const media = mediaQ.use(() => props.id || undefined);
  const ix = createMemo(() => indexCues(track()?.cues ?? []));
  const turns = createMemo(() => turnsOf(track()?.cues ?? [], track()?.signs ?? []));
  const signIx = createMemo(() => indexCues(track()?.signs ?? []));
  const queue = createMemo(() => restOfQueue(parseQueue(props.queue), props.id, props.ep));
  const episode = createMemo(() => media.data()?.eps.find((e) => e.n === props.ep));
  const current = createMemo(() => { const s = session(); return s && s.id === props.id && s.ep === props.ep ? s : undefined; });

  const homeCard = () => homeQ.peek()?.resume.find((r) => r.card.id === props.id);
  const names = createMemo(() => current()?.title ?? media.data()?.title ?? homeCard()?.card.title);
  const title = createMemo(() => { const t = names(); return t ? nameOf(t) : ""; });
  const film = createMemo(() => { const m = media.data() ?? homeCard()?.card; return m?.format === "MOVIE" && (m.episodes ?? 1) === 1; });
  /* What may be shown of an episode is decided in lib/spoilers.ts. */
  const hiding = () => settings().hideSpoilers;
  const progressOf = (m: Media | undefined, ep: string) => m?.progress.find((x) => x.ep === ep);
  const stored = createMemo(() => progressOf(media.data(), props.ep));
  const stage = createMemo<Stage>(() => { const s = stageOf(stored()); return s === "new" && (shown() || ["playing", "paused"].includes(away()?.state ?? "")) ? "started" : s; });
  const everything = createMemo(() => shows("text", stage(), hiding()));
  /** Where this episode has been played to since the app was opened. A plain number: it moves with the picture. */
  let mark = { t: 0 };
  const reached = () => furthest(Math.max(stored()?.pos ?? 0, away()?.pos ?? 0), mark.t, everything());
  /** How many lines may be read, from the first. `started` moves with every new line, and that is when this can change. */
  const known = createMemo(() => { started(); return linesReached(ix(), reached() - settings().subs.delay); });

  const epTitle = createMemo(() => {
    const h = homeCard();
    if (!shows("title", stage(), hiding())) return;
    return current()?.epTitle ?? episode()?.title ?? (h?.ep === props.ep ? resumeTitle(h, hiding()) : undefined);
  });
  /** The episode's own picture, once it may be seen. */
  const ownStill = () => (shows("picture", stage(), hiding()) ? episode()?.still || current()?.still : undefined);
  const early = createMemo<Early>(() => {
    const m = media.data();
    const known = [m?.resume, homeCard()].find((r) => r?.ep === props.ep);
    const p = stored();
    const pic = known && resumePicture(known, hiding());
    const ribbon = episode()?.ribbon ?? known?.ribbon;
    const at = p && !p.done ? p.pos : known?.kind === "paused" ? known.pos : 0;
    return {
      exact: known?.stillKind === "frame",
      still: (pic && !pic.cover && pic.src) || ownStill() || m?.banner || pic?.src || m?.cover || homeCard()?.card.cover,
      line: known?.kind === "paused" ? known.line : undefined,
      ribbon,
      pos: props.t ?? at,
      len: p?.dur || known?.dur || ribbon?.len || 0,
    };
  });

  /** Set halfway through: only then is it worth asking about another show in the queue. */
  const [soon, setSoon] = createSignal(false);
  const queued = mediaQ.use(() => { const q = queue()[0]; return soon() && q && q.id !== props.id ? q.id : undefined; });
  const comingUp = (m: Media | undefined, e: Episode | undefined) => {
    const v = visible(e, e ? stageOf(progressOf(m, e.n)) : "new", hiding());
    return { title: v.title, still: v.still, art: m?.banner ?? m?.cover };
  };
  const nextUp = createMemo<NextUp | undefined>(() => {
    const [q, ...rest] = queue();
    if (q) {
      const m = q.id === props.id ? media.data() : queued.data() ?? mediaQ.peek(q.id);
      const e = m?.eps.find((x) => x.n === q.ep);
      const to = { ...q, queued: true, show: m && q.id !== props.id ? nameOf(m.title) : undefined, ...comingUp(m, e) };
      return { ...to, path: watchPath({ ...q, queue: rest }) };
    }
    const s = current();
    const ep = episodeAfter(media.data()?.eps, props.ep, s?.next, settings().autoSkip.filler);
    if (!ep) return;
    const e = s?.nextInfo?.n === ep ? s.nextInfo : media.data()?.eps.find((x) => x.n === ep);
    return { id: props.id, ep, mode: mode(), queued: false, ...comingUp(media.data(), e), path: watchPath({ id: props.id, ep, mode: mode() }) };
  });
  /** Before ani-cli answers, the show's own list says what came before. */
  const prevEp = () => { const s = current(); if (s) return s.prev; const l = media.data()?.eps; const i = l?.findIndex((e) => e.n === props.ep) ?? -1; return i > 0 ? l![i - 1]!.n : undefined; };
  const endAt = createMemo(() => endCardAt(len(), skips(), track()?.cues));

  /* ---------- messages ---------- */
  let noteTimer = 0;
  function say(text: string, action?: Note["action"], ms = action ? 6000 : 2400) {
    clearTimeout(noteTimer);
    setNote({ text, action });
    noteTimer = window.setTimeout(() => setNote(undefined), ms);
  }
  // What the rest of the app has to say is said here too: a toast would lie on the controls.
  createEffect(() => { for (const t of toasts()) { dropToast(t.id); untrack(() => say(t.text, t.action, 5000)); } });
  const hush = () => { clearTimeout(noteTimer); setNote(undefined); };

  /* ---------- opening an episode ---------- */
  let ctl = new AbortController();
  let turn = 0;
  /** Where this episode should be. Survives a change of server. */
  let at = 0;
  let wantPlay = true;
  let seen = false;
  let askedAgain = false;
  let failed = new Set<string>();
  let kept = new Set<Skip>();
  let lastT = 0;
  let prefetched = false;
  /** The next episode's first piece of video has been asked for. */
  let primed = false;
  let waitTimer = 0;
  let cardFrom = -1;
  let cardOff = false;
  let endless = false;

  const engine = new Engine(video, {
    levels: (h) => setHeights(h),
    level: (h) => setHeight(h),
    fail: (why) => onFail(why),
    sound: sound.piece,
  });

  function countWait() {
    clearInterval(waitTimer);
    setWaited(0);
    const from = performance.now();
    waitTimer = window.setInterval(() => setWaited(Math.floor((performance.now() - from) / 1000)), 250);
  }

  /** Keeps the last picture on screen while the element behind it changes source. */
  function hold() {
    if (video.readyState < 2 || !video.videoWidth) return;
    const w = Math.min(1920, video.videoWidth);
    held.width = w;
    held.height = Math.round((w * video.videoHeight) / video.videoWidth);
    held.getContext("2d")!.drawImage(video, 0, 0, held.width, held.height);
    setHolding(true);
  }

  async function ask(m: Mode, fresh: boolean): Promise<Session | undefined> {
    const signal = ctl.signal;
    const id = props.id;
    const ep = props.ep;
    const s = await api.play({ id, ep, mode: m, ...(fresh && { fresh }) }, signal);
    if (signal.aborted) return;
    return s;
  }

  function adopt(s: Session) {
    const signal = ctl.signal;
    failed = new Set();
    batch(() => {
      setSession(s);
      setMode(s.mode);
      setSwapping(undefined);
      setTrack(undefined);
    });
    setRoom(s.color);
    if (s.cues) {
      api.cues(s.cues, signal).then(
        (c) => { if (!signal.aborted) { setTrack(c); clock.poke(); } },
        (e) => { if (!isAbort(e)) say("The subtitles for this one didn’t load."); },
      );
    }
  }

  function start(srv: Server) {
    sync();
    hold();
    batch(() => {
      setServer(srv);
      setHeight(0);
      setBuffered([0, 0]);
      setStalled(false);
      setPhase("opening");
    });
    countWait();
    sound.fresh();
    void engine.load(srv, at, untrack(quality));
  }

  async function open(o: { fresh?: boolean; mode?: Mode } = {}) {
    ctl.abort();
    ctl = new AbortController();
    const mine = ++turn;
    engine.unload();
    batch(() => { setPhase("asking"); setFailure(undefined); setBlocked(false); setAway(undefined); });
    countWait();
    const m = o.mode ?? untrack(mode);
    if (untrack(doctor)?.ready === false) {
      return fail(new Failure("no_ani_cli", "ani-cli isn’t installed yet.", "Serifu uses it to find video. Everything else works without it."));
    }
    try {
      const s = await ask(m, !!o.fresh);
      if (!s || mine !== turn) return;
      if (!seen && untrack(() => props.t) === undefined) at = s.resumeAt;
      adopt(s);
      const first = nextServer(s.servers, failed);
      if (!first) return fail(new Failure("no_sources", "ani-cli found no servers for this episode.", "It may be too new. Try again in a while."));
      start(first);
    } catch (e) {
      if (!isAbort(e) && mine === turn) fail(asFailure(e));
    }
  }

  function fail(e: ApiFailure) {
    clearInterval(waitTimer);
    hush();
    engine.unload();
    batch(() => { setFailure(e); setPhase("error"); setPlaying(false); });
    awake.set(false);
  }

  function onFail(why: FailWhy) {
    const bad = untrack(server);
    const s = untrack(session);
    if (!bad || !s) return;
    if (why === "unsupported") return fail(new Failure("unknown", "This video can’t be played here.", phone ? undefined : inApp ? "Open it in another player." : guest ? "A newer browser may play it." : "Open it in another player, or use a newer browser."));
    if (why !== "gone") {
      failed.add(bad.name);
      const next = nextServer(s.servers, failed);
      if (next) {
        say(seen ? `${bad.label} stopped answering. Moved to ${next.label}.` : `${bad.label} didn’t answer. Trying ${next.label}.`, undefined, 5000);
        return start(next);
      }
    }
    if (askedAgain) return fail(new Failure("no_sources", "None of the servers would play this episode.", `They may be busy. Try again${!desk ? "" : ", or open it in another player"}.`));
    askedAgain = true;
    hold();
    if (why !== "gone") say("No server answered. Looking for new ones.", undefined, 5000);
    void open({ fresh: true });
  }

  function retry() {
    askedAgain = false;
    wantPlay = true;
    void open({ fresh: true });
  }

  // ani-cli has just been installed: carry on by itself.
  createEffect(on(doctor, (d) => { if (d?.ready && untrack(phase) === "error" && untrack(failure)?.code === "no_ani_cli") void open(); }, { defer: true }));

  // The computer answers again: the same.
  createEffect(on(connected, (c) => { if (c && untrack(phase) === "error" && untrack(failure)?.code === "offline") void open(); }, { defer: true }));

  /** A different episode: put the old one away, then show what is known about the new one. */
  function enter() {
    const known = untrack(early);
    const item = untrack(media.data);
    const name = `${props.id}/${props.ep}`;
    mark = played.get(name) ?? { t: 0 };
    played.set(name, mark);
    batch(() => {
      setSession(undefined); setTrack(undefined); setSkips([]); setLen(known.len); setSkip(undefined); setCard(false); setServer(undefined);
      setHeights([]); setHeight(0); setBuffered([0, 0]); setStarted(-1); setSpeaking(-1); setLines([]); setSigns([]); setSwapping(undefined); setShown(false); setSoon(false);
      setMode(props.mode ?? usualMode(props.id, props.ep));
    });
    at = lastT = known.pos;
    seen = askedAgain = prefetched = primed = cardOff = endless = false;
    kept = new Set();
    cardFrom = -1;
    wantPlay = true;
    const colour = item?.color ?? homeCard()?.card.color;
    if (colour) setRoom(colour);
    void open();
  }

  /* ---------- leaving ---------- */
  let doing: { id: number; ep: string } = { id: props.id, ep: props.ep };
  function report(): ProgressReport | undefined {
    const l = untrack(len);
    if (!seen || !l) return;
    const t = video.paused || video.seeking || untrack(phase) !== "ready" ? lastT : video.currentTime;
    const i = lastStarted(untrack(ix), t);
    return { ...doing, pos: Math.round(t * 10) / 10, dur: Math.round(l * 10) / 10, mode: untrack(mode), ...(i >= 0 && { line: untrack(ix).cues[i]!.t }) };
  }
  let sent = "";
  const send = () => {
    const r = report();
    const key = r && `${r.id}/${r.ep}/${r.mode}/${r.pos}`;
    if (!r || key === sent) return Promise.resolve();
    sent = key!;
    return api.progress(r).catch(() => { sent = ""; });
  };
  let stillAt = -1;
  let clearer = 0;
  /** `tries`: how often to look again while the stream is still at a low picture size. */
  function keepStill(tries = 4): Promise<unknown> | undefined {
    clearTimeout(clearer);
    const l = untrack(len);
    // Not the same frame twice, and not the last seconds: nobody resumes there.
    if (!seen || Math.abs(lastT - stillAt) < 1 || lastT > l * 0.97) return;
    // Home shows this across the whole window. A small one would be a blur, so what is there already stays.
    if (video.videoWidth < CLEAR) { if (tries) clearer = window.setTimeout(() => keepStill(tries - 1), 3000); return; }
    stillAt = lastT;
    const { id, ep } = doing;
    return stillOf(video).then((b) => b && api.still(id, ep, b)).catch(() => {});
  }
  /** Home shows this episode as it was left from its first frame on, before the server has heard of it. */
  function handOver(r: ProgressReport) {
    const m = mediaQ.peek(r.id);
    const card = homeQ.peek()?.resume.find((x) => x.card.id === r.id)?.card ?? m;
    if (!card) return;
    const e = m?.eps.find((x) => x.n === r.ep);
    leftOff({ card, kind: "paused", ep: r.ep, pos: r.pos, dur: r.dur, mode: r.mode, line: r.line, at: Math.floor(Date.now() / 1000), ...(e?.title && { epTitle: e.title }), ...(e?.ribbon && { ribbon: e.ribbon }) });
    if (video.videoWidth >= CLEAR && video.readyState >= 2) takeFrame(video, r.id, r.ep);
  }
  function putAway() {
    clearTimeout(clearer);
    if (!seen) return;
    const r = report();
    // Past this the server moves the show on to its next episode, and knows better what that looks like.
    if (r && r.pos > 0 && r.pos < r.dur * 0.9) handOver(r);
    void Promise.all([send(), keepStill(0)]).then(libraryChanged);
    seen = false;
    stillAt = -1;
  }

  createEffect(on([() => props.id, () => props.ep], () => {
    hold();
    putAway();
    doing = { id: props.id, ep: props.ep };
    enter();
  }));
  // The same episode asked for at another time: a line picked in search.
  createEffect(on(() => props.t, (t) => { if (t !== undefined && seen) { seek(t); play(); } }, { defer: true }));

  /* ---------- time ---------- */
  /** When the clock has to look again. */
  function due(t: number): number {
    const d = settings().subs.delay;
    let to = Math.min(turnAfter(turns(), t - d) + d, Math.floor(t) + 1);
    for (const s of skips()) { if (s.s > t) to = Math.min(to, s.s); if (s.e > t) to = Math.min(to, s.e); }
    if (endAt() > t) to = Math.min(to, endAt());
    // The ring on the end card runs down smoothly, and the playhead of a short film moves faster than a few pixels a second.
    return Math.min(to, t + (card() && counting() ? 1 / 30 : Math.max(0.05, len() / 2500)));
  }
  /** The clock may have looked up to a second ago. Anything that starts from "now" asks the video. */
  const sync = () => { if (untrack(phase) === "ready" && !video.seeking && !video.paused) at = video.currentTime; return at; };
  const ring: { draw?: (left: number) => void } = {};
  function lookUp(t: number) {
    const x = t - settings().subs.delay;
    const i = ix();
    batch(() => {
      setStarted(lastStarted(i, x));
      setSpeaking(speakingAt(i, x));
      setLines(activeAt(i, x).map((n) => i.cues[n]!));
      const g = signIx();
      setSigns(g.cues.length ? activeAt(g, x).map((n) => g.cues[n]!) : []);
    });
  }
  clock.on((t) => untrack(() => {
    if (phase() !== "ready") return;
    const from = lastT;
    lastT = at = t;
    if (t > mark.t) mark.t = t;
    lookUp(t);
    const l = len();
    if (!l) return;

    const here = skips();
    setSkip(skipAt(here, t));
    if (!video.paused && !video.seeking) {
      const auto = settings().autoSkip;
      for (const s of here) {
        if (!auto[s.kind] || kept.has(s) || !ranInto(s, from, t)) continue;
        if (s.kind === "ed" && endAt() <= s.s + 1) continue; // the end card has it
        kept.add(s);
        seekTo(s.e);
        say(`Skipped the ${SKIP_WORD[s.kind]}.`, { label: "Watch it", run: () => { hush(); seekTo(s.s); } });
        return;
      }
    }

    if (!prefetched && t > l * 0.5) {
      prefetched = true;
      setSoon(true);
      const n = nextUp();
      if (n && settings().prefetch) {
        void api.prefetch({ id: n.id, ep: n.ep, mode: n.mode });
        if (n.still ?? n.art) new Image().src = (n.still ?? n.art)!;
      }
    }

    if (!primed && t > endAt() - 40) {
      primed = true;
      const n = nextUp();
      if (n && settings().prefetch) void makeReady({ id: n.id, ep: n.ep, mode: n.mode }, ctl.signal);
    }

    if (t < endAt() - 0.05) { cardOff = false; cardFrom = -1; setCard(false); return; }
    if (cardOff) return;
    if (cardFrom < 0) cardFrom = t;
    setCard(true);
    if (!counting()) return ring.draw?.(1);
    // Someone who skips endings has already decided; the rest get ten seconds.
    const total = settings().autoSkip.ed ? Math.min(4 * video.playbackRate, l - cardFrom) : countdownFor(cardFrom, l, video.playbackRate);
    const left = 1 - (t - cardFrom) / Math.max(0.5, total);
    ring.draw?.(Math.max(0, left));
    if (left <= 0 && !video.paused && !video.seeking) next();
  }));
  // A new delay or a new track changes what is on screen without time moving.
  createEffect(on([() => settings().subs.delay, ix, signIx], () => lookUp(lastT), { defer: true }));

  /** True while the end card moves on by itself. */
  const counting = () => settings().autoNext && !sleep() && !!nextUp() && !endless;

  /* ---------- the element's own events ---------- */
  let stallTimer = 0;
  const moving = () => { clearTimeout(stallTimer); stallTimer = 0; setStalled(false); };
  function ready() {
    if (video.readyState < 2 || video.seeking) return;
    if (untrack(phase) === "opening") {
      clearInterval(waitTimer);
      seen = true;
      batch(() => { setPhase("ready"); setShown(true); });
      // One frame later, so the picture is there before what covers it goes.
      const mine = turn;
      const show = () => { if (mine === turn && untrack(phase) === "ready") setHolding(false); };
      requestAnimationFrame(() => requestAnimationFrame(show));
      setTimeout(show, 150); // a window behind others gets no frames
      video.playbackRate = settings().speed;
      if (wantPlay) play();
      mediaPosition(video);
      clock.poke();
    }
  }
  function onBuffer() {
    const b = video.buffered;
    const t = video.currentTime;
    for (let i = 0; i < b.length; i++) {
      if (b.start(i) <= t + 0.5 && b.end(i) >= t) return setBuffered([Math.floor(b.start(i)), Math.round(b.end(i))]);
    }
  }
  function onLength() {
    const d = video.duration;
    if (!Number.isFinite(d) || d <= 0) return;
    const first = !untrack(skips).length;
    setLen(d);
    if (!first) return;
    const { id, ep } = doing;
    const signal = ctl.signal;
    api.skips(id, ep, d, signal).then((s) => { if (!signal.aborted && doing.id === id && doing.ep === ep) { setSkips(s); clock.poke(); } }, () => {});
  }
  const slow = () => { if (!stallTimer) stallTimer = window.setTimeout(() => setStalled(true), 500); };
  const listeners: [string, () => void][] = [
    ["loadeddata", ready], ["seeked", ready], ["canplay", ready],
    // An iPhone's browser may fetch no picture before it is asked to play. Then the answer is one, or the Play button.
    ["loadedmetadata", () => { const mine = turn; if (kit.video) setTimeout(() => { if (mine === turn && wantPlay && untrack(phase) === "opening") begin(); }, 600); }],
    ["durationchange", onLength], ["progress", onBuffer], ["seeked", onBuffer],
    ["play", () => { setPlaying(true); setBlocked(false); awake.set(true); sound.wake(); mediaPosition(video); }],
    ["playing", moving],
    ["timeupdate", () => { if (stallTimer && video.readyState > 2 && !video.seeking) moving(); }],
    ["waiting", slow], ["seeking", slow], ["seeked", () => { if (video.readyState > 2) moving(); }],
    ["pause", () => {
      sound.rest();
      setPlaying(false);
      moving();
      awake.set(false);
      mediaPosition(video);
      if (untrack(phase) !== "ready" || video.ended) return;
      void send();
      // After the pause has been painted.
      setTimeout(() => { if (video.paused) keepStill(); }, 120);
    }],
    ["seeked", () => mediaPosition(video)],
    ["ratechange", () => mediaPosition(video)],
    ["ended", () => {
      void send();
      if (untrack(sleep)) { endless = true; setSleep(false); setCard(true); say("Stopped after this episode.", undefined, 6000); return; }
      if (settings().autoNext && untrack(nextUp) && !endless) next();
      else { cardOff = false; setCard(true); }
    }],
  ];
  for (const [e, f] of listeners) video.addEventListener(e, f);

  const every = window.setInterval(() => { if (!video.paused) void send(); }, 10_000);
  const everyStill = window.setInterval(() => { if (!video.paused && !document.hidden) (window.requestIdleCallback ?? setTimeout)(() => keepStill()); }, 60_000);
  /** Everything worth keeping, before the app quits. */
  const leave = () => Promise.all([send(), keepStill(0)]);
  const onHide = () => { if (document.hidden) { void send(); keepStill(); } };
  const onGone = () => { const r = report(); if (r) api.beacon(r); };
  document.addEventListener("visibilitychange", onHide);
  addEventListener("pagehide", onGone);

  /* ---------- controls ---------- */
  function play() {
    wantPlay = true;
    if (untrack(phase) !== "ready" && !untrack(blocked)) return;
    if (video.ended) { endless = false; cardFrom = -1; }
    begin();
  }
  const begin = () => void video.play().catch((e: DOMException) => { if (e.name === "NotAllowedError") { wantPlay = false; setBlocked(true); } });
  function pause() { wantPlay = false; video.pause(); }
  const toggle = () => (video.paused ? play() : pause());

  function seekTo(t: number) {
    const l = untrack(len);
    t = Math.max(0, l ? Math.min(t, l - 0.05) : t);
    at = t;
    if (untrack(phase) !== "ready") return;
    cardFrom = -1;
    video.currentTime = t;
    // Going somewhere counts as having reached it, and its lines are there at once.
    if (t > mark.t) mark.t = t;
    untrack(() => lookUp(t));
  }
  /** A jump somebody asked for. Landing inside an opening means they want to see it. */
  function seek(t: number) {
    for (const s of untrack(skips)) if (t >= s.s && t < s.e) kept.add(s); else if (t < s.s) kept.delete(s);
    seekTo(t);
  }
  const by = (s: number) => { seek(sync() + s); say(`${Math.abs(s)} s ${s < 0 ? "back" : "forward"}`, undefined, 900); };
  /** Lands just inside the line, so the line is on screen at once. */
  const toLine = (i: number) => { const c = untrack(ix).cues[i]; if (c) seek(c.s + settings().subs.delay + 0.02); };
  const now = () => sync() - settings().subs.delay;
  const noLines = () => { if (untrack(ix).cues.length) return false; say("This episode has no lines to step through."); return true; };

  function again() { if (noLines()) return; const i = lastStarted(untrack(ix), now()); if (i >= 0) { toLine(i); if (video.paused) play(); } }
  function step(dir: 1 | -1) {
    if (noLines()) return;
    const i = dir > 0 ? nextLine(untrack(ix), now()) : prevLine(untrack(ix), now());
    if (i >= 0) toLine(i);
  }
  /** Over a silence to the next line, with a breath before it. */
  function overSilence() {
    if (noLines() || untrack(speaking) >= 0) return;
    const i = nextLine(untrack(ix), now());
    if (i < 0) return say("Nobody speaks after this.");
    const to = untrack(ix).cues[i]!.s + settings().subs.delay - 0.6;
    if (to > at) seek(to);
  }

  function setVolume(v: number, tell = false) {

    v = clampVol(v);
    batch(() => { putVolume(v); setMuted(false); });
    video.muted = false;
    sound.setVolume(v);
    try { localStorage.setItem(VOL, String(v)); } catch { /* private window */ }
    if (tell) say(`Volume ${Math.round(v * 100)}%`, undefined, 1100);
  }
  function mute() { video.muted = !video.muted; setMuted(video.muted); say(video.muted ? "Muted" : `Volume ${Math.round(volume() * 100)}%`, undefined, 1100); }
  createEffect(() => sound.setNight(settings().nightAudio));
  sound.setVolume(untrack(volume));
  function night() {
    const on = !untrack(settings).nightAudio;
    setSettings({ nightAudio: on });
    if (on && webkit && untrack(server)?.kind === "mp4") return say("Night audio can’t work with this server. Another one may do it.", undefined, 5000);
    say(on ? "Night audio on" : "Night audio off", undefined, 1400);
  }
  createEffect(() => { video.playbackRate = video.defaultPlaybackRate = settings().speed; });

  function setRate(r: number) {
    r = Math.min(3, Math.max(0.5, Math.round(r * 100) / 100));
    setSettings({ speed: r });
    say(`Speed ${rateText(r)}`, undefined, 1100);
  }
  function setQuality(q: Quality) {
    putQuality(q);
    engine.setQuality(q);
    if (["auto", "best", "1080", "720", "480", "worst"].includes(q)) setSettings({ quality: q as "auto" });
  }
  function useServer(s: Server) {
    if (s.name === untrack(server)?.name && untrack(phase) === "ready") return;
    failed.delete(s.name);
    wantPlay = !video.paused || untrack(phase) !== "ready";
    start(s);
  }
  /** Sub to dub and back. The old one keeps playing until the new one is there. */
  async function setDub(m: Mode) {
    if (m === untrack(mode) || untrack(swapping)) return;
    if (untrack(phase) !== "ready") { setMode(m); remember({ mode: m }); return void open({ mode: m }); }
    setSwapping(m);
    const signal = ctl.signal;
    say(`Looking for the ${m}.`, undefined, 45_000);
    try {
      const s = await ask(m, false);
      if (!s || signal.aborted) return;
      wantPlay = !video.paused;
      hush();
      adopt(s);
      remember({ mode: m });
      const first = nextServer(s.servers, failed);
      if (first) start(first);
    } catch (e) {
      if (isAbort(e) || signal.aborted) return;
      setSwapping(undefined);
      const f = asFailure(e);
      say(f.code === "no_sources" || f.code === "not_out" || f.code === "no_match" ? `There is no ${m} of this episode yet.` : f.message, undefined, 5000);
    }
  }
  /** Keeps the address true, so a reload comes back to what is playing. */
  function remember(o: { mode?: Mode }) {
    const u = new URL(location.href);
    u.searchParams.delete("t");
    if (o.mode) u.searchParams.set("mode", o.mode);
    const q = u.searchParams.toString().replace(/%3A/g, ":").replace(/%2C/g, ",").replace(/%40/g, "@");
    history.replaceState(history.state, "", u.pathname + (q ? `?${q}` : ""));
  }
  createEffect(() => { if (phase() === "ready") remember({}); });

  function next() {
    const n = untrack(nextUp);
    if (!n) return say("That was the last episode out so far.");
    void navigate(n.path, { replace: true, transition: false });
  }
  function prev() {
    const p = prevEp();
    if (!p) return say("This is the first episode.");
    const q = untrack(queue);
    void navigate(watchPath({ id: props.id, ep: p, mode: untrack(mode), queue: q }), { replace: true, transition: false });
  }
  function skipIt() {
    const s = untrack(skip);
    if (!s) return;
    kept.add(s);
    seekTo(s.e);
    play();
  }
  function closeCard() { cardOff = true; setCard(false); }

  /* ---------- the file on this computer ---------- */
  const file = createMemo(() => downloadOf(props.id, props.ep, mode()));
  function download() {
    const d = untrack(file);
    const t = untrack(names);
    if (d && isHere(d)) return say("This episode is downloaded.", { label: desk ? "Show the file" : REVEAL, run: () => void reveal(d) });
    if (d && isGoing(d)) return say(`This episode is on its way. ${progressText(d)}.`);
    if (d?.state === "failed") { void tryAgain(d); return say("Trying the download again."); }
    if (t) void queueUp({ id: props.id, title: t }, [props.ep], untrack(mode));
  }
  /** Leaves the downloaded file alone and asks ani-cli, keeping the place. */
  function online() {
    sync();
    hold();
    wantPlay = !video.paused;
    void open({ fresh: true });
  }

  /* ---------- other players ---------- */
  async function openIn(player: PlayerId, name: string) {
    const pos = sync();
    wantPlay = false;
    video.pause();
    setAway({ player, name, state: "starting", pos, dur: untrack(len) });
    const was = untrack(phase);
    setPhase("away");
    try { await api.external({ ...doing, mode: untrack(mode), player, pos }); } catch (e) {
      const f = asFailure(e);
      batch(() => { setAway(undefined); setPhase(was); });
      say(f.hint ? `${f.message} ${f.hint}` : f.message, undefined, 6000);
    }
  }
  onServer("external", (e) => {
    const a = untrack(away);
    if (!a || e.id !== doing.id || e.ep !== doing.ep) return;
    setAway({ ...a, state: e.state, pos: e.pos || a.pos, dur: e.dur || a.dur });
  });
  function backHere() {
    const a = untrack(away);
    if (!a) return;
    at = a.pos;
    setAway(undefined);
    wantPlay = true;
    if (untrack(server) && video.readyState > 0 && !untrack(failure)) { setPhase("ready"); seekTo(at); play(); } else void open();
  }

  /* ---------- the system ---------- */
  createEffect(() => {
    const show = title();
    if (!show) return;
    const name = film() ? show : episodeName(props.ep, epTitle());
    const was = document.title;
    document.title = film() ? show : `${show}, episode ${props.ep}`;
    const n = nextUp();
    const off = mediaSession(
      { title: name, show, art: [ownStill() ?? early().still ?? "", media.data()?.cover ?? ""] },
      { play, pause, by: (s) => seek(sync() + s), to: seek, next: n && next, prev: prevEp() ? prev : undefined },
    );
    onCleanup(() => { off(); document.title = was; });
  });
  const offNative = nativeLines(video, () => untrack(ix).cues, () => settings().subs.shown);

  onCleanup(() => {
    putAway();
    ctl.abort();
    turn++;
    engine.close();
    clock.stop();
    sound.close();
    awake.close();
    offNative();
    for (const [e, f] of listeners) video.removeEventListener(e, f);
    clearInterval(every);
    clearInterval(everyStill);
    clearInterval(waitTimer);
    clearTimeout(noteTimer);
    clearTimeout(stallTimer);
    document.removeEventListener("visibilitychange", onHide);
    removeEventListener("pagehide", onGone);
    if (document.pictureInPictureElement === video) void document.exitPictureInPicture().catch(() => {});
    held.width = held.height = 0;
  });

  return {
    video, held, clock, ring,
    phase, failure, session: current, mode, swapping, waited, server, heights, height, quality, track, ix, skips, len, playing, stalled, blocked, holding, shown,
    buffered, started, speaking, lines, signs, skip, card, sleep, setSleep, note, away, volume, muted, media, title, film, epTitle, episode, early, nextUp, prevEp, queue, counting,
    say, hush, retry, play, pause, toggle, seek, by, toLine, again, step, overSilence, setVolume, mute, night, setRate, setQuality, useServer, setDub, next, prev, skipIt, closeCard, openIn, backHere, leave, names, file, download, online,
    /** How many lines may be read, and the furthest point anybody has reached (Infinity when nothing is held back). */
    known, reached: () => untrack(reached),
    /** Position right now. */
    at: sync,
    where: () => clockText(sync()),
  };
}

function clampVol(v: number) { return Number.isFinite(v) ? Math.round(Math.min(LOUDEST, Math.max(0, v)) * 100) / 100 : 1; }
