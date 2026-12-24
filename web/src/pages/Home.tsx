import { createEffect, createMemo, createSignal, For, onCleanup, onMount, Show, untrack, type JSX } from "solid-js";
import { homeQ, mediaQ } from "../lib/data";
import { airings, frames, narrow, now } from "../lib/layout";
import { keepReady } from "../lib/handoff";
import { dropFrame, frame } from "../lib/leftoff";
import { resumePicture, resumeTitle } from "../lib/spoilers";
import { nameOf, setRoom, settings, sideName } from "../lib/state";
import { agoIn, clockTime, count, length, mediaTime, until } from "../lib/time";
import { watchAll, watchPath, type QueueItem } from "../lib/queue";
import { LONGEST, nudge, plan, SHORTEST, type Slot } from "../lib/tonight";
import type { Airing, Card, Resume } from "../lib/types";
import { amount, Failed, FrameCard, Pic, Play, PosterBones, Posters } from "../ui/bits";
import DownloadButton from "../ui/DownloadButton";
import { BackIcon, ForwardIcon, RowsIcon } from "../ui/icons";
import Ribbon from "../ui/Ribbon";
import Say from "../ui/Say";
import "./home.css";

export default function Home() {
  const home = homeQ.use();
  const rest = () => home.data()?.resume.slice(1) ?? [];
  /** One row of what else is being watched, two on a phone. */
  const room = () => frames() * (narrow() ? 2 : 1);
  /** A few are drawn larger instead of leaving half the row empty. */
  const cols = () => Math.min(frames(), Math.max(rest().length, Math.ceil(frames() * 0.65)));
  return (
    <main id="main" tabindex="-1" class="home" classList={{ bleed: !!home.data() || !home.error() }}>
      <Show when={home.data()} fallback={<Show when={home.error()} fallback={<Bones />}>{(e) => <section><Failed error={e()} retry={home.refetch} /></section>}</Show>}>
        {(h) => (
          <>
            <Show when={h().resume[0]} fallback={<FirstStage card={(h().shelves.find((s) => s.id === "trending") ?? h().shelves[0])?.items[0]} />}>
              {(r) => <Stage r={r()} />}
            </Show>
            <Show when={rest().length}>
              <section>
                <div class="head"><h2>Keep watching</h2><Show when={rest().length > room()}><a class="quiet" href="/library">All of them</a></Show></div>
                <div class="frames" style={{ "--cols": cols() }}><For each={rest().slice(0, room())}>{(r) => <Kept r={r} />}</For></div>
              </section>
            </Show>
            <Show when={h().today.length}><Today items={gather(h().today)} /></Show>
            <Show when={h().resume.length}><Tonight resume={h().resume} /></Show>
            <For each={h().shelves}>{(s, i) => (
              <Show when={s.items.length}>
                <section>
                  <div class="head"><h2>{s.title}</h2><a class="quiet" href={`/browse?${s.query}`}>See all</a></div>
                  <Posters items={s.items} rows={i() === 0 || narrow() ? 2 : 1} />
                </section>
              </Show>
            )}</For>
          </>
        )}
      </Show>
    </main>
  );
}

const watch = (r: Resume) => watchPath({ id: r.card.id, ep: r.ep, mode: r.mode });
/** How far through, 0 to 1. */
const through = (r: Resume) => (r.dur ? Math.min(1, r.pos / r.dur) : 0);
const left = (r: Resume) => (r.dur ? `, ${Math.max(1, Math.round((r.dur - r.pos) / 60))} min left` : "");
const picture = (r: Resume) => resumePicture(r, settings().hideSpoilers);
const tinted = (c?: Card) => ({ "--h": c?.color.hue, "--t": c?.color.tint });

/* ---------- the paused player ---------- */
/**
 * The picture of the stage. A captured frame always fills it, and so does other art up to twice its size.
 * Past that, or with nothing but a poster, it stands sharp at the right on a dark blur of itself.
 */
