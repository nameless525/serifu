import { createEffect, createMemo, createSignal, For, lazy, on, onCleanup, onMount, Show, type JSX } from "solid-js";
import { api, asFailure } from "../lib/api";
import { chainQ, libraryChanged, mediaQ, seen } from "../lib/data";
import { going } from "../lib/downloads";
import { columns, now } from "../lib/layout";
import { keepReady, openIn as openElsewhere } from "../lib/handoff";
import { phone } from "../lib/platform";
import { navigate, useRoute } from "../lib/router";
import { doctor, nameOf, needAniCli, setRoom, settings, sideName, toast } from "../lib/state";
import { chainLabel, covers, episodeLabel, stageOf, visible } from "../lib/spoilers";
import { ago, length, mediaTime, until } from "../lib/time";
import { watchPath } from "../lib/queue";
import type { Card, Entry, Episode, ListStatus, Media, Mode, PlayerId, Progress, Title as T } from "../lib/types";
import { Failed, Pic, Play, Poster, Posters, seasonOf, whenNear } from "../ui/bits";
import DownloadButton, { DownloadMark } from "../ui/DownloadButton";
import { CheckIcon, ChecksIcon, CloseIcon, DownIcon, MoreIcon, OutIcon, PlayIcon, PlusIcon, SortIcon, StarIcon } from "../ui/icons";
import Menu, { type Choice } from "../ui/Menu";
import "./title.css";

const DownloadSheet = lazy(() => import("../ui/DownloadSheet"));

export const STATUS: Record<ListStatus, string> = { watching: "Watching", planned: "Planned", paused: "Paused", completed: "Completed", dropped: "Dropped" };

export default function Title() {
  const route = useRoute();
  const id = createMemo((was: number) => (route().path.startsWith("/title/") ? Number(route().params.id) : was), 0);
  const media = mediaQ.use(() => id() || undefined);
  /** Without a show there is no picture for the bar to lie on. */
  const lost = () => !media.data() && !!media.error();
  return (
    <main id="main" tabindex="-1" class="title" classList={{ bleed: !lost() }}>
      <Show when={media.data()} keyed={false} fallback={<Show when={media.error()} fallback={<Bones card={seen.get(id())} />}>{(e) => <section><Failed error={e()} retry={media.refetch}><a class="btn small" href="/browse">Browse instead</a></Failed></section>}</Show>}>
        {(m) => <Page m={m()} />}
      </Show>
    </main>
  );
}

/** The episode Play should start: the paused one, else the first that is out and unwatched. */
export function upNext(m: Media): { ep: string; at: number } | undefined {
  if (m.resume) return { ep: m.resume.ep, at: m.resume.kind === "paused" ? m.resume.pos : 0 };
  const done = new Set(m.progress.filter((p) => p.done).map((p) => p.ep));
  const last = m.eps.findLastIndex((e) => done.has(e.n));
  const e = m.eps.slice(last + 1).find((x) => x.aired) ?? undefined;
  return e && { ep: e.n, at: 0 };
}

/* ---------- the top ---------- */
/** The show's art across the window, with its cover, its name and what to do on it. */
function Hero(props: { card?: Card; banner?: string; children: JSX.Element }) {
  /** The banner that has arrived. Until then, and without one, the cover lies there large and out of focus. */
  const [here, setHere] = createSignal<string>();
  return (
    <div class="hero night">
      <div class="art" aria-hidden="true">
        <Show when={props.card?.coverSmall || props.card?.cover}>{(c) => <img class="wash" src={c()} alt="" />}</Show>
        <Show when={props.banner}>{(b) => <img class="banner" classList={{ arrived: here() === b() }} src={b()} alt="" fetchpriority="high" onLoad={() => setHere(b())} />}</Show>
      </div>
      <div class="mhead">
        <Show when={props.card} fallback={<span class="bone pic poster" />}>{(c) => <Pic src={c().cover} small={c().coverSmall} color={c().color} title={c().title} morph={`cover:${c().id}`} eager sizes="(max-width: 760px) 92px, 190px" />}</Show>
        {props.children}
      </div>
    </div>
  );
}
function Name(props: { title: T }) {
  const name = () => nameOf(props.title);
  const native = () => { const n = sideName(props.title); return /[\u3040-\u30ff\u3400-\u9fff]/.test(n) && n !== name() ? n : ""; };
  return (
    <hgroup>
      <h1 classList={{ long: name().length > 40, longer: name().length > 90 }}>{name()}</h1>
      <Show when={native()}><p class="ja" lang="ja">{native()}</p></Show>
    </hgroup>
  );
}

