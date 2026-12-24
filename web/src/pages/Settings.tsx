import { createEffect, createSignal, For, Match, on as follow, onCleanup, onMount, Show, Switch as Either, type JSX } from "solid-js";
import { openShortcuts } from "../App";
import { api, asFailure } from "../lib/api";
import { inApp, tell } from "../lib/app";
import { homeQ } from "../lib/data";
import { now } from "../lib/layout";
import { useRoute } from "../lib/router";
import { resumePicture } from "../lib/spoilers";
import { adoptSettings, demo, doctor, flushSettings, on, setDoctor, setRoom, setSettings, settings, toast, version } from "../lib/state";
import { ago, size } from "../lib/time";
import type { DownloadSpace, Settings as All, Tool } from "../lib/types";
import { Pick } from "../ui/bits";
import { copy } from "../ui/copy";
import { CheckIcon } from "../ui/icons";
import Say from "../ui/Say";
import "./settings.css";

const PARTS: [id: string, name: string][] = [
  ["playback", "Playback"], ["subtitles", "Subtitles"], ["spoilers", "Spoilers"], ["downloads", "Downloads"], ["appearance", "Appearance"], ["tools", "ani-cli and tools"], ["data", "Your data"], ["about", "About"],
];
const wideQ = matchMedia("(min-width: 1001px)");
const [wide, setWide] = createSignal(wideQ.matches);
wideQ.addEventListener("change", () => setWide(wideQ.matches));

const told = (e: unknown) => { const f = asFailure(e); return [f.message, f.hint].filter(Boolean).join(" "); };