function Art(props: { src?: string; kind: Resume["stillKind"]; card: Card; onLoad?: (src: string) => void }) {
  const [lost, setLost] = createSignal<string>();
  const [poor, setPoor] = createSignal<string>();
  const cover = () => props.kind === "cover" || !props.src || lost() === props.src;
  const src = () => (cover() ? props.card.cover : props.src);
  const small = () => cover() || poor() === src();
  const loaded = (el: HTMLImageElement) => {
    const s = el.getAttribute("src")!;
    if (props.kind !== "frame" && Math.max(el.clientWidth / el.naturalWidth, el.clientHeight / el.naturalHeight) > 2) setPoor(s);
    props.onLoad?.(s);
  };
  return (
    <>
      <Show when={src()}>{(s) => <img classList={{ blur: small() }} src={s()} alt="" fetchpriority="high" onLoad={(e) => loaded(e.currentTarget)} onError={() => setLost(s())} />}</Show>
      <Show when={small() && src()}>
        <span class="sharp" classList={{ wide: !cover() && props.kind !== "banner" }}><Pic src={cover() || props.kind === "banner" ? props.card.cover : src()} wide={!cover() && props.kind !== "banner"} color={props.card.color} morph={`cover:${props.card.id}`} sizes="300px" eager /></span>
      </Show>
    </>
  );
}

/** The native name down the side: only when it is Japanese, so it never says the name twice. */
const Side = (props: { card: Card }) => <Show when={/[\u3040-\u30ff\u3400-\u9fff]/.test(props.card.title.native) && props.card.title.native !== nameOf(props.card.title)}><span class="tate" lang="ja">{sideName(props.card.title)}</span></Show>;

/** What is written on the stage: a line in the voice, the name, one line of facts, what can be done. */
function Lead(props: { say?: string; name: string; href?: string; facts: string; children: JSX.Element }) {
  // Two lines at most: a long one is set smaller and wider. Its own breaks were made for the middle of a picture.
  const say = () => props.say?.replace(/\s*\n\s*/g, " ");
  return (
    <div class="lead">
      <Show when={say()}>{(t) => <Say text={t()} class={t().length > 46 ? "long" : undefined} />}</Show>
      <h1 classList={{ long: props.name.length > 34 }}><Show when={props.href} fallback={props.name}><a href={props.href}>{props.name}</a></Show></h1>
      <p>{props.facts}</p>
      <div class="acts">{props.children}</div>
    </div>
  );
}

function Stage(props: { r: Resume }) {
  const r = () => props.r;
  const paused = () => r().kind === "paused";
  createEffect(() => setRoom(r().card.color));
  /** The picture the player stopped on, until the server's copy of it is here. */
  const mine = () => { const f = frame(); return f?.id === r().card.id && f.ep === r().ep && paused() ? f : undefined; };
  const was = untrack(() => picture(r()).src);
  onCleanup(dropFrame);
  keepReady(() => ({ id: r().card.id, ep: r().ep, mode: r().mode }), 1000);
  const facts = () => {
    const t = resumeTitle(r(), settings().hideSpoilers);
    const what = (r().card.format === "MOVIE" ? "Film" : `Episode ${r().ep}`) + (t ? `, ${t}` : "");
    const m = r().card.minutes;
    return `${what}${/[.!?…]$/.test(what) ? "" : "."} ${paused() ? `You stopped here ${agoIn(r().at, now())}${left(r())}.` : `${m ? `${length(m)} long. ` : ""}You last watched ${agoIn(r().at, now())}.`}`;
  };
  const kind = () => (picture(r()).cover ? "cover" : r().stillKind);
  return (
    <div class="paused night" classList={{ lined: paused() && !!r().ribbon }}>
      <a class="still" href={watch(r())} tabindex={-1} aria-hidden="true" data-morph={`still:${r().card.id}`} style={tinted(r().card)}>
        <Art src={picture(r()).src} kind={kind()} card={r().card} onLoad={(s) => { if (s !== was) dropFrame(); }} />
        <Show when={mine()}>{(f) => f().canvas}</Show>
        <Side card={r().card} />
      </a>
      <Lead say={r().line} name={nameOf(r().card.title)} href={`/title/${r().card.id}`} facts={facts()}>
        <a class="go" href={watch(r())} data-nav><Play />{paused() ? <>Resume <span class="num">{mediaTime(r().pos)}</span></> : <>Play episode {r().ep}</>}</a>
        <a class="btn" href={`/title/${r().card.id}`} title="Episodes" aria-label="Episodes" data-nav><RowsIcon /><span class="w">Episodes</span></a>
        <DownloadButton show={r().card} ep={r().ep} mode={r().mode} film={r().card.format === "MOVIE"} class="btn sq" />
      </Lead>
      <Show when={paused()}>
        <Show when={r().ribbon} fallback={<Show when={through(r())}>{(at) => <span class="prog"><i style={{ "--at": at() }} /></span>}</Show>}>{(d) => <Ribbon data={d()} pos={through(r())} size="big" animate />}</Show>
      </Show>
    </div>
  );
}

