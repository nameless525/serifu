import { createEffect, createMemo, createSignal, For, on, onCleanup, onMount, Show } from "solid-js";
import { asFailure } from "../lib/api";
import { browseKey, byTitles, loadMore, searchQ, sortOf, type Pages } from "../lib/data";
import { columns, narrow } from "../lib/layout";
import { QUICK } from "../lib/quick";
import { A, navigate, useRoute } from "../lib/router";
import { setRoom } from "../lib/state";
import { plural } from "../lib/time";
import { Empty, Failed, LongPosters, Pick, PosterBones, type Option } from "../ui/bits";
import { CloseIcon, SearchIcon } from "../ui/icons";
import Suggest from "../ui/Suggest";
import "./browse.css";

const GENRES = ["Action", "Adventure", "Comedy", "Drama", "Fantasy", "Romance", "Sci-Fi", "Slice of Life", "Mystery", "Supernatural", "Thriller", "Horror", "Sports", "Psychological", "Mecha", "Music", "Mahou Shoujo"];
const list = (l: [string, string][]): Option[] => l.map(([value, label]) => ({ value, label }));
const thisYear = new Date().getFullYear();
/** What narrows the list, by its name in the address. The first option is no choice at all. */
const PICKS: [key: string, name: string, options: Option[]][] = [
  ["year", "Year", [{ value: "", label: "Any year" }, ...Array.from({ length: thisYear + 1 - 1960 + 1 }, (_, i) => ({ value: String(thisYear + 1 - i), label: String(thisYear + 1 - i) }))]],
  ["season", "Season", list([["", "Any season"], ["WINTER", "Winter"], ["SPRING", "Spring"], ["SUMMER", "Summer"], ["FALL", "Fall"]])],
  ["format", "Format", list([["", "Any format"], ["TV", "Series"], ["TV_SHORT", "Short series"], ["MOVIE", "Films"], ["OVA", "OVAs"], ["ONA", "Web series"], ["SPECIAL", "Specials"], ["MUSIC", "Music videos"]])],
  ["status", "Status", list([["", "Airing or finished"], ["RELEASING", "Airing now"], ["FINISHED", "Finished"], ["NOT_YET_RELEASED", "Not out yet"]])],
];
const SORTS = list([["match", "Best match"], ["trending", "Trending"], ["popular", "Most popular"], ["score", "Top rated"], ["newest", "Newest"]]);
const label = (o: Option[], v: string) => o.find((x) => x.value === v)?.label ?? v;

const KEYS = PICKS.map(([k]) => k);
const capital = (s: string) => s[0]!.toUpperCase() + s.slice(1);
/** Takes one of several values away. */
const without = (key: string, v: string) => (p: URLSearchParams) => { const l = p.getAll(key).filter((x) => x !== v); p.delete(key); l.forEach((x) => p.append(key, x)); };