const isFilm = (m: Media) => m.format === "MOVIE" || (m.eps.length === 1 && m.status === "FINISHED");
/** What counts when choosing: when it is from and how much of it there is. */
function facts(m: Media): string[] {
  const n = m.status === "RELEASING" ? (m.aired ? (m.episodes ? `${m.aired} of ${m.episodes} episodes out` : `${m.aired} episodes`) : "Just started") : isFilm(m) ? "Film" : m.episodes ? `${m.episodes} episode${m.episodes === 1 ? "" : "s"}` : "";
  return [seasonOf(m), n, m.minutes ? length(m.minutes) : ""].filter(Boolean);
}

type Open = { el: HTMLElement; what: "list" | "score" | "more" };
function Page(props: { m: Media }) {
  const m = () => props.m;
  const [mode, setMode] = createSignal<Mode>("sub");
  createEffect(on(() => m().id, () => { setMode(m().resume?.mode ?? settings().mode); }));
  createEffect(() => { setRoom(m().color); document.title = `${nameOf(m().title)}, Serifu`; });
  onCleanup(() => { document.title = "Serifu"; });
  const next = createMemo(() => upNext(m()), undefined, { equals: (a, b) => a?.ep === b?.ep && a?.at === b?.at });
  const out = createMemo(() => m().eps.some((e) => e.aired));
  const over = () => !next() && out();
  const start = () => next()?.ep ?? m().eps[0]?.n ?? "1";
  const film = () => isFilm(m());
  const noDub = () => !!m().has?.dub && !m().has!.dub!.length;

  // Ask ani-cli for the likely next episode once the page has been open for a moment.
  keepReady(() => { const ep = next()?.ep; return ep ? { id: m().id, ep, mode: mode() } : undefined; }, 400);

  const setEntry = async (change: { status?: ListStatus; score?: number } | undefined) => {
    const id = m().id;
    const before = m().entry;
    mediaQ.patch(id, (v) => ({ ...v, entry: change ? { ep: "", updatedAt: now(), status: "planned", ...before, ...change } as Entry : undefined }));
    try {
      if (change) await api.setEntry(id, change);
      else { await api.removeEntry(id); toast("Removed from your list.", before && { label: "Undo", run: () => void setEntry({ status: before.status, score: before.score }) }); }
      libraryChanged();
    } catch (e) { mediaQ.patch(id, (v) => ({ ...v, entry: before })); toast(asFailure(e).message, { label: "Try again", run: () => void setEntry(change) }); }
  };
  /** A score for a show that is on no list puts it on the one it belongs to. */
  const rate = (score: number) => setEntry(m().entry ? { score } : { score, status: over() ? "completed" : m().progress.length ? "watching" : "planned" });
  const score = () => Math.round((m().entry?.score ?? 0) / 10);

  const players = createMemo(() => (phone ? [] : doctor()?.tools ?? []).filter((t) => t.found && ["mpv", "iina", "vlc", "syncplay"].includes(t.id)).sort((a, b) => Number(b.id === settings().player) - Number(a.id === settings().player)).map((t) => ({ id: t.id as PlayerId, name: t.name })));
  const openIn = (player: PlayerId, ep = start()) => openElsewhere(player, m().id, ep, mode());
  const [sheet, setSheet] = createSignal<{ from?: string }>();
  const ask = (from?: string) => { if (!needAniCli()) setSheet({ from }); };
  /** What of this show is on its way, for the ring on Download. */
  const coming = createMemo(() => { const l = going().filter((d) => d.id === m().id); return l.find((d) => d.state === "downloading") ?? l[0]; });

  const [menu, setMenu] = createSignal<Open>();
  const web = (url: string) => () => { window.open(url, "_blank", "noreferrer"); };
  const items = (what: Open["what"]): Choice[] => {
    const e = m().entry;
    if (what === "list") return [
      ...Object.entries(STATUS).map(([s, label]) => ({ label, on: e?.status === s, run: () => void setEntry({ status: s as ListStatus }) })),
      ...(e ? [{ label: "Remove from your list", bad: true, rule: true, run: () => void setEntry(undefined) }] : []),
    ];
    if (what === "score") return [
      ...Array.from({ length: 10 }, (_, i) => ({ label: String(10 - i), on: score() === 10 - i, run: () => void rate((10 - i) * 10) })),
      ...(score() ? [{ label: "No score", rule: true, run: () => void rate(0) }] : []),
    ];
    return [
      ...(out() ? players().map((p) => ({ label: `Open in ${p.name}`, icon: OutIcon, run: () => void openIn(p.id) })) : []),
      ...(m().trailer ? [{ label: "Trailer", icon: PlayIcon, run: web(`https://www.youtube.com/watch?v=${m().trailer}`) }] : []),
      { label: "AniList page", icon: OutIcon, run: web(m().url) },
    ];
  };
  const Opens = (p: { what: Open["what"]; class: string; label: string; children: JSX.Element }) => (
    <button class={p.class} aria-label={p.label} title={p.label} aria-haspopup="menu" aria-expanded={menu()?.what === p.what} onClick={(e) => setMenu({ el: e.currentTarget, what: p.what })}>{p.children}</button>
  );

  return (
    <>
      <Hero card={m()} banner={m().banner}>
        <div class="names">
          <Name title={m().title} />
          <p class="facts"><For each={facts(m())}>{(f) => <span>{f}</span>}</For><Show when={m().score}>{(n) => <span>{n()}%<i> on AniList</i></span>}</Show></p>
        </div>
        <div class="acts">
          <Show when={out()} fallback={<p class="waitfor">{m().next ? `First episode ${until(m().next!.at, now())}` : "Not out yet"}</p>}>
            <a class="go" href={watchPath({ id: m().id, ep: start(), mode: mode() })} data-nav>
              <Play /><b>{over() ? "Watch again" : next()?.at ? "Resume" : "Play"} <Show when={film()} fallback={<Show when={next()}><span>episode {start()}</span></Show>}><Show when={next()?.at}>{(at) => <span class="num">{mediaTime(at())}</span>}</Show></Show></b>
            </a>
            <div class="seg" role="group" aria-label="Language">
              <button aria-pressed={mode() === "sub"} onClick={() => setMode("sub")}>Sub</button>
              <button aria-pressed={mode() === "dub"} disabled={noDub()} title={noDub() ? "ani-cli found no dub" : undefined} onClick={() => setMode("dub")}>Dub</button>
            </div>
            <Show when={film()} fallback={<button class="btn" aria-label="Download episodes" title="Download episodes" aria-haspopup="dialog" onClick={() => ask()}><DownloadMark d={coming()} /><span class="word">Download</span></button>}>
              <DownloadButton show={m()} ep={start()} mode={mode()} text film class="btn" />
            </Show>
          </Show>
          <Opens what="list" class="btn" label={m().entry ? `On your list: ${STATUS[m().entry!.status]}` : "Add to your list"}>
            <Show when={m().entry} fallback={<><PlusIcon /><span class="word list">Add to list</span></>}>{(e) => <><CheckIcon /><span class="word list">{STATUS[e().status]}</span></>}</Show>
          </Opens>
          <Opens what="score" class={score() ? "tool rated on" : "tool"} label={score() ? `Your score: ${score()} of 10` : "Give it a score"}><StarIcon on={!!score()} /><Show when={score()}><b class="num">{score()}</b></Show></Opens>
          <Opens what="more" class="tool" label="More"><MoreIcon /></Opens>
        </div>
      </Hero>
      <Show when={menu()} keyed>{(x) => <Menu label={x.what === "list" ? "Your list" : x.what === "score" ? "Your score" : "More"} from={x.el} items={items(x.what)} onClose={() => setMenu(undefined)} />}</Show>

      <About m={m()} film={film()} />
      <Show when={(!film() || m().eps.length > 1) && (m().eps.length || m().status !== "NOT_YET_RELEASED")}>
        <Episodes m={m()} mode={mode()} next={next()?.ep} players={players()} openIn={openIn} download={ask} />
      </Show>
      <Order id={m().id} />
      <Show when={m().similar.length}>
        <section><div class="head"><h2>More like this</h2></div><Posters items={m().similar} rows={1} /></section>
      </Show>
      <Show when={sheet()} keyed>{(s) => <DownloadSheet m={m()} mode={mode()} next={next()?.ep} from={s.from} onClose={() => setSheet(undefined)} />}</Show>
    </>
  );
}

