import { createEffect, createMemo, createRoot, createSignal, For, lazy, on as follow, onCleanup, onMount, Show, type JSX } from "solid-js";
import { openShortcuts } from "../App";
import { api, asFailure } from "../lib/api";
import { inApp, tell } from "../lib/app";
import { homeQ } from "../lib/data";
import { onHome } from "../lib/home";
import { now } from "../lib/layout";
import { letPhones, loadPhones, phones, removePhone } from "../lib/phones";
import { desk, guest, local, os, phone, SELF } from "../lib/platform";
import { useRoute } from "../lib/router";
import { resumePicture } from "../lib/spoilers";
import { adoptSettings, boot, demo, doctor, flushSettings, on, setDoctor, setRoom, setSettings, settings, toast, version } from "../lib/state";
import { ago, agoIn, size } from "../lib/time";
import type { DownloadSpace, Phone, Settings as All, Tool } from "../lib/types";
import { Pick } from "../ui/bits";
import { copy } from "../ui/copy";
import { CheckIcon } from "../ui/icons";
import Say from "../ui/Say";
import "./settings.css";

const PARTS: [id: string, name: string][] = [
  ["playback", "Playback"], ["subtitles", "Subtitles"], ["spoilers", "Spoilers"], ["downloads", "Downloads"], ["phones", "Your phone"], ["appearance", "Appearance"], ["tools", "ani-cli and tools"], ["data", "Your data"], ["about", "About"],
];
/** Not everybody has all of them: a guest has no tools here, and only some computers let phones in. */
const parts = createRoot(() => createMemo(() => PARTS.filter(([id]) => (id === "tools" ? !guest : id !== "phones" || guest || phones()))));
void loadPhones(); // with this page's code, long before it is opened
const AddPhone = lazy(() => import("../ui/AddPhone"));
const HomeScreen = lazy(() => import("../ui/HomeScreen"));
const Licences = lazy(() => import("../ui/Licences"));
const wideQ = matchMedia("(min-width: 1001px)");
const [wide, setWide] = createSignal(wideQ.matches);
wideQ.addEventListener("change", () => setWide(wideQ.matches));

const told = (e: unknown) => { const f = asFailure(e); return [f.message, f.hint].filter(Boolean).join(" "); };

