import { createEffect, createMemo, createSignal, For, lazy, onCleanup, Show, type JSX } from "solid-js";
import { api, asFailure } from "../lib/api";
import { downloadsQ, homeQ, mediaQ } from "../lib/data";
import { again, download, erase, isGoing, isHere, playPath, progressText, reveal, stop } from "../lib/downloads";
import { desk, guest, os, phone, REVEAL, SELF } from "../lib/platform";
import { navigate } from "../lib/router";
import { stageOf, visible } from "../lib/spoilers";
import { nameOf, needAniCli, setRoom, settings, toast } from "../lib/state";
import { plural, size } from "../lib/time";
import type { Download, DownloadSpace, Media, Resume } from "../lib/types";
import { Empty, Failed, Pic } from "../ui/bits";
import DownloadButton from "../ui/DownloadButton";
import { CloseIcon, DownFailIcon, DownIcon, FolderIcon, MoreIcon, PlayIcon, RetryIcon, RevealIcon, StopIcon, TrashIcon } from "../ui/icons";
import Suggest from "../ui/Suggest";
import Menu, { type Choice } from "../ui/Menu";
import "./downloads.css";

const DownloadSheet = lazy(() => import("../ui/DownloadSheet"));

/** Where they are. */
const HERE = guest ? "On your computer" : os === "mac" ? "On this Mac" : os === "win" ? "On this PC" : `On this ${SELF}`;
/** Rows of what waits, before the rest is behind a button. */
const FEW = 5;
const say = (e: unknown) => { const f = asFailure(e); toast([f.message, f.hint].filter(Boolean).join(" ")); };
/** Nobody plans by the tenth when there are hundreds. */
const gb = (n: number) => (n >= 1e11 ? `${Math.round(n / 1e9)} GB` : size(n));
const byEp = (a: Download, b: Download) => Number(a.ep) - Number(b.ep) || b.mode.localeCompare(a.mode);
const episode = (d: Download) => `Episode ${d.ep}${d.mode === "dub" ? ", dub" : ""}`;

type Open = { label: string; el: HTMLElement; items: Choice[]; at?: { x: number; y: number } };

