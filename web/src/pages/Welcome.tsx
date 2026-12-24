import { createEffect, createSignal, For, Show } from "solid-js";
import { mediaQ, searchQ } from "../lib/data";
import { now } from "../lib/layout";
import { watchPath } from "../lib/queue";
import { nameOf, setRoom, setSettings, settings } from "../lib/state";
import type { Color, Mode, Title } from "../lib/types";
import { Failed, Pic, Play, PosterBones, Posters } from "../ui/bits";
import Say from "../ui/Say";
import { Side } from "./Home";
import "./welcome.css";

interface Start { id: number; title: Title; color: Color; say: string; film?: boolean; cover: string; banner: string }
const show = (id: number, main: string, romaji: string, native: string, hue: number, tint: number, cover: string, banner: string, say: string, film?: boolean): Start =>
  ({ id, title: { main, romaji, native }, color: { hue, tint }, cover: `/bx${id}-${cover}.jpg`, banner: `/banner/${id}-${banner}.jpg`, say, film });
/**
 * Six good ones to begin with, each from its first episode and none a second season. They are written down here,
 * so the first screen needs no answer from anybody. The words give away nothing past the first episode.
 */
const STARTS = [
  show(153518, "Delicious in Dungeon", "Dungeon Meshi", "ダンジョン飯", 49, 1, "IVXPDY5ph3kO", "7uRvV7SLqmHV", "Deep in a dungeon with no money and no food, a party of adventurers starts to cook what it fights. Funny, warm, and it will make you hungry."),
  show(140960, "SPY x FAMILY", "SPY×FAMILY", "", 196, 0.34, "Kb6R5nYQfjmP", "Z7xSvkRxHKfj", "A spy has one week to find a wife and a child. All three of them have a secret, and only the little one knows them all."),
  show(154587, "Frieren: Beyond Journey’s End", "Sousou no Frieren", "葬送のフリーレン", 136, 0.99, "qQTzQnEJJ3oB", "ivXNJ23SM1xB", "The quest is over and the heroes go home. One of them is an elf with a thousand years ahead of her, and for her it only begins there."),
  show(5114, "Fullmetal Alchemist: Brotherhood", "Hagane no Renkinjutsushi: FULLMETAL ALCHEMIST", "鋼の錬金術師", 84, 0.64, "nSWCgQlmOMtj", "q0V5URebphSG", "Two brothers broke the one rule of alchemy and paid for it. Now they cross a whole country to put it right."),
  show(161645, "The Apothecary Diaries", "Kusuriya no Hitorigoto", "薬屋のひとりごと", 41, 1, "QLbzHXiYRgV2", "oqzTZYIvviWI", "An apothecary ends up as a maid at the emperor’s court and hopes nobody will notice her. She likes poisons too much for that to work."),
  { ...show(21519, "Your Name.", "Kimi no Na wa.", "君の名は。", 238, 1, "SUo3ZQuCbYhJ", "1ayMXgNlmByb", "A boy in Tokyo and a girl in the mountains keep waking up as each other. One film, one evening.", true), cover: "/bx21519-SUo3ZQuCbYhJ.png" },
];
const ART = "https://s4.anilist.co/file/anilistcdn/media/anime";
const VOICES: [Mode, string, string][] = [["sub", "Sub", "Japanese voices, English subtitles"], ["dub", "Dub", "English voices. Not every show has them"]];
const greeting = () => { const h = new Date(now() * 1000).getHours(); return `Good ${h < 5 || h >= 18 ? "evening" : h < 12 ? "morning" : "afternoon"}.\nWhat are we watching?`; };

/** Home before anything was watched. */
export default function Welcome() {
  const [at, setAt] = createSignal(0);
  const cur = () => STARTS[at()];
  createEffect(() => setRoom(cur().color));
  /** Banners asked for so far, those that have arrived, and the one on screen. The old one stays until the new one is here. */
  const [asked, setAsked] = createSignal([0]);
  const ask = (i: number) => setAsked((l) => (l.includes(i) ? l : [...l, i]));
  const [here, setHere] = createSignal<number[]>([]);
  const [up, setUp] = createSignal(0);
  createEffect(() => { ask(at()); if (here().includes(at())) setUp(at()); });
  const arrived = (i: number) => { setHere((l) => [...l, i]); if (i === at() && i + 1 < STARTS.length) ask(i + 1); };

  /** AniList has given this one a new picture since: then its page knows it. */
  const Banner = (p: { i: number }) => {
    const [lost, setLost] = createSignal(false);
    const media = mediaQ.use(() => (lost() ? STARTS[p.i].id : undefined));
    const src = () => (lost() ? media.data()?.banner : ART + STARTS[p.i].banner);
    return <Show when={src()}>{(s) => <img classList={{ up: up() === p.i }} src={s()} alt="" fetchpriority={p.i ? "low" : "high"} onLoad={() => arrived(p.i)} onError={() => { if (lost()) arrived(p.i); else setLost(true); }} />}</Show>;
  };
  const popular = searchQ.use(() => "sort=popular");
  return (
    <>
      <div class="paused welcome night">
        <div class="still" data-morph={`still:${cur().id}`} style={{ "--h": cur().color.hue, "--t": cur().color.tint }}>
          <For each={asked()}>{(i) => <Banner i={i} />}</For>
          <Side title={cur().title} />
        </div>
        <div class="lead">
          <Say text={greeting()} />
          {/* All of them lie on one place, so nothing moves when another one is chosen. */}
          <div class="pile">
            <For each={STARTS}>{(s, i) => <div inert={i() !== at()}><h1>{nameOf(s.title)}</h1><p>{s.say}</p></div>}</For>
          </div>
          <div class="acts">
            <a class="go" href={watchPath({ id: cur().id, ep: "1", mode: settings().mode })} data-nav><Play />{cur().film ? "Play the film" : "Play episode 1"}</a>
            <a class="btn" href={`/title/${cur().id}`} data-nav>More about it</a>
          </div>
          <div class="voices">
            <div class="seg small" role="group" aria-label="Sub or dub">
              <For each={VOICES}>{([mode, name]) => <button aria-pressed={settings().mode === mode} data-nav onClick={() => setSettings({ mode })}>{name}</button>}</For>
            </div>
            <span aria-live="polite">{VOICES.find(([m]) => m === settings().mode)![2]}</span>
          </div>
        </div>
        <div class="starts">
          <h2>A few good ones to start with</h2>
          <div role="group" aria-label="A few good ones to start with">
            <For each={STARTS}>{(s, i) => (
              <button class="quoted" data-nav aria-pressed={i() === at()} aria-label={nameOf(s.title)} title={nameOf(s.title)} onClick={() => setAt(i())}
                onPointerEnter={() => ask(i())} onFocus={(e) => { if (e.currentTarget.matches(":focus-visible")) setAt(i()); }}>
                <span class="q" classList={{ on: i() === at() }}><Pic src={`${ART}/cover/medium${s.cover}`} color={s.color} morph={`cover:${s.id}`} eager /></span>
              </button>
            )}</For>
          </div>
          <a class="quiet" href="/library?import" data-nav>Already keep a list on AniList? Bring it in</a>
        </div>
      </div>
      <section>
        <div class="head"><h2>Most popular</h2><a class="quiet" href="/browse?sort=popular">See all</a></div>
        <Show when={popular.data()} fallback={<Show when={popular.error()} fallback={<PosterBones />}>{(e) => <Failed error={e()} retry={popular.refetch} />}</Show>}>{(d) => <Posters items={d().items} rows={1} />}</Show>
      </section>
    </>
  );
}