export default function Settings() {
  const route = useRoute();
  setRoom();
  const s = settings;
  const [licences, setLicences] = createSignal(false);
  const players = () => [{ value: "app", label: "Serifu" }, ...(doctor()?.tools ?? []).filter((t) => ["mpv", "iina", "vlc", "syncplay"].includes(t.id)).map((t) => ({ value: t.id, label: t.found ? t.name : `${t.name}, not installed`, disabled: !t.found }))];
  return (
    <main id="main" tabindex="-1" class="settings">
      <header class="pagehead"><h1>Settings</h1><div class="side"><span class="quiet">Changes are saved as you make them</span></div></header>
      <div class="twocol">
        <Contents route={route} />
        <div class="parts">
          <Group id="playback">
            <Row name="Sub or dub" hint="Used unless you pick the other one on a show’s page."><Seg label="Sub or dub" value={s().mode} options={[["sub", "Sub"], ["dub", "Dub"]]} pick={(mode) => setSettings({ mode })} /></Row>
            <Row name="Picture quality" hint="Automatic follows your connection.">
              <Choice label="Picture" value={s().quality} options={[["auto", "Automatic"], ["best", "Best there is"], ["1080", "1080p"], ["720", "720p"], ["480", "480p"], ["worst", "Smallest"]]} pick={(quality) => setSettings({ quality })} />
            </Row>
            <Show when={desk}><Row name="Play in" hint="Where an episode opens when you press play."><Pick class="btn small" label="Play in" value={s().player} options={players()} onPick={(v) => setSettings({ player: v as All["player"] })}>{players().find((p) => p.value === s().player)?.label ?? s().player}</Pick></Row></Show>
            <Row name="Speed"><Slide label="Speed" min={0.5} max={3} step={0.05} value={s().speed} text={`${+s().speed.toFixed(2)}×`} set={(speed) => setSettings({ speed })} /></Row>
            <Flip name="Play the next episode by itself" hint="It starts after ten seconds, and you can stop it." on={s().autoNext} set={(autoNext) => setSettings({ autoNext })} />
            <Row name="Skip by itself" hint="What is off here gets a skip button instead." wide>
              <div class="chips" role="group" aria-label="Skip without asking">
                <For each={[["op", "Openings"], ["ed", "Endings"], ["recap", "Recaps"], ["filler", "Filler episodes"]] as const}>{([k, label]) => <button aria-pressed={s().autoSkip[k]} onClick={() => setSettings({ autoSkip: { [k]: !s().autoSkip[k] } })}><Show when={s().autoSkip[k]}><CheckIcon /></Show>{label}</button>}</For>
              </div>
            </Row>
            <Flip name="Night audio" hint="Keeps speech clear and loud scenes quiet." on={s().nightAudio} set={(nightAudio) => setSettings({ nightAudio })} />
            <Show when={!guest}><Flip name="Get the next episode ready" hint="ani-cli looks for it early, so it starts at once." on={s().prefetch} set={(prefetch) => setSettings({ prefetch })} /></Show>
          </Group>

          <Group id="subtitles" beside={<Preview />}>
            <Flip name="Show subtitles" on={s().subs.shown} set={(shown) => setSettings({ subs: { shown } })} />
            <Row name="Size"><Slide label="Size" min={0.7} max={1.6} step={0.05} value={s().subs.size} text={`${Math.round(s().subs.size * 100)}%`} set={(size) => setSettings({ subs: { size } })} /></Row>
            <Row name="Height"><Slide label="Height from the bottom" min={0} max={30} step={1} value={s().subs.lift} text={`${s().subs.lift}%`} set={(lift) => setSettings({ subs: { lift } })} /></Row>
            <Row name="Colour"><Seg label="Colour" value={s().subs.color} options={[["yellow", "Yellow"], ["white", "White"]]} pick={(color) => setSettings({ subs: { color } })} /></Row>
            <Row name="Lettering"><Seg label="Lettering" value={s().subs.font} options={[["fansub", "Fansub"], ["interface", "Same as the app"]]} pick={(font) => setSettings({ subs: { font } })} /></Row>
            <Row name="Timing" hint="If lines come too early, move this to the right."><Slide label="Timing" min={-5} max={5} step={0.1} value={s().subs.delay} text={s().subs.delay ? `${s().subs.delay > 0 ? "+" : "−"}${Math.abs(s().subs.delay).toFixed(1)} s` : "On time"} set={(delay) => setSettings({ subs: { delay: Math.round(delay * 10) / 10 } })} /></Row>
            <Flip name="Signs and songs" hint="Translations of writing on screen, at the top of the picture." on={s().subs.signs} set={(signs) => setSettings({ subs: { signs } })} />
          </Group>

          <Group id="spoilers">
            <Flip name="Hide spoilers" hint="Covers titles, pictures and descriptions of episodes you haven’t watched, and lines you haven’t reached." on={s().hideSpoilers} set={(hideSpoilers) => setSettings({ hideSpoilers })} />
            <Flip name="Episode labels" hint="Marks filler and recap episodes. That can give away what is coming." on={s().episodeLabels} set={(episodeLabels) => setSettings({ episodeLabels })} />
          </Group>

          <Downloads />
          <Show when={guest} fallback={<Show when={phones()}><Phones /></Show>}><Computer /></Show>

          <Group id="appearance">
            <Row name="Theme"><Seg label="Theme" value={s().theme} options={[["system", `Same as this ${SELF}`], ["dark", "Dark"], ["light", "Light"]]} pick={(theme) => setSettings({ theme })} /></Row>
            <Row name="Titles" hint="Romaji is the Japanese name in Latin letters."><Seg label="Titles" value={s().titleLang} options={[["english", "English"], ["romaji", "Romaji"]]} pick={(titleLang) => setSettings({ titleLang })} /></Row>
          </Group>

          <Show when={!guest}><Tools /></Show>

          <Group id="data">
            <Show when={desk}><Flip name="Share history with ani-cli" hint="Episodes you finish here show up in ani-cli’s own history, and the other way round." on={s().syncHistory} set={(syncHistory) => setSettings({ syncHistory })} /></Show>
            <Row name="Your AniList" hint="Copies in the lists of any public profile."><a class="btn small" href="/library?import">Import from AniList</a></Row>
          </Group>

          <Group id="about">
            <Row name={`Serifu${version() ? ` ${version()}` : ""}`} hint={`A place to watch with ani-cli.${demo() ? " It is showing the demo library now." : ""}`}><Show when={!phone} fallback={<Show when={inApp}><button class="btn small" onClick={() => setLicences(true)}>Licences</button></Show>}><button class="btn small" onClick={openShortcuts}>Keyboard shortcuts</button></Show></Row>
            <p class="fine">Everything Serifu knows about you is in plain files on {local("this computer")}, and none of it is sent anywhere. Facts about shows come from AniList, episode names from ani.zip, and the times of openings and endings from AniSkip. What you search for is looked up here first, and the words go to AniList for covers, people and new shows.</p>
            <p class="fine">Search knows its titles from the <a class="text" href="https://github.com/manami-project/anime-offline-database" target="_blank" rel="noreferrer">anime-offline-database</a>, under the Open Database License. The shorter list made from it, titles.txt, comes with Serifu and is yours to use as well.</p>
          </Group>
        </div>
      </div>
      <Show when={licences()}><Licences onClose={() => setLicences(false)} /></Show>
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
    if (!el || !parts().some(([p]) => p === id)) return;
    held = true;
    setAt(id);
    el.scrollIntoView();
  };
  // Also when something else on the page leads here: /settings#tools from a message.
  // Or to one setting, /settings#subtitles/Size from the search window: that row comes into the middle and is marked.
  let went: unknown;
  createEffect(follow([props.route, parts], ([r, l]) => {
    const [id, row] = location.hash.slice(1).split("/");
    // The part for phones may only come now, and then this runs once more.
    if (!id || went === r || !l.some(([p]) => p === id)) return;
    went = r;
    requestAnimationFrame(() => { goTo(id); if (row) showRow(id, decodeURIComponent(row)); });
  }));
  onMount(() => {
    const seen = new Set<string>();
    const io = new IntersectionObserver((es) => {
      for (const e of es) if (e.isIntersecting) seen.add(e.target.id); else seen.delete(e.target.id);
      const first = parts().find(([p]) => seen.has(p));
      if (first && !held) setAt(first[0]);
    }, { rootMargin: "-120px 0px -55% 0px" });
    // One of them can come later. Looking twice at the same changes nothing.
    createEffect(() => { for (const [p] of parts()) io.observe(document.getElementById(p)!); });
    const free = () => { held = false; };
    const opt = { passive: true };
    for (const n of ["wheel", "touchmove", "keydown"]) addEventListener(n, free, opt);
    onCleanup(() => { io.disconnect(); for (const n of ["wheel", "touchmove", "keydown"]) removeEventListener(n, free); });
  });
  createEffect(() => { const t = nav.querySelector<HTMLElement>(`[href="#${at()}"]`); if (t && !wide()) nav.scrollTo({ left: t.offsetLeft - (nav.clientWidth - t.offsetWidth) / 2 }); });
  return (
    <nav ref={nav} class="contents" classList={{ tabs: !wide() }} aria-label="Sections">
      <For each={parts()}>{([id]) => <a href={`#${id}`} data-nav aria-current={at() === id ? "true" : undefined} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); history.replaceState(history.state, "", `#${id}`); goTo(id); }}>{nameOfPart(id)}</a>}</For>
    </nav>
  );
}

