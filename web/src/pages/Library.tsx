import { createEffect, createMemo, createSignal, For, Match, on, Show, Switch } from "solid-js";
import { api, asFailure } from "../lib/api";
import { keepLine, libraryChanged, libraryQ, savedQ, seen } from "../lib/data";
import { columns, now } from "../lib/layout";
import { watchPath } from "../lib/queue";
import { A, navigate, useRoute } from "../lib/router";
import { resumePicture, resumeTitle, showsAfter, stageOfResume, type Stage } from "../lib/spoilers";
import { nameOf, setRoom, settings, toast } from "../lib/state";
import { clockTime, daysApart, dayMonth, dayStart, length, mediaTime, plural, until, weekday } from "../lib/time";
import type { Card, ListStatus, Quote, Resume } from "../lib/types";
import { amount, Dialog, Empty, Failed, LongPosters, Pic, Pick, PosterBones, SheetHead } from "../ui/bits";
import { PlayIcon, SearchIcon, TrashIcon } from "../ui/icons";
import Say from "../ui/Say";
import Suggest from "../ui/Suggest";
import "./library.css";

const LISTS: [ListStatus, string][] = [["watching", "Watching"], ["planned", "Planned"], ["paused", "Paused"], ["completed", "Completed"], ["dropped", "Dropped"]];
/** From this many shows a list gets a field to find one in it. */
const MANY = 24;

/* ---------- order ---------- */
type Sort = "recent" | "name" | "score" | "progress";
const kept = () => { try { return localStorage.getItem("serifu.sort") as Sort | null; } catch { return null; } };
const [sort, putSort] = createSignal<Sort>(kept() ?? "recent");
const setSort = (s: Sort) => { putSort(s); try { localStorage.setItem("serifu.sort", s); } catch { /* private window */ } };
const sorts = (l: ListStatus): { value: Sort; label: string }[] => [
  { value: "recent", label: l === "planned" ? "Recently added" : "Recently watched" }, { value: "name", label: "Name" }, { value: "score", label: "Score" },
  ...(l === "watching" || l === "paused" || l === "dropped" ? [{ value: "progress" as const, label: "Progress" }] : []),
];
/** How much of a show was watched, 0 to 1. */
const share = (c: Card) => { const n = c.episodes ?? c.aired; return n ? Math.min(1, (parseFloat(c.entry?.ep ?? "") || 0) / n) : 0; };
const ORDER: Record<Sort, (a: Card, b: Card) => number> = {
  recent: (a, b) => (b.entry?.updatedAt ?? 0) - (a.entry?.updatedAt ?? 0),
  name: (a, b) => nameOf(a.title).localeCompare(nameOf(b.title)),
  // Your own first, then what AniList says.
  score: (a, b) => (b.entry?.score ?? 0) - (a.entry?.score ?? 0) || (b.score ?? 0) - (a.score ?? 0),
  progress: (a, b) => share(b) - share(a),
};