/* ---------- about ---------- */
const month = new Intl.DateTimeFormat(undefined, { month: "long", year: "numeric" });
function aired(m: Media): string {
  const at = m.eps.filter((e) => e.aired && e.airedAt).map((e) => month.format(e.airedAt! * 1000));
  // Only with a date for the first episode is it known when it began.
  if (!at.length || !m.eps[0].airedAt) return seasonOf(m);
  if (m.status === "RELEASING") return `Since ${at[0]}`;
  return at[0] === at.at(-1) ? at[0] : `${at[0]} to ${at.at(-1)}`;
}
const STATE = { FINISHED: "Finished", RELEASING: "Airing", NOT_YET_RELEASED: "Not out yet", CANCELLED: "Cancelled", HIATUS: "On a break" };

function About(props: { m: Media; film: boolean }) {
  const m = () => props.m;
  const [more, setMore] = createSignal(false);
  /** Whether anything is cut off. The window's width decides, so it is measured. */
  const [cut, setCut] = createSignal(false);
  let el: HTMLParagraphElement | undefined;
  const measure = () => { if (el && !more()) setCut(el.scrollHeight > el.clientHeight + 2); };
  const ro = new ResizeObserver(measure);
  onCleanup(() => ro.disconnect());
  createEffect(on(() => m().synopsis, () => { setMore(false); requestAnimationFrame(measure); }));
  return (
    <section class="about">
      <div>
        <Show when={m().synopsis} fallback={<p class="syn">AniList has no description for this one yet.</p>}>
          <p class="syn" classList={{ all: more() }} ref={(p) => { el = p; ro.observe(p); }}>{m().synopsis}</p>
          <Show when={cut()}><button class="text" aria-expanded={more()} onClick={() => setMore(!more())}>{more() ? "Show less" : "Show more"}</button></Show>
        </Show>
      </div>
      <dl>
        <Show when={m().studios.length}><div><dt>Studio</dt><dd>{m().studios.slice(0, 3).join(", ")}</dd></div></Show>
        <Show when={m().genres.length}><div><dt>Genres</dt><dd><For each={m().genres}>{(g, i) => <>{i() ? ", " : ""}<a class="text" href={`/browse?genre=${encodeURIComponent(g)}`}>{g}</a></>}</For></dd></div></Show>
        <Show when={aired(m())}>{(a) => <div><dt>{m().status === "NOT_YET_RELEASED" ? "Expected" : props.film ? "Released" : "Aired"}</dt><dd>{a()}</dd></div>}</Show>
        <Show when={!props.film && m().status}>{(s) => <div><dt>Status</dt><dd>{STATE[s()]}<Show when={m().next}>{(n) => <>, episode {n().ep} is out {until(n().at, now())}</>}</Show></dd></div>}</Show>
      </dl>
    </section>
  );
}