export default function Downloads() {
  const live = downloadsQ.use();
  const list = () => live.data() ?? [];
  const running = createMemo(() => list().find((d) => d.state === "downloading") ?? list().find((d) => d.state === "finding"));
  const waiting = createMemo(() => list().filter((d) => isGoing(d) && d.key !== running()?.key));
  const failed = createMemo(() => list().filter((d) => d.state === "failed"));
  const done = createMemo(() => list().filter((d) => d.state === "done"), [], { equals: (a, b) => a.length === b.length && a.every((d, i) => d === b[i]) });
  /** Shows with something here, the one that got the last episode first. As numbers, so a show keeps its place on the page. */
  const shows = createMemo(() => {
    const at = new Map<number, number>();
    for (const d of done()) at.set(d.id, Math.max(at.get(d.id) ?? 0, d.at));
    return [...at.keys()].sort((a, b) => at.get(b)! - at.get(a)!);
  });
  const none = () => !!live.data() && !running() && !waiting().length && !failed().length && !done().length;

  // How much room there is changes when a file comes or goes.
  const [space, setSpace] = createSignal<DownloadSpace>();
  createEffect(() => { done(); api.downloadSpace().then((s) => { if (typeof s?.free === "number") setSpace(s); }, () => {}); });

  const [menu, setMenu] = createSignal<Open>();
  const [sheet, setSheet] = createSignal<Media>();
  const more = async (id: number) => {
    if (needAniCli()) return;
    try { await mediaQ.prefetch(id); setSheet(mediaQ.peek(id)); } catch (e) { say(e); }
  };
  onCleanup(() => setSheet(undefined));

  // The page has the colour of what is coming in, as its line does.
  const media = mediaQ.use(() => running()?.id);
  createEffect(() => setRoom(media.data()?.color));

  return (
    <main id="main" tabindex="-1" class="downloads">
      <header class="pagehead">
        <h1>Downloads</h1>
        <div class="side">
          <Show when={space()}>{(s) => <span class="room num">{s().used ? `${gb(s().used)} ${guest ? "used" : "here"}, ` : ""}{gb(s().free)} free{guest ? " on your computer" : ""}</span>}</Show>
          <Show when={!guest && os !== "android"}><button class="btn small" onClick={() => void api.openDownloads().catch(say)}><FolderIcon />{phone ? "Show in Files" : "Open folder"}</button></Show>
        </div>
      </header>

      <Show when={live.data()} fallback={<Show when={live.error()} fallback={<Bones />}>{(e) => <section><Failed error={e()} retry={live.refetch} /></section>}</Show>}>
        <Show when={running() || waiting().length || failed().length}><UnderWay running={running()} m={media.data()} waiting={waiting()} failed={failed()} /></Show>
        <Show when={shows().length}>
          <section class="dl-here">
            <div class="head"><h2>{HERE}</h2></div>
            <For each={shows()}>{(id) => <Group list={done().filter((d) => d.id === id)} open={setMenu} more={() => void more(id)} />}</For>
          </section>
        </Show>
        <Show when={none()}><section class="dl-none"><Empty say="Nothing downloaded yet."><p>{guest ? `Press the arrow beside an episode to keep it on your computer. It then starts at once here too, and you can save it to this ${SELF}.` : "Press the arrow beside an episode to keep it here. It then plays without internet, with its subtitles."}</p></Empty></section></Show>
        <Show when={!shows().length}><First bare={none()} /></Show>
      </Show>

      <Show when={menu()} keyed>{(x) => <Menu label={x.label} from={x.el} at={x.at} items={x.items} onClose={() => setMenu(undefined)} />}</Show>
      <Show when={sheet()} keyed>{(m) => <DownloadSheet m={m} mode={list().find((d) => d.id === m.id)?.mode ?? settings().mode} next={m.eps.find((e) => e.aired && !m.progress.some((p) => p.ep === e.n && p.done))?.n} onClose={() => setSheet(undefined)} />}</Show>
    </main>
  );
}

/* ---------- under way ---------- */
function UnderWay(props: { running?: Download; m?: Media; waiting: Download[]; failed: Download[] }) {
  const [all, setAll] = createSignal(false);
  const some = () => (all() || props.waiting.length <= FEW + 1 ? props.waiting : props.waiting.slice(0, FEW));
  const count = () => props.waiting.length + Number(!!props.running);
  // From the end, or each one stopped would start the next.
  const stopAll = async () => { for (const d of [...props.waiting].reverse()) await stop(d); if (props.running) await stop(props.running); };
  return (
    <section class="dl-going">
      <div class="head">
        <h2>{count() ? "Downloading" : "Not finished"}</h2>
        <Show when={count() > 1}><button class="btn small" onClick={() => void stopAll()}>Stop all {count()}</button></Show>
      </div>
      <Show when={props.running}>{(d) => <Running d={d()} m={props.m} />}</Show>
      <Show when={props.waiting.length}>
        <ol class="queue">
          <For each={some()}>{(d, i) => (
            <Line d={d} lead={<span class="place num">{i() + 1}</span>} text={i() ? "" : "Next"}>
              <button class="tool" aria-label={`Stop ${nameOf(d.title)}, episode ${d.ep}`} title="Stop" onClick={() => void stop(d)}><CloseIcon /></button>
            </Line>
          )}</For>
        </ol>
        <Show when={props.waiting.length > FEW + 1}><button class="btn small rest" onClick={() => setAll(!all())}>{all() ? "Show fewer" : `Show all ${props.waiting.length} waiting`}</button></Show>
      </Show>
      <Show when={props.failed.length}>
        <ul class="queue">
          <For each={props.failed}>{(d) => (
            <Line d={d} lead={<span class="place bad"><DownFailIcon /></span>} text={progressText(d)}>
              <button class="btn small" onClick={() => void again(d)}><RetryIcon />Try again</button>
              <button class="tool" aria-label={`Remove ${nameOf(d.title)}, episode ${d.ep} from the list`} title="Remove from the list" onClick={() => void stop(d)}><CloseIcon /></button>
            </Line>
          )}</For>
        </ul>
      </Show>
    </section>
  );
}