export default function Library() {
  const route = useRoute();
  const view = createMemo((was: string) => (route().path.startsWith("/library") ? route().params.view ?? "watching" : was), "watching");
  const lib = libraryQ.use();
  const saved = savedQ.use();
  setRoom();
  const [importing, setImporting] = createSignal(route().query.has("import"));
  const [find, setFind] = createSignal("");
  createEffect(on(view, () => setFind("")));
  const list = () => LISTS.find(([v]) => v === view())?.[0];
  const of = (s: ListStatus) => lib.data()?.items.filter((c) => c.entry?.status === s) ?? [];
  const mine = createMemo(() => { const l = list(); return l ? of(l) : []; });
  const order = () => sorts(list()!).find((s) => s.value === sort()) ?? sorts(list()!)[0];
  const href = (v: string) => (v === "watching" ? "/library" : `/library/${v}`);
  let tabs!: HTMLElement;
  // The counts come later and make the tabs wider.
  createEffect(on([view, () => saved.data()?.length, () => lib.data()?.items.length], () => queueMicrotask(() => { const t = tabs.querySelector<HTMLElement>("[aria-current]"); if (t) tabs.scrollLeft = t.offsetLeft - (tabs.clientWidth - t.offsetWidth) / 2; })));
  const Tab = (p: { v: string; label: string; n?: number; class?: string }) => <A href={href(p.v)} class={p.class} current={view() === p.v} data-scroll="keep" data-nav>{p.label}<Show when={p.n}><i>{p.n}</i></Show></A>;
  return (
    <main id="main" tabindex="-1" class="library">
      <header class="pagehead"><h1>Library</h1><div class="side"><button class="btn small" onClick={() => setImporting(true)}>Import from AniList</button></div></header>
      <div class="libtop">
        <nav class="tabs" aria-label="Library" ref={tabs}>
          <For each={LISTS}>{([v, label]) => <Tab v={v} label={label} n={of(v).length} />}</For>
          <Tab v="history" label="History" class="apart" /><Tab v="lines" label="Saved lines" n={saved.data()?.length} />
        </nav>
        <Show when={list() && mine().length > 1}>
          <div class="narrowing">
            <Show when={mine().length > MANY}>
              <label class="filter"><SearchIcon /><input class="field" type="search" aria-label="Filter this list" placeholder="Filter" autocomplete="off" spellcheck={false} value={find()} onInput={(e) => setFind(e.currentTarget.value)} /></label>
            </Show>
            <Pick class="btn small" label="Order" value={order().value} options={sorts(list()!)} onPick={(v) => setSort(v as Sort)}>{order().label}</Pick>
          </div>
        </Show>
      </div>
      <section>
        <Switch fallback={<Empty say="There is no such list."><a class="btn small" href="/library">Your library</a></Empty>}>
          <Match when={list()}>{(l) => (
            <Show when={lib.data()} fallback={<Show when={lib.error()} fallback={<PosterBones rows={2} />}>{(e) => <Failed error={e()} retry={lib.refetch} />}</Show>}>
              {(d) => <List items={mine()} status={l()} order={order().value} find={find()} planned={of("planned")} history={d().history} total={d().items.length} importList={() => setImporting(true)} />}
            </Show>
          )}</Match>
          <Match when={view() === "history"}>
            <Show when={lib.data()} fallback={<Show when={lib.error()} fallback={<RowBones />}>{(e) => <Failed error={e()} retry={lib.refetch} />}</Show>}>{(d) => <History items={d().history} />}</Show>
          </Match>
          <Match when={view() === "lines"}><Lines /></Match>
        </Switch>
      </section>
      <Show when={importing()}><Import onClose={() => { setImporting(false); if (route().query.has("import")) void navigate("/library", { replace: true, transition: false, keepScroll: true }); }} /></Show>
    </main>
  );
}
const Ghost = () => <div class="ghost"><span class="bone" /><span><span class="bone" /><span class="bone" /></span></div>;
const RowBones = () => <div class="wait" aria-busy="true"><For each={[2, 3, 2]}>{(n) => <div class="hday"><h2><span class="bone" style="height:20px;width:110px" /></h2><div><For each={Array.from({ length: n })}>{Ghost}</For></div></div>}</For></div>;
const LineBones = () => <div class="lines wait" aria-busy="true"><For each={[1, 2, 3, 4]}>{Ghost}</For></div>;