export default function Settings() {
  const route = useRoute();
  setRoom();
  const s = settings;
  const players = () => [{ value: "app", label: "Serifu" }, ...(doctor()?.tools ?? []).filter((t) => ["mpv", "iina", "vlc", "syncplay"].includes(t.id)).map((t) => ({ value: t.id, label: t.found ? t.name : `${t.name}, not installed`, disabled: !t.found }))];
  return (
    <main id="main" tabindex="-1" class="settings">
      <header class="pagehead"><h1>Settings</h1><div class="side"><span class="quiet">Changes are saved as you make them</span></div></header>
      <div class="twocol">
        <Contents route={route} />
        <div class="parts">
          <Group id="playback">
            <Row name="Sub or dub" hint="Used unless you pick the other one on a show’s page."><Seg label="Sub or dub" value={s().mode} options={[["sub", "Sub"], ["dub", "Dub"]]} pick={(mode) => setSettings({ mode })} /></Row>
            <Row name="Picture" hint="Automatic follows your connection. The others start there and stay there.">
              <Choice label="Picture" value={s().quality} options={[["auto", "Automatic"], ["best", "Best there is"], ["1080", "1080p"], ["720", "720p"], ["480", "480p"], ["worst", "Smallest"]]} pick={(quality) => setSettings({ quality })} />
            </Row>
            <Row name="Play in" hint="Where an episode opens when you press play."><Pick class="btn small" label="Play in" value={s().player} options={players()} onPick={(v) => setSettings({ player: v as All["player"] })}>{players().find((p) => p.value === s().player)?.label ?? s().player}</Pick></Row>
            <Row name="Speed"><Slide label="Speed" min={0.5} max={3} step={0.05} value={s().speed} text={`${+s().speed.toFixed(2)}×`} set={(speed) => setSettings({ speed })} /></Row>
            <Flip name="Go on to the next episode" hint="After ten seconds, unless you say no." on={s().autoNext} set={(autoNext) => setSettings({ autoNext })} />
            <Row name="Skip without asking" hint="Times come from AniSkip. What is off here gets a button instead." wide>
              <div class="chips" role="group" aria-label="Skip without asking">
                <For each={[["op", "Openings"], ["ed", "Endings"], ["recap", "Recaps"], ["filler", "Filler episodes"]] as const}>{([k, label]) => <button aria-pressed={s().autoSkip[k]} onClick={() => setSettings({ autoSkip: { [k]: !s().autoSkip[k] } })}><Show when={s().autoSkip[k]}><CheckIcon /></Show>{label}</button>}</For>
              </div>
            </Row>
            <Flip name="Night audio" hint="Speech stays clear and loud scenes stay quiet." on={s().nightAudio} set={(nightAudio) => setSettings({ nightAudio })} />
            <Flip name="Find links ahead of time" hint="ani-cli looks for the likely next episode early, so it starts at once." on={s().prefetch} set={(prefetch) => setSettings({ prefetch })} />
          </Group>

          <Group id="subtitles" beside={<Preview />}>
            <Flip name="Show subtitles" on={s().subs.shown} set={(shown) => setSettings({ subs: { shown } })} />
            <Row name="Size"><Slide label="Size" min={0.7} max={1.6} step={0.05} value={s().subs.size} text={`${Math.round(s().subs.size * 100)}%`} set={(size) => setSettings({ subs: { size } })} /></Row>
            <Row name="Height"><Slide label="Height from the bottom" min={0} max={30} step={1} value={s().subs.lift} text={`${s().subs.lift}%`} set={(lift) => setSettings({ subs: { lift } })} /></Row>
            <Row name="Colour"><Seg label="Colour" value={s().subs.color} options={[["yellow", "Yellow"], ["white", "White"]]} pick={(color) => setSettings({ subs: { color } })} /></Row>
            <Row name="Lettering"><Seg label="Lettering" value={s().subs.font} options={[["fansub", "Fansub"], ["interface", "Same as the app"]]} pick={(font) => setSettings({ subs: { font } })} /></Row>
            <Row name="Timing" hint="For files that run early or late. Positive shows lines later."><Slide label="Timing" min={-5} max={5} step={0.1} value={s().subs.delay} text={s().subs.delay ? `${s().subs.delay > 0 ? "+" : "−"}${Math.abs(s().subs.delay).toFixed(1)} s` : "On time"} set={(delay) => setSettings({ subs: { delay: Math.round(delay * 10) / 10 } })} /></Row>
            <Flip name="Signs and lyrics" hint="Translations of writing on screen, at the top of the picture." on={s().subs.signs} set={(signs) => setSettings({ subs: { signs } })} />
          </Group>

          <Group id="spoilers">
            <Flip name="Hide spoilers" hint="Covers titles, pictures and descriptions of episodes you haven’t watched, and lines you haven’t reached." on={s().hideSpoilers} set={(hideSpoilers) => setSettings({ hideSpoilers })} />
            <Flip name="Episode labels" hint="Marks filler and recap episodes. Off, because it gives away what is coming." on={s().episodeLabels} set={(episodeLabels) => setSettings({ episodeLabels })} />
          </Group>

          <Downloads />

          <Group id="appearance">
            <Row name="Theme"><Seg label="Theme" value={s().theme} options={[["system", "Same as this computer"], ["dark", "Dark"], ["light", "Light"]]} pick={(theme) => setSettings({ theme })} /></Row>
            <Row name="Titles" hint="Which name of a show comes first."><Seg label="Titles" value={s().titleLang} options={[["english", "English"], ["romaji", "Romaji"]]} pick={(titleLang) => setSettings({ titleLang })} /></Row>
          </Group>

          <Tools />

          <Group id="data">
            <Flip name="Share history with ani-cli" hint="Episodes you finish here show up in ani-cli’s own history, and the other way round." on={s().syncHistory} set={(syncHistory) => setSettings({ syncHistory })} />
            <Row name="Bring in a list" hint="From any public AniList profile."><a class="btn small" href="/library?import">Import from AniList</a></Row>
          </Group>

          <Group id="about">
            <Row name={`Serifu${version() ? ` ${version()}` : ""}`} hint={`A place to watch with ani-cli.${demo() ? " It is showing the demo library now." : ""}`}><button class="btn small" onClick={openShortcuts}>Keyboard shortcuts</button></Row>
            <p class="fine">Everything Serifu knows about you is in plain files on this computer, and none of it is sent anywhere. Facts about shows come from AniList, episode names from ani.zip, and the times of openings and endings from AniSkip.</p>
          </Group>
        </div>
      </div>
    </main>
  );
}