/* ---------- episodes ---------- */
const GROUP = 100;
/** So close to the top of its hundred that nobody needs a way to it. */
const CLOSE = 8;
type At = { e: Episode; el: HTMLElement; at?: { x: number; y: number } };
function Episodes(props: { m: Media; mode: Mode; next?: string; players: { id: PlayerId; name: string }[]; openIn: (p: PlayerId, ep: string) => Promise<void>; download: (from: string) => void }) {
  const eps = () => props.m.eps;
  const seen = createMemo(() => new Map(props.m.progress.map((p) => [p.ep, p])));
  const done = () => props.m.progress.reduce((n, p) => n + Number(p.done), 0);
  const total = () => Math.max(props.m.episodes ?? eps().filter((e) => e.aired).length, done());
  const [newest, setNewest] = createSignal(false);
  const [group, setGroup] = createSignal(0);
  const [menu, setMenu] = createSignal<At>();
  const groups = () => Math.ceil(eps().length / GROUP);
  const groupOf = (n?: string) => Math.max(0, Math.floor(eps().findIndex((e) => e.n === n) / GROUP));
  createEffect(on(() => props.m.id, () => { setGroup(groupOf(props.next)); setNewest(false); }));
  const rows = createMemo(() => { const g = eps().slice(group() * GROUP, (group() + 1) * GROUP); return newest() ? g.reverse() : g; });
  const range = (i: number) => `${eps()[i * GROUP].n} to ${eps()[Math.min(eps().length, (i + 1) * GROUP) - 1].n}`;
  /** The next one is further down, or in another hundred. */
  const away = () => { const i = eps().findIndex((e) => e.n === props.next); return i >= 0 && (groupOf(props.next) !== group() || (newest() ? rows().length - 1 - (i % GROUP) : i % GROUP) > CLOSE); };
  let list!: HTMLOListElement;
  /** Titles and pictures of this show, for as long as its page is open. */
  const [look, setLook] = createSignal(false);
  createEffect(on(() => props.m.id, () => setLook(false), { defer: true }));
  const hide = () => settings().hideSpoilers && !look();
  const covered = createMemo(() => settings().hideSpoilers && eps().some((e) => covers(e, stageOf(seen().get(e.n)))));

  const jump = (raw: string) => {
    const want = raw.trim();
    const e = eps().find((x) => x.n === want) ?? eps().find((x) => Number(x.n) >= Number(want));
    if (!want || !e) { toast(want ? `There is no episode ${want}.` : "Type an episode number."); return; }
    setGroup(groupOf(e.n));
    requestAnimationFrame(() => { const row = list.querySelector<HTMLElement>(`[data-ep="${CSS.escape(e.n)}"]`); row?.scrollIntoView({ block: "center" }); row?.querySelector("a")?.focus({ preventScroll: true }); });
  };
  const mark = async (change: { ep: string; done: boolean } | { upTo: string }) => {
    const id = props.m.id;
    const at = now();
    const before = props.m.progress;
    mediaQ.patch(id, (v) => {
      const by = new Map(v.progress.map((p) => [p.ep, p]));
      const set = (ep: string): Progress => ({ ep, pos: 0, dur: 0, mode: props.mode, ...by.get(ep), done: true, at });
      if ("upTo" in change) for (const e of v.eps) { if (!by.get(e.n)?.done) by.set(e.n, set(e.n)); if (e.n === change.upTo) break; }
      else if (change.done) by.set(change.ep, set(change.ep));
      else by.delete(change.ep);
      return { ...v, progress: [...by.values()] };
    });
    try { await ("upTo" in change ? api.markUpTo(id, change.upTo) : api.mark(id, change.ep, change.done)); libraryChanged(); }
    catch (e) { mediaQ.patch(id, (v) => ({ ...v, progress: before })); toast(asFailure(e).message, { label: "Try again", run: () => void mark(change) }); }
  };
  const choices = (e: Episode): Choice[] => {
    const d = !!seen().get(e.n)?.done;
    return [
      { label: "Play", icon: PlayIcon, run: () => void navigate(watchPath({ id: props.m.id, ep: e.n, mode: props.mode })) },
      { label: d ? "Mark as not watched" : "Mark as watched", icon: d ? CloseIcon : CheckIcon, rule: true, run: () => void mark({ ep: e.n, done: !d }) },
      { label: "Mark everything up to here", icon: ChecksIcon, run: () => void mark({ upTo: e.n }) },
      { label: "Download from here on", icon: DownIcon, rule: true, run: () => props.download(e.n) },
      ...props.players.map((p) => ({ label: `Open in ${p.name}`, icon: OutIcon, run: () => void props.openIn(p.id, e.n) })),
    ];
  };

  return (
    <section class="episodes">
      <div class="head">
        <h2>Episodes</h2>
        <Show when={done()}><span class="far"><span class="num">{done()} of {total()} watched</span><span class="prog"><i style={{ "--at": done() / total() }} /></span></span></Show>
        <span class="ways">
          <Show when={away()}><button class="btn small" onClick={() => jump(props.next!)}>Go to episode {props.next}</button></Show>
          <Show when={covered()}><button class="btn small" onClick={() => setLook(!look())}>{look() ? "Hide titles and pictures" : "Show titles and pictures"}</button></Show>
          <Show when={eps().length > 50}><form onSubmit={(e) => { e.preventDefault(); jump(new FormData(e.currentTarget).get("n") as string); }}><input class="field" name="n" inputmode="decimal" aria-label="Go to episode" placeholder="Go to episode" autocomplete="off" /></form></Show>
          <Show when={eps().length > 1}><button class="tool" classList={{ on: newest() }} aria-pressed={newest()} aria-label="Newest first" title={newest() ? "Oldest first" : "Newest first"} onClick={() => setNewest(!newest())}><SortIcon /></button></Show>
        </span>
      </div>
      <Show when={groups() > 1}>
        <div class="chips" role="group" aria-label="Episodes from and to" ref={(el) => createEffect(on(group, () => requestAnimationFrame(() => {
          // Where the strip runs off the side, the chosen range is brought to the middle of it.
          const b = el.scrollWidth > el.clientWidth && el.querySelector<HTMLElement>('[aria-pressed="true"]');
          if (b) el.scrollLeft = b.offsetLeft - el.offsetLeft - (el.clientWidth - b.clientWidth) / 2;
        })))}>
          <For each={Array.from({ length: groups() })}>{(_, i) => <button class="num" aria-pressed={group() === i()} onClick={() => setGroup(i())}>{range(i())}</button>}</For>
        </div>
      </Show>
      <Show when={eps().length} fallback={<p>No episodes are listed yet.</p>}>
        <ol class="eps" classList={{ plain: !eps().some((e) => e.still) }} ref={list}>
          <For each={rows()}>{(e) => <Row e={e} m={props.m} mode={props.mode} seen={seen().get(e.n)} cur={props.next === e.n} hide={hide()} open={(el, at) => setMenu({ e, el, at })} />}</For>
        </ol>
      </Show>
      <Show when={menu()} keyed>{(x) => <Menu label={`Episode ${x.e.n}`} from={x.el} at={x.at} items={choices(x.e)} onClose={() => setMenu(undefined)} />}</Show>
    </section>
  );
}