let marked = 0;
function showRow(part: string, name: string) {
  const el = [...document.querySelectorAll<HTMLElement>(`#${CSS.escape(part)} .set`)].find((x) => x.querySelector(".name")?.textContent?.startsWith(name));
  if (!el) return;
  const box = el.closest("details");
  if (box && el.tagName !== "SUMMARY") box.open = true;
  el.scrollIntoView({ block: "center" });
  // The preview stays at the top and would lie on it.
  const cover = document.querySelector(".preview-at");
  const under = cover && el.closest(".group")?.contains(cover) ? cover.getBoundingClientRect() : undefined;
  const at = el.getBoundingClientRect();
  if (under && at.left < under.right && at.top < under.bottom + 8) scrollBy(0, at.top - under.bottom - 8);
  clearTimeout(marked);
  document.querySelector(".found-it")?.classList.remove("found-it");
  el.classList.add("found-it");
  marked = window.setTimeout(() => el.classList.remove("found-it"), 2400);
  // The keys go on from there: a switch or a list can be changed at once.
  el.querySelector<HTMLElement>("input:checked, input:not([type=radio]), select, button, a")?.focus({ preventScroll: true });
}

/* ---------- parts ---------- */
const nameOfPart = (id: string) => (guest && id === "phones" ? "Your computer" : PARTS.find(([p]) => p === id)![1]);
function Group(props: { id: string; beside?: JSX.Element; children: JSX.Element }) {
  return (
    <section class="group" classList={{ two: props.id === "subtitles" }} id={props.id} aria-labelledby={`${props.id}-h`}>
      <h2 id={`${props.id}-h`}>{nameOfPart(props.id)}</h2>
      <div class="panel">{props.beside}<div class="rows">{props.children}</div></div>
    </section>
  );
}
const Words = (props: { name: string; hint?: string }) => <span class="words"><span class="name">{local(props.name)}</span><Show when={props.hint}><span class="hint">{props.hint}</span></Show></span>;
function Row(props: { name: string; hint?: string; wide?: boolean; children: JSX.Element }) {
  return <div class="set" classList={{ wide: props.wide }}><Words name={props.name} hint={props.hint} /><div class="ctrl">{props.children}</div></div>;
}
/** A row that is on or off. All of it can be pressed. */
function Flip(props: { name: string; hint?: string; on: boolean; set: (v: boolean) => void }) {
  return <label class="set flip"><Words name={props.name} hint={props.hint} /><input type="checkbox" role="switch" class="switch" aria-label={props.name} checked={props.on} onChange={(e) => props.set(e.currentTarget.checked)} /></label>;
}
const list = (l: string[], word = "or") => l.join(", ").replace(/, ([^,]*)$/, ` ${word} $1`);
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
  // The app asks for a folder itself and answers with an event. On Linux the server does, if it can.
  const chosen = (e: Event) => { const dir = (e as CustomEvent<string | null>).detail; if (dir && dir !== settings().downloadDir) save(dir).then(() => toast("New downloads go there."), (x) => toast(told(x))); };
  const ask = async () => {
    const dir = settings().downloadDir;
    if (!boot?.window) return tell({ type: "folder", dir });
    try { chosen(new CustomEvent("serifu:folder", { detail: (await api.askFolder(dir)).dir })); } catch (e) { toast(told(e)); }
  };
  addEventListener("serifu:folder", chosen);
  onCleanup(() => removeEventListener("serifu:folder", chosen));
  const dir = () => settings().downloadDir || space()?.dir || "";
  return (
    <Group id="downloads">
      <Row name="Quality" hint="What one press on a download button takes. Smaller files arrive sooner.">
        <Choice label="Download quality" value={settings().downloadQuality ?? "best"} options={[["best", "Best there is"], ["1080", "1080p"], ["720", "720p"], ["480", "480p"]]} pick={(downloadQuality) => setSettings({ downloadQuality })} />
      </Row>
      <Show when={desk}>
        <Show when={boot?.window ? boot.window.folder : inApp} fallback={<Row name="Folder" hint="Where new downloads go." wide><Path label="Download folder" value={settings().downloadDir} placeholder={dir()} save={save} /></Row>}>
          <Row name="Folder" hint={dir()}><button class="btn small" onClick={() => void ask()}>Choose…</button></Row>
        </Show>
      </Show>
      <Row name="On this computer" hint={space() ? `${space()!.used ? size(space()!.used) : "Nothing"} downloaded, ${size(space()!.free)} free` : undefined}>
        <a class="btn small" href="/downloads">See downloads</a><Show when={!guest && os !== "android"}><button class="btn small" onClick={() => void api.openDownloads().catch((e) => toast(told(e)))}>{phone ? "Show in Files" : "Open folder"}</button></Show>
      </Row>
    </Group>
  );
}