/* ---------- the list of sections ---------- */
/** Links to the parts of this page. The one being read is marked. */
function Contents(props: { route: ReturnType<typeof useRoute> }) {
  let nav!: HTMLElement;
  const [at, setAt] = createSignal(PARTS[0][0]);
  /** Set by a press. The last sections can't all reach the top, so the page being scrolled there says nothing. */
  let held = false;
  const goTo = (id: string) => {
    const el = document.getElementById(id);
    if (!el || !PARTS.some(([p]) => p === id)) return;
    held = true;
    setAt(id);
    el.scrollIntoView();
  };
  // Also when something else on the page leads here: /settings#tools from a message.
  createEffect(follow(props.route, () => { const id = location.hash.slice(1); if (id) requestAnimationFrame(() => goTo(id)); }));
  onMount(() => {
    const seen = new Set<string>();
    const io = new IntersectionObserver((es) => {
      for (const e of es) if (e.isIntersecting) seen.add(e.target.id); else seen.delete(e.target.id);
      const first = PARTS.find(([p]) => seen.has(p));
      if (first && !held) setAt(first[0]);
    }, { rootMargin: "-120px 0px -55% 0px" });
    for (const [p] of PARTS) io.observe(document.getElementById(p)!);
    const free = () => { held = false; };
    const opt = { passive: true };
    for (const n of ["wheel", "touchmove", "keydown"]) addEventListener(n, free, opt);
    onCleanup(() => { io.disconnect(); for (const n of ["wheel", "touchmove", "keydown"]) removeEventListener(n, free); });
  });
  createEffect(() => { const t = nav.querySelector<HTMLElement>(`[href="#${at()}"]`); if (t && !wide()) nav.scrollTo({ left: t.offsetLeft - (nav.clientWidth - t.offsetWidth) / 2, behavior: "smooth" }); });
  return (
    <nav ref={nav} class="contents" classList={{ tabs: !wide() }} aria-label="Sections">
      <For each={PARTS}>{([id, name]) => <a href={`#${id}`} data-nav aria-current={at() === id ? "true" : undefined} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); history.replaceState(history.state, "", `#${id}`); goTo(id); }}>{name}</a>}</For>
    </nav>
  );
}