function Row(props: { e: Episode; m: Media; mode: Mode; seen?: Progress; cur: boolean; hide: boolean; open: (el: HTMLElement, at?: { x: number; y: number }) => void }) {
  const e = () => props.e;
  const p = () => props.seen;
  const stage = () => stageOf(p());
  const v = createMemo(() => visible(e(), stage(), props.hide));
  /** Where it was paused is a picture that was on this screen before. */
  const paused = () => (stage() === "started" && props.m.resume?.ep === e().n && props.m.resume.stillKind === "frame" ? props.m.resume.still : undefined);
  const airs = () => e().airedAt ?? (props.m.next && String(props.m.next.ep) === e().n ? props.m.next.at : undefined);
  const status = () => {
    if (!e().aired) return airs() ? `Out ${until(airs()!, now())}` : "Not out yet";
    const at = e().airedAt;
    const how = stage() === "done" ? `Watched ${ago(p()!.at, now())}`
      : stage() === "started" ? (p()!.dur ? `${Math.max(1, Math.round((p()!.dur - p()!.pos) / 60))} min left` : `Stopped at ${mediaTime(p()!.pos)}`)
      : !at ? "" : now() - at < 6 * 86400 ? `Out ${ago(at, now())}` : ago(at, now());
    return [stage() === "done" ? "" : episodeLabel(e(), settings().episodeLabels), how].filter(Boolean).join(", ");
  };
  const at = () => (stage() === "started" && p()!.dur ? p()!.pos / p()!.dur : 0);
  let dots!: HTMLButtonElement;
  const body = () => (
    <>
      <span class="q" classList={{ on: props.cur }} aria-hidden="true">
        <Show when={v().still ?? paused()} fallback={<span class="tile num">{e().n}</span>}>{(src) => <Pic wide src={src()} color={props.m.color}><span class="n num">{e().n}</span></Pic>}</Show>
        <Show when={at()}><span class="prog"><i style={{ "--at": at() }} /></span></Show>
      </span>
      <span class="tx">
        <b>{v().title || `Episode ${e().n}`}</b>
        <span class="st"><Show when={stage() === "done"}><CheckIcon /></Show><Show when={props.cur} fallback={status()}><span><em>Up next</em>{status() && `, ${status()}`}</span></Show></span>
        <Show when={v().synopsis}><span class="what">{v().synopsis}</span></Show>
      </span>
    </>
  );
  return (
    <Show when={e().aired} fallback={<li class="ep soon" data-ep={e().n}><div class="body">{body()}</div></li>}>
      <li class="ep" classList={{ done: stage() === "done" }} data-ep={e().n} onContextMenu={(ev) => { ev.preventDefault(); props.open(dots, { x: ev.clientX, y: ev.clientY }); }}>
        <a class="body quoted" href={watchPath({ id: props.m.id, ep: e().n, mode: props.mode })} data-nav>{body()}</a>
        <DownloadButton show={props.m} ep={e().n} mode={props.mode} />
        <button ref={dots} class="tool" aria-label={`More for episode ${e().n}`} title="More" aria-haspopup="menu" onClick={() => props.open(dots)}><MoreIcon /></button>
      </li>
    </Show>
  );
}