/* ---------- the five lists ---------- */
const NONE: Record<ListStatus, [say: string, next: string]> = {
  watching: ["Nothing started yet.", "Play an episode and its show appears here by itself."],
  planned: ["Nothing planned yet.", "Add a show from its page and it waits here until you have an evening."],
  paused: ["Nothing paused.", "Pause a show on its page and it waits here with your place in it."],
  completed: ["Nothing finished yet.", "A show moves here after its last episode."],
  dropped: ["Nothing dropped.", "Shows you give up on go here, out of the way."],
};
function List(props: { items: Card[]; status: ListStatus; order: Sort; find: string; planned: Card[]; history: Resume[]; total: number; importList: () => void }) {
  const items = createMemo(() => {
    const words = props.find.toLowerCase().split(/\s+/).filter(Boolean);
    const l = props.items.filter((c) => { const n = `${c.title.main} ${c.title.romaji} ${c.title.native}`.toLowerCase(); return words.every((w) => n.includes(w)); });
    return l.sort(ORDER[props.order]);
  });
  /** Where each show was left. The history is newest first. */
  const places = createMemo(() => { const m = new Map<number, Resume>(); for (const r of props.history) if (!m.has(r.card.id)) m.set(r.card.id, r); return m; });
  /** A short list leaves room for what could come after it. */
  const next = createMemo(() => (props.status === "watching" && props.items.length < columns() ? [...props.planned].sort((a, b) => Number(!!b.entry?.nextEp) - Number(!!a.entry?.nextEp) || ORDER.recent(a, b)).slice(0, columns()) : []));
  return (
    <>
      <Show when={props.items.length} fallback={
        <Empty say={NONE[props.status][0]}><p>{NONE[props.status][1]}</p>
          <div class="acts"><a class={props.total ? "btn small" : "go small plain"} href="/browse">Find something</a><Show when={!props.total}><button class="btn small" onClick={() => props.importList()}>Import from AniList</button></Show></div>
        </Empty>}>
        <Show when={items().length} fallback={<Empty say="Not in this list."><p>It may be in another one, or not in your library yet. The search at the top finds every show.</p></Empty>}>
          <LongPosters items={items()} card={(c) => <Mine card={c} place={places().get(c.id)} />} />
        </Show>
      </Show>
      <Show when={!props.total}><Suggest /></Show>
      <Show when={next().length}>
        <div class="head after"><h2>Planned next</h2><Show when={props.planned.length > next().length}><a class="quiet" href="/library/planned">All {props.planned.length}</a></Show></div>
        <LongPosters items={next()} card={(c) => <Mine card={c} place={places().get(c.id)} />} />
      </Show>
    </>
  );
}

/** What stands under a show: where you are, and how much waits. */
function under(c: Card): [string, string?] {
  const e = c.entry!;
  if (e.status === "completed" || e.status === "planned" || c.format === "MOVIE") return [amount(c), e.score ? `You: ${Math.round(e.score / 10)}` : c.score ? `${c.score}%` : undefined];
  const out = (c.aired ?? c.episodes ?? 0) - Math.floor(parseFloat(e.ep) || 0);
  if (e.nextEp) return [`Episode ${e.nextEp} next`, out > 1 ? `${out} ${c.status === "RELEASING" ? "out" : "left"}` : undefined];
  if (c.next) return [`Episode ${c.next.ep} ${until(c.next.at, now())}`];
  return [e.ep ? `${e.ep}${c.episodes ? ` of ${c.episodes}` : ""} watched` : "Not started"];
}

/** A poster of your own list: it says where you are, and the button on it plays the next episode. */
function Mine(props: { card: Card; place?: Resume }) {
  createEffect(() => seen.set(props.card.id, props.card));
  const c = () => props.card;
  /** Stopped in the middle of the episode that is next. */
  const begun = () => { const p = props.place; return p && stageOfResume(p) === "started" && (!c().entry?.nextEp || p.ep === c().entry!.nextEp) ? p : undefined; };
  const play = () => { const e = c().entry!; const ep = begun()?.ep ?? e.nextEp; return e.status !== "completed" && ep ? { ep, href: watchPath({ id: c().id, ep, mode: begun()?.mode }) } : undefined; };
  const at = () => {
    if (c().entry!.status !== "watching" && c().entry!.status !== "paused") return 0;
    const n = c().episodes ?? c().aired ?? 0;
    const p = begun();
    return n ? Math.min(1, share(c()) + (p && p.dur ? p.pos / p.dur / n : 0)) : 0;
  };
  const words = createMemo(() => under(c()));
  return (
    <div class="mine its" style={{ "--h": c().color.hue, "--t": c().color.tint }}>
      <a class="card quoted" href={`/title/${c().id}`} data-nav>
        <span class="q"><Pic src={c().cover} small={c().coverSmall} color={c().color} title={c().title} morph={`cover:${c().id}`}><Show when={at()}><span class="prog"><i style={{ "--at": at() }} /></span></Show></Pic></span>
        <b>{nameOf(c().title)}</b>
        <span class="sub"><span>{words()[0]}</span><Show when={words()[1]}><i>{words()[1]}</i></Show></span>
      </a>
      <Show when={play()}>{(p) => <a class="play night" href={p().href} aria-label={`Play ${nameOf(c().title)}, ${c().format === "MOVIE" ? "film" : `episode ${p().ep}`}`} title={c().format === "MOVIE" ? "Play" : `Play episode ${p().ep}`}><PlayIcon /></a>}</Show>
    </div>
  );
}