/** Nothing paused: the show most people are watching takes the stage. */
function FirstStage(props: { card?: Card }) {
  const media = mediaQ.use(() => props.card?.id);
  createEffect(() => setRoom(props.card?.color));
  const known = () => !!media.data() || !!media.error();
  const Import = () => <a class="btn ask-list" href="/library?import" data-nav><span>Already have a list?</span>Import it from AniList</a>;
  return (
    <div class="paused night" classList={{ bare: !props.card }}>
      <Show when={props.card} fallback={<Lead say="Nothing paused yet. Pick something." name="Start with a search" facts="New and popular shows appear here when AniList answers."><a class="go plain" href="/browse" data-nav>Browse everything</a><Import /></Lead>}>
        {(c) => (
          <>
            <div class="still" style={tinted(c())}><Show when={known()}><Art src={media.data()?.banner} kind="banner" card={c()} /></Show><Side card={c()} /></div>
            <Lead say="Nothing paused yet. Pick something." name={nameOf(c().title)} href={`/title/${c().id}`} facts={`${amount(c())}${c().genres.length ? `. ${c().genres.slice(0, 3).join(", ")}` : ""}.`}>
              <a class="go plain" href={`/title/${c().id}`} data-nav>See the episodes</a>
              <Import />
            </Lead>
          </>
        )}
      </Show>
    </div>
  );
}

function Bones() {
  return (
    <div class="wait" aria-busy="true">
      <div class="paused night lined"><div class="lead"><span class="bone" style="width:min(520px,80%);height:clamp(38px,4.6vw,64px)" /><span class="bone" style="width:min(380px,64%);height:16px;margin-top:16px" /><div class="acts"><span class="bone" style="width:160px;height:46px" /></div></div></div>
      <section><div class="head"><h2>Keep watching</h2></div><div class="frames" style={{ "--cols": frames() }}><For each={Array.from({ length: frames() })}>{() => <div><span class="bone" style="aspect-ratio:16/9" /><span class="bone" style="height:14px;margin-top:14px;width:70%" /><span class="bone" style="height:12px;margin-top:9px;width:44%" /></div>}</For></div></section>
      <section><div class="head"><h2>Popular this season</h2></div><PosterBones rows={2} /></section>
    </div>
  );
}

function Kept(props: { r: Resume }) {
  const r = () => props.r;
  return (
    <FrameCard href={watch(r())} src={picture(r()).src} color={r().card.color} title={r().card.title} at={r().kind === "paused" ? through(r()) : undefined}
      sub={`${r().card.format === "MOVIE" ? "Film" : `Episode ${r().ep}`}${r().kind === "paused" ? left(r()) : " is next"}`} page={`/title/${r().card.id}`} morph={`still:${r().card.id}`}>
      <DownloadButton show={r().card} ep={r().ep} mode={r().mode} film={r().card.format === "MOVIE"} />
    </FrameCard>
  );
}