/* ---------- phones, on their computer's page ---------- */
/** Who may come in from the same network, and the door for them (spec, section 18). */
function Phones() {
  onMount(() => void loadPhones());
  const p = () => phones()!;
  const [busy, setBusy] = createSignal(false);
  const [adding, setAdding] = createSignal(false);
  const [asked, setAsked] = createSignal("");
  const act = async (f: () => Promise<unknown>) => { setBusy(true); try { await f(); } catch (e) { toast(told(e)); void loadPhones(); } setBusy(false); };
  const seen = (x: Phone) => (x.here ? "Here now" : x.seen ? `Last here ${agoIn(x.seen, now())}` : `Added ${agoIn(x.added, now())}`);
  const One = (o: { x: Phone }) => {
    let keep!: HTMLButtonElement;
    let out!: HTMLButtonElement;
    const ask = (id: string) => { setAsked(id); (id ? keep : out).focus(); };
    return (
      <div class="set phone">
        <span class="words"><span class="name">{o.x.name}</span><span class="hint" classList={{ here: o.x.here && asked() !== o.x.id }}>{asked() === o.x.id ? "It can’t come in any more until you add it again." : seen(o.x)}</span></span>
        <div class="ctrl">
          <Show when={asked() === o.x.id} fallback={<button ref={out} class="btn small" aria-label={`Remove ${o.x.name}`} onClick={() => ask(o.x.id)}>Remove</button>}>
            <button ref={keep} class="btn small" onClick={() => ask("")}>Keep</button>
            <button class="btn small bad" disabled={busy()} onClick={() => void act(() => removePhone(o.x.id))}>Remove it</button>
          </Show>
        </div>
      </div>
    );
  };
  return (
    <Group id="phones">
      <Flip name="Watch on your phone" hint={local("With nothing to install. It works while Serifu is open on this computer and the phone is on the same Wi-Fi.")} on={p().on} set={(on) => void act(() => letPhones(on))} />
      <Show when={p().on}>
        <Show when={p().problem}>{(x) => <p class="fine trouble" role="alert">{x()}</p>}</Show>
        <Show when={p().ways.length} fallback={<Show when={!p().problem && !busy()}><p class="fine trouble" role="status">This computer isn’t on a network right now, so no phone can reach it.</p></Show>}>
          <Row name="Add a phone" hint="Scan a code with its camera, and it is in."><button class={p().phones.length ? "btn small" : "go small plain"} onClick={() => setAdding(true)}>Show the code</button></Row>
        </Show>
        <For each={p().phones.map((x) => x.id)}>{(id) => <Show when={p().phones.find((x) => x.id === id)}>{(x) => <One x={x()} />}</Show>}</For>
      </Show>
      <Show when={adding()}><AddPhone onClose={() => setAdding(false)} /></Show>
    </Group>
  );
}
/** The same place on a guest's page: whose page it is. */
function Computer() {
  const [help, setHelp] = createSignal(false);
  return (
    <Group id="phones">
      <div class="set"><Words name={boot?.guest?.computer || "Your computer"} hint={`What you watch here comes from there. It has to be awake with Serifu open.${boot?.guest?.name ? ` It knows this ${SELF} as “${boot.guest.name}”.` : ""}`} /></div>
      <Show when={phone && !onHome()}><Row name="Put Serifu on the Home Screen" hint="Then one press on its icon opens it."><button class="btn small" onClick={() => setHelp(true)}>Show how</button></Row></Show>
      <Show when={help()}><HomeScreen onClose={() => setHelp(false)} /></Show>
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
  const Get = (p: { t: Tool }) => <Show when={p.t.id === "ani-cli" && p.t.managed}><button class={p.t.found ? "btn small" : "go small"} disabled={!!busy()} onClick={() => void check("install", api.installAniCli, "ani-cli is up to date.")}>{busy() === "install" ? "Getting it…" : p.t.found ? "Update" : "Get ani-cli"}</button></Show>;
  const One = (p: { t: Tool }) => (
    <Show when={p.t.found} fallback={
      <div class="set tool-gone" classList={{ needed: p.t.need !== "optional" }}>
        <Words name={p.t.name} hint={p.t.why} />
        <div class="ctrl"><span class="gone">{p.t.need === "optional" ? "Not installed" : "Missing"}</span><Get t={p.t} /></div>
        <Show when={!phone && p.t.install}><div class="get"><code class="cmd">{p.t.install}</code><button class="btn small" aria-label={`Copy the command for ${p.t.name}`} onClick={() => copy(p.t.install!)}>Copy</button></div></Show>
      </div>}>
      <div class="set tool-here" title={p.t.path}><Words name={p.t.name} hint={p.t.why} /><div class="ctrl"><span class="here"><CheckIcon />{p.t.version ?? "Installed"}</span><Get t={p.t} /></div></div>
    </Show>
  );
  const Check = () => <Row name="Installed something just now?" hint={`Last checked ${ago(doctor()!.checkedAt, now())}`}><button class="btn small" disabled={!!busy()} onClick={() => void check("check", async () => {}, "Checked again.")}>{busy() === "check" ? "Checking…" : "Check again"}</button></Row>;
  /** What came with Serifu needs no words of its own, and other players are for those who look for them. */
  const main = () => doctor()!.tools.filter((t) => t.need !== "optional" && (!t.bundled || t.id === "ani-cli")).sort((a, b) => Number(a.found) - Number(b.found));
  const inside = () => doctor()!.tools.filter((t) => t.bundled && t.id !== "ani-cli").map((t) => t.name);
  const others = () => doctor()!.tools.filter((t) => t.need === "optional" && !t.bundled).sort((a, b) => Number(b.found) - Number(a.found));
  const missing = () => !phone && main().some((t) => !t.found);
  return (
    <Group id="tools">
      <Show when={doctor()} fallback={<p class="fine">Checking what is installed…</p>}>
        <For each={main()}>{(t) => <One t={t} />}</For>
        <Show when={missing()}><Check /></Show>
      </Show>
      <Show when={doctor()?.tools.some((t) => t.id === "ani-cli" && t.managed)}><Flip name="Keep ani-cli up to date" hint="Serifu looks for a new version once a day." on={settings().keepAniCli !== false} set={(keepAniCli) => setSettings({ keepAniCli })} /></Show>
      <Show when={!phone}><Row name="Where ani-cli is" hint="Leave it empty and Serifu finds it by itself." wide><Path label="Path to ani-cli" value={settings().aniCliPath} placeholder="Found by itself" save={async (aniCliPath) => { await put({ aniCliPath }); setDoctor(await api.doctor()); }} /></Row></Show>
      <Show when={!phone && doctor() && others().length}>
        <details class="others">
          <summary class="set"><Words name="Other programs" hint={`Serifu can open episodes in ${list(others().filter((t) => t.id !== "curl-impersonate").map((t) => t.name))} too.`} /><i class="chev" aria-hidden="true" /></summary>
          <For each={others()}>{(t) => <One t={t} />}</For>
          <Show when={!missing()}><Check /></Show>
        </details>
      </Show>
      <Show when={doctor() && inside().length}><p class="fine">{list(inside(), "and")} {inside().length === 1 ? "comes" : "come"} with Serifu, so there is nothing else to install.</p></Show>
    </Group>
  );
}