/* ---------- history ---------- */
const dayName = (at: number) => { const d = daysApart(at, now()); return d === 0 ? "Today" : d === -1 ? "Yesterday" : d > -7 ? weekday(at) : `${weekday(at)} ${dayMonth(at)}`; };
function byDay(items: Resume[]): { day: number; items: Resume[] }[] {
  const out: { day: number; items: Resume[] }[] = [];
  for (const r of items) { const day = dayStart(r.at); const last = out.at(-1); if (last?.day === day) last.items.push(r); else out.push({ day, items: [r] }); }
  return out;
}
function History(props: { items: Resume[] }) {
  const [most, setMost] = createSignal(60);
  const days = createMemo(() => byDay([...props.items].sort((a, b) => b.at - a.at).slice(0, most())));
  const hide = () => settings().hideSpoilers;
  return (
    <Show when={props.items.length} fallback={<><Empty say="Nothing watched yet."><p>Every episode you play is kept here, with the last line you heard and the place you stopped.</p><div class="acts"><a class="go small plain" href="/browse">Find something</a></div></Empty><Suggest /></>}>
      <For each={days()}>{(d) => (
        <div class="hday">
          <h2>{dayName(d.day)}</h2>
          <ul><For each={d.items}>{(r) => {
            const over = () => r.dur > 0 && r.pos >= r.dur * 0.9;
            const ep = () => (r.card.format === "MOVIE" ? "Film" : `Episode ${r.ep}`);
            const title = () => resumeTitle(r, hide());
            const far = () => (over() ? "Finished" : r.dur ? `${length(Math.max(1, (r.dur - r.pos) / 60))} left` : r.pos ? `Stopped at ${mediaTime(r.pos)}` : "Started");
            return (
              <li><a class="seen quoted its" style={{ "--h": r.card.color.hue, "--t": r.card.color.tint }} href={watchPath({ id: r.card.id, ep: r.ep, mode: r.mode })} data-nav aria-label={`Play ${nameOf(r.card.title)}, ${ep()}. ${far()}, ${clockTime(r.at)}`}>
                <span class="q"><Pic wide src={resumePicture(r, hide()).src} color={r.card.color} title={r.card.title} sizes="140px">
                  <span class="mark-play" aria-hidden="true"><PlayIcon /></span>
                  <Show when={r.dur}><span class="prog"><i style={{ "--at": over() ? 1 : r.pos / r.dur }} /></span></Show>
                </Pic></span>
                <span class="tx"><b>{nameOf(r.card.title)}</b><span>{ep()}{title() ? `, ${title()}` : ""}</span></span>
                <span class="said"><Show when={r.line}>{(l) => <Say text={l().replace(/\n/g, " ")} size="inline" />}</Show></span>
                <span class="when"><b>{far()}</b><time>{clockTime(r.at)}</time></span>
              </a></li>
            );
          }}</For></ul>
        </div>
      )}</For>
      <Show when={props.items.length > most()}><button class="btn small older" onClick={() => setMost(most() + 100)}>Show older</button></Show>
    </Show>
  );
}