/** The filters live in the address, so back, reload and sharing all work. */
export default function Browse() {
  const route = useRoute();
  const params = createMemo((was: URLSearchParams) => (route().path === "/browse" ? route().query : was), route().query);
  const key = () => browseKey(params());
  const get = (k: string) => params().get(k) ?? "";
  const sort = () => sortOf(params());
  const genres = createMemo(() => params().getAll("genre"));
  const live = searchQ.use(key);
  /** While new filters load, the old answer stays in place, dimmed. */
  const shown = createMemo((old: Pages | undefined) => live.data() ?? (live.error() ? undefined : old));
  setRoom();

  const href = (f: (p: URLSearchParams) => void) => {
    const p = new URLSearchParams(params());
    f(p);
    for (const [k, v] of [...p]) if (!v) p.delete(k);
    if (!p.has("q") && p.get("sort") === "match") p.delete("sort");
    if (!p.has("person") && !p.getAll("kind").some((k) => k.startsWith("studio:"))) p.delete("name");
    const s = p.toString();
    return `/browse${s ? `?${s}` : ""}`;
  };
  const change = (f: (p: URLSearchParams) => void) => void navigate(href(f), { replace: true, transition: false, keepScroll: true });
  const set = (k: string, v: string) => change((p) => p.set(k, v));
  const toggle = (g: string) => { if (narrow()) line.parentElement!.scrollLeft = 0; change((p) => (genres().includes(g) ? without("genre", g)(p) : p.append("genre", g))); };
  /** A year, or a season of one, takes the place of a span of years. */
  const choosePick = (k: string, v: string) => change((p) => { p.set(k, v); if (v && k === "year") { p.delete("from"); p.delete("to"); } });

  /* ---------- what came from the search window ---------- */
  const maker = () => (get("person") || params().getAll("kind").filter((k) => k.startsWith("studio:")).length === 1 ? get("name") : "");
  /** Words, kinds, people and years: each can be taken away. */
  const asked = createMemo((): { text: string; drop: (p: URLSearchParams) => void }[] => {
    const from = get("from"), to = get("to");
    return [
      ...(get("q") && narrow() ? [{ text: `“${get("q")}”`, drop: (p: URLSearchParams) => p.delete("q") }] : []),
      ...params().getAll("kind").map((k) => ({ text: (k.startsWith("studio:") && maker()) || capital(k.replace(/^\w+:/, "").replace(/-/g, " ")), drop: without("kind", k) })),
      ...(get("person") ? [{ text: get("name") || "One person", drop: (p: URLSearchParams) => p.delete("person") }] : []),
      ...(from || to ? [{ text: from === to ? from : from && to ? `${from} to ${to}` : from ? `Since ${from}` : `Until ${to}`, drop: (p: URLSearchParams) => { p.delete("from"); p.delete("to"); } }] : []),
    ];
  }, undefined, { equals: (a, b) => a.length === b.length && a.every((x, i) => x.text === b[i]!.text) });

  /* The words can be typed here too: only here do they go together with everything else that is chosen. */
  const [typed, setTyped] = createSignal(get("q"));
  let later = 0;
  const type = (v: string) => { setTyped(v); clearTimeout(later); later = window.setTimeout(() => { if (route().path === "/browse" && v.trim() !== get("q")) set("q", v.trim()); }, 180); };
  onCleanup(() => clearTimeout(later));
  createEffect(on(() => get("q"), (q) => { if (q !== typed().trim()) setTyped(q); }, { defer: true }));

  const touched = () => [...params()].some(([k, v]) => v && k !== "sort" && k !== "name");
  const clear = () => change((p) => { for (const k of [...p.keys()]) if (k !== "sort") p.delete(k); });

  /** A quick choice sets everything but the genres and what was asked for. */
  const quick = (want: Record<string, string>) => href((p) => {
    for (const k of KEYS) p.set(k, want[k] ?? "");
    p.set("sort", want.sort ?? "");
    if (want.year) { p.delete("from"); p.delete("to"); }
  });
  const chosen = createMemo(() => {
    const fits = QUICK.filter(([, w]) => KEYS.every((k) => (w[k] ?? "") === get(k)));
    return (KEYS.some(get) ? fits[0] : fits.find(([, w]) => (w.sort ?? "trending") === sort()) ?? (sort() === "match" ? undefined : fits.at(-1)))?.[0];
  });

  /* ---------- as many genres as one line holds ---------- */
  const [open, setOpen] = createSignal(false);
  const [fit, setFit] = createSignal(GENRES.length);
  const [widths, setWidths] = createSignal<number[]>([]);
  let line!: HTMLDivElement;
  onMount(() => {
    const GAP = 8;
    let sizes: number[] = [];
    const measure = () => { setFit(GENRES.length); setWidths([]); sizes = [...line.querySelectorAll<HTMLElement>("[data-genre]")].map((b) => b.offsetWidth + GAP); setWidths(sizes); room(); };
    const room = () => { const more = 122; let left = line.clientWidth - more - [...line.querySelectorAll<HTMLElement>("[data-word]")].reduce((n, w) => n + w.offsetWidth + GAP, 0); let n = 0; while (n < sizes.length && (left -= sizes[n]) >= 0) n++; setFit(n); };
    const ro = new ResizeObserver(room);
    measure();
    ro.observe(line);
    createEffect(on(asked, room, { defer: true }));
    void document.fonts.ready.then(() => { if (line.isConnected) measure(); });
    onCleanup(() => ro.disconnect());
  });
  /** In their own order. A chosen one is always there, and takes the place of the last that isn't. */
  const inLine = createMemo(() => {
    if (open() || narrow() || !widths().length) return GENRES;
    const kept = genres().filter((g) => GENRES.indexOf(g) >= fit());
    let room = widths().slice(0, fit()).reduce((a, b) => a + b, 0);
    for (const g of kept) room -= widths()[GENRES.indexOf(g)] ?? 0;
    return GENRES.filter((g, i) => (genres().includes(g) ? (i < fit() && (room -= widths()[i]), true) : i < fit() && (room -= widths()[i]) >= 0));
  });

  /* ---------- the bar that stays ---------- */
  let top!: HTMLElement;
  const [stuck, setStuck] = createSignal(false);
  onMount(() => {
    const io = new IntersectionObserver(([e]) => setStuck(!e.isIntersecting && e.boundingClientRect.top < innerHeight / 2), { rootMargin: `-${(document.querySelector<HTMLElement>(".topbar")?.offsetHeight ?? 56) + 1}px 0px 0px` });
    io.observe(top);
    onCleanup(() => io.disconnect());
  });
  // Chosen from far down the list: the new one is read from its start.
  createEffect(on(key, () => { if (stuck()) scrollTo(0, top.getBoundingClientRect().top + scrollY - 55); }, { defer: true }));

  /* ---------- more as you go ---------- */
  let end!: HTMLDivElement;
  const [broke, setBroke] = createSignal("");
  const [near, setNear] = createSignal(false);
  onMount(() => {
    const io = new IntersectionObserver((es) => setNear(es.at(-1)!.isIntersecting), { rootMargin: "1200px" });
    io.observe(end);
    onCleanup(() => io.disconnect());
  });
  createEffect(on([near, () => live.data()?.page, key, broke], ([n, page]) => {
    if (n && page && live.data()?.more && !broke()) loadMore(key()).catch((e) => setBroke(asFailure(e).message));
  }));
  createEffect(on(key, () => setBroke("")));
  /** Whole rows while there is more to come, so nothing already on screen moves. */
  const items = createMemo(() => { const d = shown(); return !d ? [] : d.more ? d.items.slice(0, Math.floor(d.items.length / columns()) * columns() || undefined) : d.items; });

  /** With nothing found: the filter that is the likeliest to be one too many. */
  const extra = createMemo((): [string, (p: URLSearchParams) => void] | undefined => {
    const drop = (k: string) => (p: URLSearchParams) => p.delete(k);
    const g = genres().at(-1);
    const a = asked().at(-1);
    const named = (k: string): [string, (p: URLSearchParams) => void] | undefined => { const o = PICKS.find(([x]) => x === k)!; return get(k) ? [k === "year" ? "Any year" : `Without “${label(o[2], get(k))}”`, drop(k)] : undefined; };
    return (genres().length > 1 && g ? [`Without ${g}`, without("genre", g)] : undefined) ?? named("season") ?? named("status") ?? named("format") ?? named("year") ?? (g ? [`Without ${g}`, without("genre", g)] : undefined) ?? (a ? [`Without ${a.text}`, a.drop] : undefined) ?? (get("q") ? [`Without “${get("q")}”`, drop("q")] : undefined);
  });

  return (
    <main id="main" tabindex="-1" class="browse">
      <header class="pagehead">
        <h1>{maker() ? `By ${maker()}` : "Browse"}</h1>
        <div class="side">
          <Show when={live.data() && !live.data()!.more && live.data()!.items.length}>{(n) => <span class="quiet num" role="status">{plural(n(), "show")}</span>}</Show>
          <Show when={!narrow()}><label class="filter"><SearchIcon /><input class="field" type="search" aria-label="Search in these shows" placeholder="Any name" autocomplete="off" spellcheck={false} value={typed()} onInput={(e) => type(e.currentTarget.value)} /></label></Show>
          <Pick class="btn small" label="Order" value={sort()} options={SORTS.filter((o) => (o.value === "match" ? get("q") : o.value !== "trending" || !byTitles(params())))} onPick={(v) => set("sort", v)}>{label(SORTS, sort())}</Pick>
        </div>
      </header>
      <nav class="tabs quick" aria-label="Quick choices">
        <For each={byTitles(params()) ? QUICK.slice(1) : QUICK}>{([name, want]) => <A href={quick(want)} current={chosen() === name} data-scroll="keep" data-nav>{name}</A>}</For>
      </nav>
      <i ref={top} aria-hidden="true" class="topmark" />
      <section class="filters" classList={{ open: open(), stuck: stuck() }} aria-label="Filters">
        <div class="chips genres" role="group" aria-label="Genres" ref={line}>
          <For each={asked()}>{(a) => <button data-word aria-pressed="true" title="Remove" aria-label={`Remove ${a.text}`} onClick={() => change(a.drop)}>{a.text}<CloseIcon /></button>}</For>
          <For each={inLine()}>{(g) => <button data-genre aria-pressed={genres().includes(g)} onClick={() => toggle(g)}>{g}</button>}</For>
          <Show when={!narrow() && fit() < GENRES.length}><button class="moreg" aria-expanded={open()} onClick={() => setOpen(!open())}>{open() ? "Fewer genres" : "More genres"}</button></Show>
        </div>
        <div class="chips picks" role="group" aria-label="More filters">
          <button class="clear" classList={{ off: !touched() }} disabled={!touched()} onClick={clear}><CloseIcon />Clear</button>
          <For each={PICKS}>{([k, name, options]) => <Pick class={get(k) ? "set-on" : ""} label={name} value={get(k)} options={options} onPick={(v) => choosePick(k, v)}>{get(k) ? label(options, get(k)) : name}</Pick>}</For>
        </div>
      </section>
      <section aria-label="Results" class="results" classList={{ old: !!shown() && !live.data() }} aria-busy={!live.data() && !live.error()}>
        <Show when={shown()} fallback={<Show when={live.error()} fallback={<PosterBones rows={3} />}>{(e) => <Failed error={e()} retry={live.refetch} />}</Show>}>
          <Show when={items().length} fallback={
            <><Empty say={get("q") && !KEYS.some(get) && !genres().length && !asked().some((a) => a.text[0] !== "“") ? "No show by that name." : "Nothing matches all of that."}>
              <Show when={get("q")}><p>Fewer letters or another name for it may do.</p></Show>
              <div class="acts"><Show when={extra()}>{(x) => <button class="btn small" onClick={() => change(x()[1])}>{x()[0]}</button>}</Show><Show when={[...params().keys()].filter((k) => k !== "sort" && k !== "name").length > 1}><button class="btn small" onClick={clear}>Clear everything</button></Show></div>
            </Empty><Suggest /></>}>
            <LongPosters items={items()} />
          </Show>
        </Show>
        <div ref={end} class="end" />
        <Show when={live.data()?.more && !broke()}><PosterBones /></Show>
        <Show when={broke()}><div class="told"><p>{broke()}</p><button class="btn small" onClick={() => setBroke("")}>Load more</button></div></Show>
      </section>
    </main>
  );
}