/* ---------- out today ---------- */
/** What is out stands apart from what is still to come, each in the order of the clock. */
function Today(props: { items: Batch[] }) {
  let box!: HTMLDivElement;
  const out = () => props.items.filter((a) => a.at <= now());
  const later = () => props.items.filter((a) => a.at > now());
  const cols = () => Math.min(airings(), Math.max(props.items.length, 4));
  const more = () => props.items.length > cols();
  const turn = (dir: number) => box.scrollBy({ left: dir * box.clientWidth * 0.9, behavior: "smooth" });
  // Opens where the day is: the last one that is out, then what comes next.
  onMount(() => requestAnimationFrame(() => {
    const next = box?.querySelector<HTMLElement>(".later");
    const last = box?.querySelector<HTMLElement>(".since li:last-child");
    if (next && last && box.scrollWidth > box.clientWidth) box.scrollLeft = last.offsetLeft;
  }));
  const Part = (p: { items: Batch[]; class: string; name: string }) => <Show when={p.items.length}><div class={p.class}><h3>{p.name}</h3><ol><For each={p.items}>{(a) => <li><Air a={a} mine={isMine(a.card)} soon={a.at === later()[0]?.at} /></li>}</For></ol></div></Show>;
  return (
    <section class="today">
      <div class="head"><h2>Out today</h2>
        <span class="headlinks"><Show when={more()}><button class="tool" aria-label="Earlier" title="Earlier" onClick={() => turn(-1)}><BackIcon /></button><button class="tool" aria-label="Later" title="Later" onClick={() => turn(1)}><ForwardIcon /></button></Show><a class="quiet" href="/week">Whole week</a></span>
      </div>
      <div class="day-strip" ref={box} style={{ "--cols": cols(), "--apart": out().length && later().length ? "24px" : undefined }}><Part items={out()} class="since" name="Out now" /><Part items={later()} class="later" name="Still to come" /></div>
    </section>
  );
}
export const isMine = (c: Card) => !!c.entry && c.entry.status !== "dropped";
/** Episodes of one show released in one go share a place: "Episodes 1 to 3". */
export type Batch = Airing & { last?: number };
export function gather(items: Airing[]): Batch[] {
  const out: Batch[] = [];
  for (const a of items) {
    const same = out.find((o) => o.at === a.at && o.card.id === a.card.id);
    if (same) { same.last = Math.max(same.last ?? same.ep, a.ep); same.ep = Math.min(same.ep, a.ep); } else out.push({ ...a });
  }
  return out;
}
/** One release. `mine`: it is on the list. `soon`: worth saying how long until then. */
export function Air(props: { a: Batch; mine?: boolean; soon?: boolean }) {
  const a = () => props.a;
  const past = () => a().at <= now();
  const what = () => (a().card.format === "MOVIE" ? "Film" : a().last ? `Episodes ${a().ep} to ${a().last}` : `Episode ${a().ep}`);
  return (
    <a class="air" classList={{ past: past(), mine: props.mine }} href={`/title/${a().card.id}`} title={nameOf(a().card.title)} data-nav>
      <Pic src={a().card.coverSmall || a().card.cover} color={a().card.color} morph={`cover:${a().card.id}`} sizes="60px" />
      <span class="what"><span class="at"><time datetime={new Date(a().at * 1000).toISOString()}>{clockTime(a().at)}</time><Show when={props.soon && !past()}><em>{until(a().at, now())}</em></Show></span><b>{nameOf(a().card.title)}</b><span>{what()}</span></span>
    </a>
  );
}

/* ---------- tonight ---------- */
const saved = Number(localStorage.getItem("serifu.tonight"));
const [budget, putBudget] = createSignal(saved >= SHORTEST && saved <= LONGEST ? saved : 90);
const setBudget = (m: number) => { const v = Math.max(SHORTEST, Math.min(LONGEST, Math.round(m))); putBudget(v); localStorage.setItem("serifu.tonight", String(v)); };