/* ---------- watch order ---------- */
const ORDER_ROWS = 2;
function Order(props: { id: number }) {
  let el!: HTMLElement;
  const [near, setNear] = createSignal(false);
  onMount(() => whenNear(el, () => setNear(true)));
  const chain = chainQ.use(() => (near() ? props.id : undefined));
  const [all, setAll] = createSignal(false);
  const items = () => chain.data() ?? [];
  const room = () => columns() * ORDER_ROWS;
  /** Two rows, with this show among them. */
  const shown = () => {
    if (all() || items().length <= room()) return items();
    const from = Math.max(0, Math.min(items().findIndex((c) => c.current) - columns(), items().length - room()));
    return items().slice(from, from + room());
  };
  return (
    <section ref={el} class="order" classList={{ none: near() && (!!chain.error() || (!!chain.data() && items().length < 2)) }}>
      <Show when={items().length > 1}>
        <div class="head"><h2>Watch order</h2><Show when={items().length > room()}><button class="btn small" onClick={() => setAll(!all())}>{all() ? "Show fewer" : `Show all ${items().length}`}</button></Show></div>
        <ol class="posters" style={{ "--cols": columns() }}>
          <For each={shown()}>{(c) => <li><Poster card={c.card} on={c.current} sub={c.current ? "You’re here" : chainLabel(c.kind, settings().episodeLabels)} right="" /></li>}</For>
        </ol>
      </Show>
    </section>
  );
}