/* ---------- parts ---------- */
function Group(props: { id: string; beside?: JSX.Element; children: JSX.Element }) {
  return (
    <section class="group" classList={{ two: props.id === "subtitles" }} id={props.id} aria-labelledby={`${props.id}-h`}>
      <h2 id={`${props.id}-h`}>{PARTS.find(([p]) => p === props.id)![1]}</h2>
      <div class="panel">{props.beside}<div class="rows">{props.children}</div></div>
    </section>
  );
}
const Words = (props: { name: string; hint?: string }) => <span class="words"><span class="name">{props.name}</span><Show when={props.hint}><span class="hint">{props.hint}</span></Show></span>;
function Row(props: { name: string; hint?: string; wide?: boolean; children: JSX.Element }) {
  return <div class="set" classList={{ wide: props.wide }}><Words name={props.name} hint={props.hint} /><div class="ctrl">{props.children}</div></div>;
}
/** A row that is on or off. All of it can be pressed. */
function Flip(props: { name: string; hint?: string; on: boolean; set: (v: boolean) => void }) {
  return <label class="set flip"><Words name={props.name} hint={props.hint} /><input type="checkbox" role="switch" class="switch" aria-label={props.name} checked={props.on} onChange={(e) => props.set(e.currentTarget.checked)} /></label>;
}
let uid = 0;
function Seg<V extends string>(props: { label: string; value: V; options: [V, string][]; pick: (v: V) => void }) {
  const name = `seg${++uid}`;
  return <div class="seg small" role="radiogroup" aria-label={props.label}><For each={props.options}>{([v, label]) => <label><input type="radio" name={name} checked={props.value === v} onChange={() => props.pick(v)} />{label}</label>}</For></div>;
}
function Choice<V extends string>(props: { label: string; value: V; options: [V, string][]; pick: (v: V) => void }) {
  return <Pick class="btn small" label={props.label} value={props.value} options={props.options.map(([value, label]) => ({ value, label }))} onPick={(v) => props.pick(v as V)}>{props.options.find(([v]) => v === props.value)?.[1]}</Pick>;
}
function Slide(props: { label: string; min: number; max: number; step: number; value: number; text: string; set: (v: number) => void }) {
  return (
    <div class="slide">
      <input type="range" aria-label={props.label} aria-valuetext={props.text} min={props.min} max={props.max} step={props.step} value={props.value} style={{ "--at": (props.value - props.min) / (props.max - props.min) }} onInput={(e) => props.set(e.currentTarget.valueAsNumber)} />
      <output>{props.text}</output>
    </div>
  );
}
/** A path that is only saved when asked, and says so when the server refuses it. */
function Path(props: { label: string; value: string; placeholder: string; save: (v: string) => Promise<unknown> }) {
  const [text, setText] = createSignal(props.value);
  const [busy, setBusy] = createSignal(false);
  createEffect(() => setText(props.value));
  const go = async () => {
    setBusy(true);
    try { await props.save(text().trim()); setText(props.value); toast("Saved."); } catch (e) { toast(told(e)); }
    setBusy(false);
  };
  return <form class="path" onSubmit={(e) => { e.preventDefault(); void go(); }}><input class="field" aria-label={props.label} placeholder={props.placeholder} spellcheck={false} autocapitalize="off" value={text()} onInput={(e) => setText(e.currentTarget.value)} /><button class="btn small" disabled={busy() || text().trim() === props.value}>Save</button></form>;
}
/** Saves something the server has to agree to first. What was changed a moment ago goes before it, so its answer has that too. */
const put = async (p: Partial<All>) => { await flushSettings(); adoptSettings(await api.putSettings(p)); };

/* ---------- live preview ---------- */
function Preview() {
  const s = () => settings().subs;
  const home = homeQ.use();
  const r = () => home.data()?.resume.map((x) => resumePicture(x, settings().hideSpoilers)).find((x) => !x.cover);
  return (
    <div class="preview-at">
      <div class="preview night" aria-hidden="true">
        <Show when={r()?.src} fallback={<i class="scene" />}>{(src) => <img src={src()} alt="" />}</Show>
        <Show when={s().shown} fallback={<span class="off">Subtitles are off</span>}>
          <Show when={s().signs}><div class="sign" classList={{ ui: s().font === "interface" }} style={{ "--sub-size": s().size }}><Say text="Lost property office" size="player" /></div></Show>
          <div class="line-at" classList={{ white: s().color === "white", ui: s().font === "interface" }} style={{ "--sub-size": s().size, bottom: `${s().lift}%` }}><Say text={"If we leave the lamp on,\nshe’ll know we meant to come back."} size="player" /></div>
        </Show>
      </div>
    </div>
  );
}