function Tonight(props: { resume: Resume[] }) {
  const pace = () => ({ speed: settings().speed, autoSkip: settings().autoSkip });
  const evening = createMemo(() => plan(props.resume, budget(), pace()));
  const queue = createMemo((): QueueItem[] => evening().slots.map((s) => ({ id: s.id, ep: s.ep, mode: s.mode })));
  const n = () => evening().slots.length;
  const done = () => now() + evening().used * 60;
  const when = () => (new Date(now() * 1000).getHours() < 16 && new Date(now() * 1000).getHours() >= 4 ? "today" : "tonight");
  /** The block under the pointer or the focus. A short episode's block is too narrow for its name. */
  const [over, setOver] = createSignal(-1);
  const before = (i: number) => evening().slots.slice(0, i).reduce((m, s) => m + s.min, 0);
  const starts = (i: number) => clockTime(now() + before(i) * 60);
  /** Its middle along the strip, 0 to 1. */
  const middle = (i: number) => (before(i) + evening().slots[i]!.min / 2) / budget();
  const about = (s: Slot, i: number) => `Episode ${s.ep}${s.from ? ` from ${mediaTime(s.from)}` : ""}, ${length(s.min)}, starts at ${starts(i)}`;
  const step = (dir: 1 | -1) => setBudget(nudge(props.resume, budget(), pace(), dir));
  return (
    <section aria-label="Tonight">
      <div class="tonight panel">
        <div class="askrow">
          <h2 class="ask">
            I have <Drag label="Time you have" now={budget()} min={SHORTEST} max={LONGEST} text={length(budget())} step={(d, big) => setBudget((Math.round(budget() / 5) + d * (big ? 6 : 1)) * 5)} /> {when()}.{" "}
            <Show when={n()} fallback={<>That’s not enough for an episode.</>}>
              That’s {count(n())} {n() === 1 ? "episode" : "episodes"}, done by <Drag label="When you will be done" now={Math.round(evening().used)} min={SHORTEST} max={LONGEST} text={clockTime(done())} step={(d) => step(d)} slow />.
            </Show>
          </h2>
          <Show when={n()} fallback={<button class="btn small" onClick={() => step(1)}>Make it {length(nudge(props.resume, budget(), pace(), 1))}</button>}><a class="go small" href={watchAll(queue())} data-nav><Play />Start</a></Show>
        </div>
        <Show when={n()}>
          <ol class="fit">
            <For each={evening().slots}>{(s, i) => (
              <li style={{ "flex-grow": s.min, ...tinted(s.resume.card) }}>
                <a class="night" href={watchAll(queue().slice(i()))} data-nav aria-label={`${nameOf(s.resume.card.title)}, ${about(s, i())}`}
                  onPointerEnter={(e) => { if (e.pointerType !== "touch") setOver(i()); }} onPointerLeave={() => setOver(-1)} onFocus={(e) => { if (e.currentTarget.matches(":focus-visible")) setOver(i()); }} onBlur={() => setOver(-1)}>
                  <Pic src={s.resume.card.coverSmall || s.resume.card.cover} color={s.resume.card.color} sizes="60px" />
                  <span class="what"><b>{nameOf(s.resume.card.title)}</b><span><i>Episode </i>{s.ep}<Show when={s.from}><i> from {mediaTime(s.from)}</i></Show></span></span>
                </a>
                <time>{starts(i())}</time>
              </li>
            )}</For>
            <Show when={evening().spare >= 1}><li class="rest" style={{ "flex-grow": evening().spare }}><span title={`${length(evening().spare)} left over`}><i>{length(evening().spare)} left over</i></span><time>{clockTime(done())}</time></li></Show>
          </ol>
          <Show when={evening().slots[over()]}>{(s) => <p class="fitread" aria-hidden="true" style={{ "--at": middle(over()) }}><b>{nameOf(s().resume.card.title)}</b>{about(s(), over())}</p>}</Show>
        </Show>
      </div>
    </section>
  );
}

/** An underlined value you can drag sideways, change with the arrow keys, or press at either end. */
function Drag(props: { label: string; now: number; min: number; max: number; text: string; step: (dir: 1 | -1, big?: boolean) => void; slow?: boolean }) {
  let last = 0;
  let went = false;
  const [held, setHeld] = createSignal(false);
  const per = () => (props.slow ? 34 : 9);
  return (
    <span role="slider" tabindex="0" class="drag" classList={{ held: held() }} aria-label={props.label} aria-valuemin={props.min} aria-valuemax={props.max} aria-valuenow={props.now} aria-valuetext={props.text}
      onKeyDown={(e) => {
        const d = e.key === "ArrowRight" || e.key === "ArrowUp" ? 1 : e.key === "ArrowLeft" || e.key === "ArrowDown" ? -1 : 0;
        const big = e.key === "PageUp" ? 1 : e.key === "PageDown" ? -1 : 0;
        if (e.key === "Enter") { document.querySelector<HTMLAnchorElement>(".askrow .go")?.click(); return; }
        if (!d && !big) return;
        e.preventDefault();
        props.step((d || big) as 1 | -1, !!big || e.shiftKey);
      }}
      onPointerDown={(e) => { if (e.button) return; e.currentTarget.setPointerCapture(e.pointerId); last = e.clientX; went = false; setHeld(true); }}
      onPointerMove={(e) => {
        if (!held()) return;
        const moved = Math.trunc((e.clientX - last) / per());
        if (!moved) return;
        went = true;
        last += moved * per();
        for (let i = 0; i < Math.min(12, Math.abs(moved)); i++) props.step(Math.sign(moved) as 1 | -1);
      }}
      onPointerUp={(e) => {
        // A press on one of the arrows, without a drag.
        const r = e.currentTarget.getBoundingClientRect();
        if (held() && !went) { if (e.clientX < r.left + 24) props.step(-1); else if (e.clientX > r.right - 24) props.step(1); }
      }}
      onLostPointerCapture={() => setHeld(false)}
    >{props.text}</span>
  );
}