/** What the last page already knew stands at once. The rest keeps its place. */
function Bones(props: { card?: Card }) {
  const film = () => props.card?.format === "MOVIE";
  const line = (w: string) => <span class="bone" style={{ height: "14px", width: w }} />;
  return (
    <div class="wait" classList={{ known: !!props.card }} aria-busy="true">
      <Hero card={props.card}>
        <div class="names">
          <Show when={props.card} fallback={<span class="bone" style="height:60px;width:min(560px,90%)" />}>{(c) => <Name title={c().title} />}</Show>
          <p class="facts"><span class="bone" style="height:16px;width:min(340px,70%)" /></p>
        </div>
        <div class="acts"><span class="bone" /></div>
      </Hero>
      <section class="about"><div class="strokes">{["98%", "94%", "99%", "91%", "62%"].map(line)}</div><dl>{["40%", "70%", "80%", "50%"].map((w) => <div>{line("64px")}{line(w)}</div>)}</dl></section>
      <Show when={!film()}>
        <section class="episodes"><div class="head"><h2>Episodes</h2><span class="ways"><span class="bone tool" /></span></div>
          <ol class="eps">{Array.from({ length: 8 }, () => <li class="ep"><div class="body"><span class="bone tile" /><span class="tx strokes">{line("62%")}{line("34%")}</span></div></li>)}</ol>
        </section>
      </Show>
    </div>
  );
}