function Line(props: { d: Download; lead: JSX.Element; text: string; children: JSX.Element }) {
  return (
    <li class="line">
      {props.lead}
      <a class="who" href={`/title/${props.d.id}`} data-nav><Pic src={props.d.cover} title={props.d.title} sizes="32px" /><b>{nameOf(props.d.title)}</b></a>
      <span class="both"><span class="num">{episode(props.d)}</span><span class="why">{props.text}</span></span>
      <span class="acts">{props.children}</span>
    </li>
  );
}

/** The one that is coming in now. */
function Running(props: { d: Download; m?: Media }) {
  const d = () => props.d;
  const about = createMemo(() => {
    const m = props.m;
    const e = m?.eps.find((x) => x.n === d().ep);
    const v = visible(e, stageOf(m?.progress.find((p) => p.ep === d().ep)), settings().hideSpoilers);
    return { title: v.title, picture: v.still ?? m?.banner };
  });
  const pct = () => (d().state === "downloading" ? d().pct : null);
  return (
    <div class="now panel">
      <a class="face quoted" href={`/title/${d().id}`} aria-label={nameOf(d().title)} tabindex="-1">
        <Show when={about().picture} fallback={<span class="soft"><img src={d().cover} alt="" /><Pic src={d().cover} title={d().title} sizes="120px" /></span>}>{(src) => <Pic wide src={src()} color={props.m?.color} title={d().title} />}</Show>
      </a>
      <div class="tell">
        <h3><a href={`/title/${d().id}`} data-nav>{nameOf(d().title)}</a></h3>
        <p class="which">{episode(d())}{about().title ? `, ${about().title}` : ""}</p>
        <div class="how">
          <Show when={pct() !== null} fallback={<b class="word">{d().state === "downloading" ? "Starting" : "Finding the video"}</b>}><b class="num">{Math.round(pct()!)}<small>%</small></b></Show>
          <span class="num">{d().pct === 100 || d().held ? progressText(d()) : [d().speed, d().eta && `${d().eta} left`].filter(Boolean).join(", ")}</span>
          <button class="btn small" onClick={() => void stop(d())}><StopIcon />Stop</button>
        </div>
        <span class="prog" role="progressbar" aria-label={`Downloading ${nameOf(d().title)}, episode ${d().ep}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct() === null ? undefined : Math.round(pct()!)}><i style={{ "--at": (pct() ?? 0) / 100 }} /></span>
      </div>
    </div>
  );
}

/* ---------- finished ---------- */
function Group(props: { list: Download[]; open: (m: Open) => void; more: () => void }) {
  const list = createMemo(() => [...props.list].sort(byEp));
  const first = () => list()[0];
  const here = () => list().filter(isHere);
  const bytes = () => here().reduce((n, d) => n + (d.bytes ?? 0), 0);
  /** All of them, told once. */
  const eraseAll = async () => {
    const all = list();
    const name = nameOf(all[0].title);
    try {
      for (const d of all) { await api.removeDownload(d.key, isHere(d)); downloadsQ.patch("", (l) => l.filter((x) => x.key !== d.key)); }
      toast(`${plural(all.length, "episode")} of ${name} ${all.length === 1 ? "was" : "were"} deleted.`);
    } catch (e) { say(e); downloadsQ.stale(); }
  };
  const choices = (): Choice[] => [
    { label: "Download more", icon: DownIcon, run: props.more },
    ...(here().length && desk ? [{ label: REVEAL, icon: FolderIcon, run: () => void reveal(here()[0]) }] : []),
    { label: "Delete all of them", icon: TrashIcon, bad: true, rule: true, sure: `Delete ${plural(list().length, "episode")} for good`, run: () => void eraseAll() },
  ];
  const one = (d: Download): Choice[] => isHere(d)
    ? [
      { label: "Play", icon: PlayIcon, run: () => void navigate(playPath(d)) },
      { label: REVEAL, icon: RevealIcon, run: () => void reveal(d) },
      { label: "Delete the file", icon: TrashIcon, bad: true, rule: true, sure: "Delete it for good", run: () => void erase(d) },
    ]
    : [
      { label: "Download again", icon: DownIcon, run: () => void download({ id: d.id, title: d.title }, [d.ep], d.mode) },
      { label: "Remove from the list", icon: CloseIcon, run: () => void stop(d) },
    ];
  return (
    <Show when={first()}>
      <article class="dl-show">
        <a class="quoted cover" href={`/title/${first().id}`} tabindex="-1" aria-hidden="true"><span class="q"><Pic src={first().cover} title={first().title} morph={`cover:${first().id}`} sizes="84px" /></span></a>
        <header>
          <div><h3><a href={`/title/${first().id}`} data-nav>{nameOf(first().title)}</a></h3><p class="num">{[plural(list().length, "episode"), bytes() && size(bytes())].filter(Boolean).join(", ")}</p></div>
          <button class="tool" aria-label={`More for ${nameOf(first().title)}`} title="More" aria-haspopup="menu" onClick={(e) => props.open({ label: nameOf(first().title), el: e.currentTarget, items: choices() })}><MoreIcon /></button>
        </header>
        <ol>
          <For each={list()}>{(d) => {
            let dots!: HTMLButtonElement;
            const open = (at?: { x: number; y: number }) => props.open({ label: `${nameOf(d.title)}, episode ${d.ep}`, el: dots, at, items: one(d) });
            return (
              <li classList={{ gone: !isHere(d) }} onContextMenu={(e) => { e.preventDefault(); open({ x: e.clientX, y: e.clientY }); }}>
                <Show when={isHere(d)} fallback={<><span class="file"><b>{episode(d)}</b><span>The file is gone</span></span><button class="tool" aria-label={`Download episode ${d.ep} again`} title="Download again" onClick={() => one(d)[0].run()}><DownIcon /></button></>}>
                  <a class="file" href={playPath(d)} data-nav aria-label={`Play episode ${d.ep}${d.mode === "dub" ? ", dub" : ""}`}><PlayIcon /><b>{episode(d)}</b><Show when={d.bytes}><span class="num">{size(d.bytes!)}</span></Show></a>
                </Show>
                <button ref={dots} class="tool" aria-label={`More for episode ${d.ep}`} title="More" aria-haspopup="menu" onClick={() => open()}><MoreIcon /></button>
              </li>
            );
          }}</For>
        </ol>
      </article>
    </Show>
  );
}

/* ---------- nothing finished yet ---------- */
/** What is being watched, one press away. It stays until the first file is here, so several can be taken. */
function First(props: { bare: boolean }) {
  const home = homeQ.use();
  const resume = () => (home.data()?.resume ?? []).slice(0, 6);
  const row = (r: Resume) => (
    <li class="line">
      <a class="who" href={`/title/${r.card.id}`} data-nav><Pic src={r.card.coverSmall} color={r.card.color} title={r.card.title} sizes="44px" /><span><b>{nameOf(r.card.title)}</b><span>{r.card.format === "MOVIE" ? "Film" : `Episode ${r.ep}`}</span></span></a>
      <span class="acts"><DownloadButton show={r.card} ep={r.ep} mode={r.mode} text class="btn small" /></span>
    </li>
  );
  return (
    <Show when={resume().length} fallback={<Show when={props.bare}><section><Suggest /></section></Show>}>
      <section class="dl-first"><div class="head"><h2>{guest ? "Get the next one ready" : "Take the next one with you"}</h2></div><ul class="queue">{resume().map(row)}</ul></section>
    </Show>
  );
}

function Bones() {
  return (
    <section class="dl-here wait" aria-busy="true">
      <div class="head"><span class="bone" style="height:28px;width:150px" /></div>
      {[0, 1].map(() => <div class="dl-show"><span class="bone cover pic poster" /><header><div><span class="bone" style="height:20px;width:220px" /><span class="bone" style="height:13px;width:130px;margin-top:8px" /></div></header><ol>{[0, 1, 2, 3].map(() => <li><span class="bone file" /></li>)}</ol></div>)}
    </section>
  );
}