/* ---------- saved lines ---------- */
function Lines() {
  const saved = savedQ.use();
  const lib = libraryQ.use();
  /** Whether the episode a line is from was finished, as far as the library can tell. */
  const stage = (q: Quote): Stage => {
    const last = lib.data()?.items.find((c) => c.id === q.id)?.entry?.ep;
    if (last && Number(q.ep) <= Number(last)) return "done";
    const r = lib.data()?.history.find((x) => x.card.id === q.id && x.ep === q.ep);
    return r ? stageOfResume(r) : "new";
  };
  const drop = async (q: Quote) => {
    const before = savedQ.peek() ?? [];
    savedQ.patch("", (l) => l.filter((x) => x.key !== q.key));
    try { await api.unsave(q.key); toast("Line removed.", { label: "Undo", run: () => void api.save({ id: q.id, ep: q.ep, s: q.s }).then(keepLine, (e) => toast(asFailure(e).message)) }); }
    catch (e) { savedQ.put("", before); toast(asFailure(e).message, { label: "Try again", run: () => void drop(q) }); }
  };
  return (
    <Show when={saved.data()} fallback={<Show when={saved.error()} fallback={<LineBones />}>{(e) => <Failed error={e()} retry={saved.refetch} />}</Show>}>
      {(l) => (
        <Show when={l().length} fallback={<><Empty say="Keep the good lines here."><p>Open the script while you watch and save a line you like. From here, one press plays it again.</p><div class="acts"><Show when={lib.data()?.items.length} fallback={<a class="go small plain" href="/browse">Find something</a>}><a class="btn small" href="/library">What you’re watching</a></Show></div></Empty><Show when={lib.data() && !lib.data()!.items.length}><Suggest /></Show></>}>
          <ul class="lines"><For each={l()}>{(q) => (
            <li>
              <a class="quoted" href={`/watch/${q.id}/${encodeURIComponent(q.ep)}?t=${Math.max(0, Math.floor(q.s) - 1)}`} data-nav title="Play from this line">
                <span class="q"><Pic src={q.cover} color={q.color} title={q.title} sizes="84px" /></span>
                <span class="talk">
                  <Show when={q.before}><span class="around">{q.before}</span></Show>
                  <Say text={q.line} size="player" />
                  <Show when={showsAfter(stage(q), settings().hideSpoilers) && q.after}><span class="around">{q.after}</span></Show>
                  <span class="from"><b>{nameOf(q.title)}</b> Episode {q.ep} at {mediaTime(q.s)}</span>
                </span>
              </a>
              <button class="tool" onClick={() => void drop(q)} title="Remove this line" aria-label={`Remove “${q.line}”`}><TrashIcon /></button>
            </li>
          )}</For></ul>
        </Show>
      )}
    </Show>
  );
}

/* ---------- AniList ---------- */
function Import(props: { onClose: () => void }) {
  const [user, setUser] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [wrong, setWrong] = createSignal("");
  const go = async () => {
    setBusy(true); setWrong("");
    try {
      const r = await api.importList(user().trim().replace(/^@|.*anilist\.co\/user\/([^/]+).*/, "$1"));
      libraryChanged();
      props.onClose();
      toast(r.added || r.updated ? `${plural(r.added, "show")} added, ${r.updated} updated.` : "Your library already had all of it.");
    } catch (e) { const f = asFailure(e); setWrong([f.message, f.hint].filter(Boolean).join(" ")); setBusy(false); }
  };
  return (
    <Dialog label="Import from AniList" onClose={props.onClose}>
      <form class="sheet" onSubmit={(e) => { e.preventDefault(); if (user().trim() && !busy()) void go(); }}>
        <SheetHead title="Import from AniList" onClose={props.onClose} />
        <p style="color:var(--ink-2)">Your lists, scores and progress are copied in. Nothing is sent back, and no sign in is needed as long as your list is public.</p>
        <input class="field" autofocus aria-label="AniList user name" placeholder="AniList user name" autocomplete="off" autocapitalize="off" spellcheck={false} value={user()} onInput={(e) => setUser(e.currentTarget.value)} />
        <Show when={wrong()}><p role="alert" style="color:var(--bad)">{wrong()}</p></Show>
        <div class="row"><button class="go" disabled={busy()}>{busy() ? "Importing…" : "Import"}</button></div>
      </form>
    </Dialog>
  );
}