/* ---------- downloads ---------- */
function Downloads() {
  const [space, setSpace] = createSignal<DownloadSpace>();
  createEffect(follow(() => settings().downloadDir, () => void api.downloadSpace().then(setSpace, () => setSpace())));
  const save = (downloadDir: string) => put({ downloadDir });
  // The Mac app asks for a folder itself and answers with an event.
  const chosen = (e: Event) => { const dir = (e as CustomEvent<string | null>).detail; if (dir && dir !== settings().downloadDir) save(dir).then(() => toast("New downloads go there."), (x) => toast(told(x))); };
  addEventListener("serifu:folder", chosen);
  onCleanup(() => removeEventListener("serifu:folder", chosen));
  const dir = () => settings().downloadDir || space()?.dir || "~/Movies/Serifu";
  return (
    <Group id="downloads">
      <Row name="Quality" hint="What one press on a download button takes. Smaller files arrive sooner.">
        <Choice label="Download quality" value={settings().downloadQuality ?? "best"} options={[["best", "Best there is"], ["1080", "1080p"], ["720", "720p"], ["480", "480p"]]} pick={(downloadQuality) => setSettings({ downloadQuality })} />
      </Row>
      <Show when={inApp} fallback={<Row name="Folder" hint="Where new downloads go." wide><Path label="Download folder" value={settings().downloadDir} placeholder={dir()} save={save} /></Row>}>
        <Row name="Folder" hint={dir()}><button class="btn small" onClick={() => tell({ type: "folder", dir: settings().downloadDir })}>Choose…</button></Row>
      </Show>
      <Row name="On this computer" hint={space() ? `${space()!.used ? size(space()!.used) : "Nothing"} downloaded, ${size(space()!.free)} free` : undefined}>
        <a class="btn small" href="/downloads">See downloads</a><button class="btn small" onClick={() => void api.openDownloads().catch((e) => toast(told(e)))}>Open folder</button>
      </Row>
    </Group>
  );
}

/* ---------- ani-cli and friends ---------- */
function Tools() {
  const [busy, setBusy] = createSignal("");
  on("doctor", () => setBusy(""));
  const check = async (what: string, f: () => Promise<unknown>, done: string) => {
    setBusy(what);
    try { await f(); setDoctor(await api.doctor()); toast(done); } catch (e) { toast(told(e), { label: "Try again", run: () => void check(what, f, done) }); }
    setBusy("");
  };
  /** What is needed and isn't here, what is here, and what could be. */
  const rank = (t: Tool) => (t.found ? 1 : t.need === "optional" ? 2 : 0);
  const Get = (p: { t: Tool }) => <Show when={p.t.id === "ani-cli" && p.t.managed}><button class={p.t.found ? "btn small" : "go small"} disabled={!!busy()} onClick={() => void check("install", api.installAniCli, "ani-cli is up to date.")}>{busy() === "install" ? "Getting it…" : p.t.found ? "Update" : "Get ani-cli"}</button></Show>;
  return (
    <Group id="tools">
      <Show when={doctor()} fallback={<p class="fine">Checking what is installed…</p>}>
        {(d) => (
          <>
            <For each={[...d().tools].sort((a, b) => rank(a) - rank(b))}>{(t) => (
              <Either>
                <Match when={t.found}>
                  <div class="set tool-here" title={t.path}><Words name={t.name} hint={t.why} /><div class="ctrl"><span class="here"><CheckIcon />{t.version ?? "Installed"}</span><Get t={t} /></div></div>
                </Match>
                <Match when={!t.found}>
                  <div class="set tool-gone" classList={{ needed: t.need !== "optional" }}>
                    <Words name={t.name} hint={t.why} />
                    <div class="ctrl"><span class="gone">{t.need === "optional" ? "Not installed" : "Missing"}</span><Get t={t} /></div>
                    <Show when={t.install}><div class="get"><code class="cmd">{t.install}</code><button class="btn small" aria-label={`Copy the command for ${t.name}`} onClick={() => copy(t.install!)}>Copy</button></div></Show>
                  </div>
                </Match>
              </Either>
            )}</For>
            <Row name="Installed something just now?" hint={`Last checked ${ago(d().checkedAt, now())}`}><button class="btn small" disabled={!!busy()} onClick={() => void check("check", async () => {}, "Checked again.")}>{busy() === "check" ? "Checking…" : "Check again"}</button></Row>
          </>
        )}
      </Show>
      <Row name="Where ani-cli is" hint="Leave it empty to find it by itself." wide><Path label="Path to ani-cli" value={settings().aniCliPath} placeholder="Found by itself" save={async (aniCliPath) => { await put({ aniCliPath }); setDoctor(await api.doctor()); }} /></Row>
    </Group>
  );
}
