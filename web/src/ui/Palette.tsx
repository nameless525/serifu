import { batch, createEffect, createMemo, createSelector, createSignal, For, on, onCleanup, Show, untrack, type JSX } from "solid-js";
import { openShortcuts } from "../App";
import { api, asFailure, isAbort } from "../lib/api";
import { alone } from "../lib/app";
import { homeQ, libraryQ } from "../lib/data";
import { arrange, leading, mergeFound, pieces, remember, type Group, type Recent, type Row } from "../lib/found";
import { match, pick } from "../lib/fuzzy";
import { intend } from "../lib/handoff";
import { narrow } from "../lib/layout";
import { cmd, local, phone } from "../lib/platform";
import { watchPath } from "../lib/queue";
import { QUICK } from "../lib/quick";
import { navigate, preload } from "../lib/router";
import { demo, doctor, nameOf, setAskAniCli, setSettings, settings, theme, toast } from "../lib/state";
import { mediaTime, plural } from "../lib/time";
import type { Card, Color, Entry, Found, Mark } from "../lib/types";
import { settingPath, SETTINGS, turned, valueOf, type Setting } from "../pages/settings.list";
import { amount, Dialog, Pic } from "./bits";
import { BrowseIcon, CheckIcon, ClockIcon, CloseIcon, DownIcon, EyeIcon, HomeIcon, KeysIcon, LibraryIcon, PlusIcon, QuoteIcon, RowsIcon, SearchIcon, SettingsIcon, ThemeIcon, VoiceIcon, WeekIcon } from "./icons";
import Say from "./Say";
import "./palette.css";

/** What a row says and does, whatever it is about. What can change while it is on screen is a function. */
interface Item {
  key: string;
  icon?: () => JSX.Element;
  pic?: { src: string; color: Color };
  text: string;
  marks?: Mark[];
  /** Another name it was found by. */
  also?: { name: string; marks: Mark[] };
  sub?: string;
  /** What stands at the end of the row. */
  end?: () => string | undefined;
  keys?: string;
  /** Somebody says it. */
  line?: boolean;
  href?: string;
  run?: () => void;
  /** What Enter does with it. */
  does?: string;
  /** The other way, by Cmd or Ctrl Enter. `icon` gives it a button on the row as well. */
  second?: { does: string; href?: string; run?: () => void; icon?: () => JSX.Element };
  /** Other words for it, between commas. */
  words?: string;
  /** Stays open: it only changes something in here. */
  stay?: boolean;
}
type Line = Item | Row;

const QUOTE = /^["“”„«「『]/;
const PersonIcon = () => <svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4a3.8 3.8 0 1 1 0 7.6A3.8 3.8 0 0 1 12 4zM4.5 20c.6-3.6 3.5-5.4 7.5-5.4s6.9 1.8 7.5 5.4" /></svg>;
/** Seconds until AniList is asked again when it had no time or couldn’t be reached, while the words stay. */
const AGAIN = [5, 20, 40, 0];
const small = (c: Card) => ({ src: c.coverSmall || c.cover, color: c.color });
/** "12 episodes, 2024", and "Fall 2027" once. */
const dated = (what: string, year?: number) => (!year || what.includes(String(year)) ? what : what ? `${what}, ${year}` : String(year));
/** One line, wherever a subtitle broke it. The same length, so its marks still fit. */
const flat = (s: string) => s.replace(/\n/g, " ");

/* ---------- what this browser remembers ---------- */
const KEPT = "serifu.searches";
const read = (): Recent[] => { try { const l = JSON.parse(localStorage.getItem(KEPT) ?? "[]"); return Array.isArray(l) ? l.filter((r) => r?.q && typeof r.to === "string") : []; } catch { return []; } };
const [recent, putRecent] = createSignal(read());
const keepRecent = (l: Recent[]) => { putRecent(l); try { localStorage.setItem(KEPT, JSON.stringify(l)); } catch { /* private window */ } };

/* ---------- what the page has itself ---------- */
function pages(): Item[] {
  const go = (key: string, href: string, text: string, icon: Item["icon"], words: string, app?: string): Item => ({ key, href, text, icon, words, keys: alone && !phone ? app : undefined });
  return [
    go("home", "/", "Home", HomeIcon, "start, tonight, keep watching", cmd("1")),
    go("browse", "/browse", "Browse", BrowseIcon, "everything, filter, genres, discover", cmd("2")),
    go("week", "/week", "Week", WeekIcon, "this week’s episodes, calendar, schedule, airing, new episodes", cmd("3")),
    go("library", "/library", "Library", LibraryIcon, "my list, watchlist, watching", cmd("4")),
    go("downloads", "/downloads", "Downloads", DownIcon, "offline, downloaded, files", cmd("5")),
    go("lines", "/library/lines", "Saved lines", QuoteIcon, "quotes, favourite lines"),
    go("history", "/library/history", "History", ClockIcon, "watched, recently watched"),
    go("settings", "/settings", "Settings", SettingsIcon, "preferences, options, configuration", cmd(",")),
    phone ? go("tools", "/settings#tools", "ani-cli", CheckIcon, "check, update") : go("tools", "/settings#tools", "ani-cli and other tools", CheckIcon, "check, doctor, mpv, iina, vlc"),
  ];
}
/** What people ask for who have no title in mind: "best anime", "new anime". */
const lists = (): Item[] => QUICK.map(([name, want, words]) => ({ key: `q${name}`, icon: BrowseIcon, text: name === "All" ? "All anime" : name, sub: "Browse", words, href: `/browse?${new URLSearchParams(want)}`.replace(/\?$/, "") }));
function commands(): Item[] {
  const s = settings();
  const act = (key: string, text: string, icon: Item["icon"], words: string, run: () => void, keys?: string): Item => ({ key, run, text, icon, words, keys, does: "Do it" });
  const list: (Item | false)[] = [
    !demo() && doctor()?.ready === false && act("get", "Get ani-cli", DownIcon, "install ani-cli", () => setAskAniCli(true)),
    act("theme", theme() === "dark" ? "Use the light theme" : "Use the dark theme", ThemeIcon, `${theme() === "dark" ? "light" : "dark"} mode, switch theme`, () => setSettings({ theme: theme() === "dark" ? "light" : "dark" })),
    act("mode", s.mode === "sub" ? "Prefer dubs" : "Prefer subs", VoiceIcon, s.mode === "sub" ? "switch to dub, dubs, english voices" : "switch to sub, subs, japanese voices", () => { setSettings({ mode: s.mode === "sub" ? "dub" : "sub" }); toast(s.mode === "sub" ? "Dubs first from now on." : "Subs first from now on."); }),
    act("spoilers", s.hideSpoilers ? "Show episode titles, pictures and lines" : "Cover episode titles, pictures and lines", EyeIcon, s.hideSpoilers ? "show spoilers, reveal" : "hide spoilers, cover spoilers", () => { setSettings({ hideSpoilers: !s.hideSpoilers }); toast(s.hideSpoilers ? "Episode titles, pictures and lines are all shown." : "What you haven’t watched stays covered."); }),
    { key: "import", href: "/library?import", text: "Import a list from AniList", icon: PlusIcon, words: "sync, myanimelist, mal" },
    !phone && act("keys", "Keyboard shortcuts", KeysIcon, "help, keys, hotkeys", openShortcuts, "?"),
  ];
  return list.filter((x) => !!x);
}
const LISTED = phone ? SETTINGS.filter((s) => !s.desk).map((s) => ({ ...s, row: local(s.row), say: s.say && ((v: Parameters<typeof s.say>[0]) => local(s.say!(v))) })) : SETTINGS;
const settingRow = (s: Setting): Item => {
  const now = () => valueOf(s, settings());
  return {
    key: `set-${s.part}-${s.row}`.replace(/\s/g, "-"), icon: SettingsIcon, text: s.name, sub: `Settings, ${s.under}`, words: `${s.words}, ${s.under} ${s.name} ${s.words.replace(/,/g, "")}`, href: settingPath(s),
    end: () => { const v = now(); return v === undefined ? undefined : typeof v === "boolean" ? (v ? "On" : "Off") : s.say?.(v); },
    second: typeof now() === "boolean" ? { get does() { return now() ? "Turn off" : "Turn on"; }, run: () => setSettings(turned(s, settings())) } : undefined,
  };
};

/** The page's own things that fit, and whether they are meant before any show is. */
function own(q: string, f?: Found): { rows: Item[]; first: boolean } {
  const found = pick(q, [...pages(), ...lists(), ...commands(), ...LISTED.map(settingRow)], (i) => [i.text, ...i.words!.split(", ")]).slice(0, 4);
  const mine = found[0]?.match;
  const names = f && leading(f);
  // What only the server could match was forgiven something.
  const top = names && (match(q, names) ?? { wrong: 1, cost: 1 });
  const first = !!mine && !mine.wrong && (!top || !!top.wrong || (mine.cost < 0.01 && top.cost > 0.01));
  return { rows: found.map(({ item, match: m }) => ({ ...item, marks: m.at ? undefined : m.marks })), first };
}
const STATUS: Record<Entry["status"], string> = { watching: "Watching", planned: "Planned", completed: "Completed", paused: "Paused", dropped: "Dropped" };
/** "Watching, ep 7": where a show stands in the library. */
const standing = (e?: Entry) => e && `${STATUS[e.status]}${(e.status === "watching" || e.status === "paused") && (e.nextEp || e.ep) ? `, ep ${e.nextEp || e.ep}` : ""}`;

const Marked = (props: { text: string; marks?: Mark[] }) => <For each={pieces(props.text, props.marks)}>{(p) => (p.on ? <mark>{p.t}</mark> : p.t)}</For>;

export default function Palette(props: { start: string; onClose: () => void }) {
  const [text, setText] = createSignal(props.start);
  const [groups, setGroups] = createSignal<Group<Line>[]>([]);
  /** The words that what is on screen answers, and whether more is still to come. */
  const [shown, setShown] = createSignal("");
  const [coming, setComing] = createSignal(false);
  const [trouble, setTrouble] = createSignal("");
  /** The row somebody chose with the arrows or the pointer. Until then it is the first. */
  const [held, setHeld] = createSignal<string>();
  let listEl!: HTMLDivElement;
  let field!: HTMLInputElement;
  const home = homeQ.use();
  const lib = libraryQ.use();
  const entries = createMemo(() => new Map(lib.data()?.items.map((c) => [c.id, c.entry])));

  const speaking = () => QUOTE.test(text().trimStart());
  const query = createMemo(() => text().trim().replace(QUOTE, "").replace(/["“”」』»]$/, "").trim());
  /** What is asked for: the words, and whether only lines will do. */
  const asked = createMemo(() => (query() ? `${speaking() ? '"' : ""}${query().toLowerCase()}` : ""));

  /* ---------- asking ---------- */
  // The server reads its titles now, while the first letter is still being typed.
  if (!props.start) void api.find("").catch(() => {});
  /** Recent answers, so that taking a letter away waits for nothing. */
  const known = new Map<string, { groups: Group<Line>[]; done: boolean; was?: Found }>();
  const keep = (k: string, v: { groups: Group<Line>[]; done: boolean; was?: Found }) => { known.delete(k); known.set(k, v); if (known.size > 60) known.delete(known.keys().next().value!); };
  /** Enter that came before the answer: it is meant for the first row of it. */
  let hurry: ((i: Item) => void) | undefined;
  const put = (k: string, l: Group<Line>[], more: boolean) => {
    batch(() => { setGroups(l); setShown(k); setComing(more); });
    if (hurry && rows().length) { const f = hurry; hurry = undefined; f(row(rows()[0]!)!); }
  };

  createEffect(on(asked, (k) => {
    const q = query();
    setHeld(undefined);
    setTrouble("");
    hurry = undefined;
    listEl.scrollTop = 0;
    if (!k) { setShown(""); setComing(false); return; }
    const stop = new AbortController();
    const rest = new Promise((r) => { const t = setTimeout(r, 180); onCleanup(() => clearTimeout(t)); });
    onCleanup(() => stop.abort());
    const old = known.get(k);
    if (old) put(k, old.groups, !old.done);
    if (old?.done) return;
    void (async () => {
      try {
        if (k[0] === '"') {
          const l = await api.quotes(q, 20, stop.signal);
          const g: Group<Line>[] = l.length ? [{ id: "lines", title: "Lines", rows: l.map((of) => ({ key: `l${of.key}`, kind: "line", of })) }] : [];
          if (stop.signal.aborted) return;
          keep(k, { groups: g, done: true });
          return put(k, g, false);
        }
        const was = old?.was ?? await api.find(q, false, stop.signal);
        if (stop.signal.aborted) return;
        if (!old) {
          const mine = own(q, was);
          const g: Group<Line> = { id: "own", title: "In Serifu", rows: mine.rows };
          const l: Group<Line>[] = arrange(was, q);
          if (mine.rows.length) l[mine.first ? "unshift" : "push"](g);
          keep(k, { groups: l, done: !was.more, was });
          put(k, l, was.more);
        }
        if (!was.more) return;
        await rest;
        for (const pause of AGAIN) {
          if (stop.signal.aborted) return;
          const f = await api.find(q, true, stop.signal);
          if (stop.signal.aborted) return;
          const l = mergeFound<Line>(untrack(groups), was, f, q, holding());
          keep(k, { groups: l, done: !f.more, was });
          put(k, l, false);
          if (!f.more) return;
          await new Promise((r) => setTimeout(r, pause * 1000));
        }
      } catch (e) {
        if (isAbort(e) || stop.signal.aborted) return;
        // What this computer knows is there already. Without that, the page's own things still are.
        if (untrack(shown) === k) return setComing(false);
        const mine = own(q).rows;
        setTrouble(asFailure(e).message);
        put(k, mine.length ? [{ id: "own", title: "In Serifu", rows: mine }] : [], false);
      }
    })();
  }));

  /* ---------- rows ---------- */
  /** Until the first answer is here: what was searched for lately, and what there is. */
  const start = createMemo((): Group<Line>[] => {
    if (speaking()) return [];
    return [
      { id: "recent", title: "Recent searches", rows: recent().map((r): Item => ({ key: `r${encodeURIComponent(r.q)}`, icon: ClockIcon, text: r.q, end: () => r.to, stay: true, run: () => { setText(r.q); field.focus(); }, does: "Search again", second: { does: "Remove", icon: CloseIcon, run: () => keepRecent(recent().filter((x) => x !== r)) } })) },
      { id: "watching", title: "Keep watching", rows: (home.data()?.resume ?? []).slice(0, 4).map((r): Item => ({ key: `go${r.card.id}`, href: watchPath({ id: r.card.id, ep: r.ep, mode: r.mode }), pic: small(r.card), text: nameOf(r.card.title), sub: r.card.format === "MOVIE" ? "Film" : `Episode ${r.ep}`, end: () => (r.kind === "paused" ? `Resume ${mediaTime(r.pos)}` : "Play"), does: "Play", second: { does: "Open the show", href: `/title/${r.card.id}` } })) },
      { id: "go", title: "Go to", rows: pages() }, { id: "do", title: "Do", rows: commands() },
    ];
  });
  const list = createMemo(() => (shown() ? groups() : start()).filter((g) => g.rows.length));

  function draw(r: Row): Item {
    switch (r.kind) {
      case "show": {
        const { card: c, ep } = r.of;
        let { marks, also } = r.of;
        const film = c.format === "MOVIE";
        const page = `/title/${c.id}`;
        // The language of titles was changed a moment ago, and the server answered for the old one.
        if (also?.name === nameOf(c.title)) { marks = also.marks; also = undefined; }
        const base = { key: r.key, pic: small(c), text: nameOf(c.title), marks, also };
        if (ep) return { ...base, sub: film ? "Film" : `Episode ${ep}`, href: watchPath({ id: c.id, ep }), does: "Play", second: { does: "Open the show", href: page, icon: RowsIcon } };
        const e = entries().get(c.id) ?? c.entry;
        const next = e?.nextEp || (c.status && c.status !== "NOT_YET_RELEASED" ? "1" : "");
        return { ...base, sub: dated(film ? "Film" : c.episodes || c.aired || c.status ? amount(c) : "", c.year), end: () => standing(e), href: page, second: next ? { does: film ? "Play" : `Play episode ${next}`, href: watchPath({ id: c.id, ep: next }) } : undefined };
      }
      case "kind": return { key: r.key, icon: BrowseIcon, text: r.of.label, end: () => `${r.of.count.toLocaleString("en")} show${r.of.count === 1 ? "" : "s"}`, href: `/browse?${r.of.query}` };
      case "person": {
        const { show: s, does, query: q } = r.of;
        return { key: r.key, icon: PersonIcon, pic: s && r.of.role === "character" ? { src: s.cover, color: s.color } : undefined, text: r.of.name, marks: r.of.marks, sub: r.of.role === "character" ? s && `In ${nameOf(s.title)}` : does, href: r.of.role === "person" && q ? `/browse?${q}` : s ? `/title/${s.id}` : "/browse" };
      }
      case "episode": return { key: r.key, pic: { src: r.of.cover, color: r.of.color }, text: r.of.name, marks: r.of.marks, sub: `${nameOf(r.of.title)}, episode ${r.of.ep}`, href: watchPath({ id: r.of.id, ep: r.of.ep }), does: "Play", second: { does: "Open the show", href: `/title/${r.of.id}` } };
      case "line": { const l = r.of; return { key: r.key, line: true, pic: { src: l.cover, color: l.color }, text: flat(l.line), marks: l.marks, sub: `${nameOf(l.title)}, episode ${l.ep} at ${mediaTime(l.s)}`, href: `/watch/${l.id}/${encodeURIComponent(l.ep)}?t=${Math.max(0, Math.floor(l.s) - 1)}`, does: "Play from here", second: { does: "Open the show", href: `/title/${l.id}` } }; }
      case "all": return { key: r.key, icon: SearchIcon, text: "Show all", href: `/browse?${r.of}` };
    }
  }
  const items = createMemo(() => new Map(list().flatMap((g) => g.rows.map((r) => [r.key, "kind" in r ? draw(r) : r] as const))));
  const rows = createMemo(() => [...items().keys()]);
  const heads = createMemo(() => new Map(list().map((g) => [`=${g.id}`, g.title])));
  /** Headings and rows by name, so that what stays on the list while typing is not made again. */
  const names = createMemo(() => list().flatMap((g) => [`=${g.id}`, ...g.rows.map((r) => r.key)]), undefined, { equals: (a, b) => a.length === b.length && a.every((x, i) => x === b[i]) });
  const row = (k: string) => untrack(items).get(k);
  const cur = createMemo(() => { const h = held(); return h !== undefined && items().has(h) ? h : rows()[0]; });
  const chosen = createSelector(cur);
  const now = () => { const k = cur(); return k === undefined ? undefined : items().get(k); };
  const waiting = () => shown() !== asked() || (coming() && !rows().length);
  const id = (k: string) => `found-${encodeURIComponent(k)}`;

  /** What must stay where it is: the chosen row, or in a list that was scrolled the last one in sight. */
  function holding(): string | undefined {
    if (listEl.scrollTop < 4) return untrack(held);
    const foot = listEl.getBoundingClientRect().bottom;
    return [...listEl.querySelectorAll<HTMLElement>("[data-k]")].findLast((e) => e.getBoundingClientRect().top < foot)?.dataset.k;
  }

  // Fetch the page behind the chosen row once it has been still for a moment. The first row wasn't chosen by
  // anybody yet, and what it needs may be a question to AniList, so it waits until the typing is over.
  createEffect(() => {
    const href = now()?.href;
    if (!href || !asked() || waiting() || (!held() && coming())) return;
    const t = setTimeout(() => { preload(href); intend(href); }, held() ? 150 : 600);
    onCleanup(() => clearTimeout(t));
  });
  const leave = (i: Item, to: { href?: string; run?: () => void }) => {
    if (asked()) keepRecent(remember(recent(), text().trim(), i.line ? `“${i.text}”` : i.key === "all" ? "All that fits" : i.text));
    props.onClose();
    if (to.href) void navigate(to.href); else to.run?.();
  };
  const choose = (i: Item) => { if (i.stay) i.run!(); else leave(i, i); };
  /** A change in place leaves the window open, so that its row can show it. */
  const other = (i: Item) => { const s = i.second; if (!s) choose(i); else if (s.run) s.run(); else leave(i, s); };
  const move = (d: number, round = true) => {
    const l = rows();
    if (!l.length) return;
    const at = l.indexOf(cur()!) + d;
    setHeld(l[round ? (at + l.length) % l.length : Math.max(0, Math.min(l.length - 1, at))]);
    // The first row brings its heading along.
    if (cur() === l[0]) listEl.scrollTop = 0; else document.getElementById(id(cur()!))?.scrollIntoView({ block: "nearest" });
  };
  let px = -1, py = -1;
  /** A list that changes under a pointer that lies still doesn't choose anything. */
  const point = (k: string, e: PointerEvent) => { const same = (px < 0 && !e.movementX && !e.movementY) || (e.clientX === px && e.clientY === py); px = e.clientX; py = e.clientY; if (!same && held() !== k) setHeld(k); };

  /** Said once the list has settled. */
  const [count, setCount] = createSignal("");
  createEffect(() => {
    const said = !asked() || waiting() || coming() ? "" : rows().length ? plural(rows().length, "result") : "Nothing found";
    const t = setTimeout(() => setCount(said), said ? 700 : 0);
    onCleanup(() => clearTimeout(t));
  });

  return (
    <Dialog label="Search" class="palette" onClose={props.onClose}>
      <div class="ask-in">
        <SearchIcon />
        <input ref={(el) => { field = el; queueMicrotask(() => { el.focus(); el.setSelectionRange(9999, 9999); }); }} value={text()} onInput={(e) => setText(e.currentTarget.value)}
          type="text" role="combobox" aria-expanded="true" aria-controls="found" aria-autocomplete="list" aria-activedescendant={cur() === undefined ? undefined : id(cur()!)} aria-label="Search shows, people, lines and settings"
          placeholder={narrow() ? "Shows, people, lines, settings" : "Search shows, people, lines and settings"} autocomplete="off" autocorrect="off" autocapitalize="off" spellcheck={false} enterkeyhint="go"
          onKeyDown={(e) => {
            if (e.isComposing) return;
            if (e.key === "ArrowDown" || (e.key === "n" && e.ctrlKey)) { e.preventDefault(); move(1); }
            else if (e.key === "ArrowUp" || (e.key === "p" && e.ctrlKey)) { e.preventDefault(); move(-1); }
            else if (e.key === "PageDown") { e.preventDefault(); move(6, false); }
            else if (e.key === "PageUp") { e.preventDefault(); move(-6, false); }
            else if (e.key === "Enter") {
              e.preventDefault();
              const f = e.metaKey || e.ctrlKey ? other : choose;
              const i = now();
              if (waiting()) hurry = f; else if (i) f(i);
            }
          }} />
        <button class="tool" aria-label="Close" title="Close" onClick={() => props.onClose()}><CloseIcon /></button>
      </div>
      <p class="sr" role="status">{count()}</p>
      <div class="found" id="found" role="listbox" aria-label="Results" ref={listEl} aria-busy={waiting()}>
        <For each={names()}>{(k) => {
          if (k[0] === "=") { const head = createMemo((was: string) => heads().get(k) ?? was, ""); return <div class="kind" role="presentation">{head()}</div>; }
          // A row that has just gone keeps its last look until it is taken off.
          const i = createMemo((was: Item) => items().get(k) ?? was, items().get(k)!);
          return (
            <div class="hit" role="presentation" data-k={k} classList={{ on: chosen(k), line: i().line }} onPointerMove={(e) => point(k, e)}>
              <a id={id(k)} role="option" aria-selected={chosen(k)} tabindex="-1" href={i().href ?? "#"} onClick={(e) => { if (i().href && (e.metaKey || e.ctrlKey)) return; e.preventDefault(); choose(i()); }}>
                <Show when={i().pic} fallback={<span class="sign-of">{i().icon?.()}</span>}>{(p) => <Pic src={p().src} color={p().color} eager />}</Show>
                <span class="what">
                  <Show when={i().line} fallback={<b classList={{ part: !!i().marks?.length }}><Marked text={i().text} marks={i().marks} /></b>}><span class="voice voice-inline"><Marked text={i().text} marks={i().marks} /></span></Show>
                  <Show when={i().also || i().sub}><span class="under-it"><Show when={i().also}>{(a) => <span class="part"><Marked text={a().name} marks={a().marks} /></span>}</Show><Show when={i().sub}><span>{i().sub}</span></Show></span></Show>
                </span>
                <Show when={i().end?.()}>{(end) => <span class="end">{end()}</span>}</Show>
                <Show when={i().keys}><kbd class="cap">{i().keys}</kbd></Show>
              </a>
              <Show when={i().second?.icon}>{(icon) => <button class="tool" tabindex="-1" title={i().second!.does} aria-label={`${i().second!.does}: ${i().text}`} onClick={() => { other(i()); field.focus(); }}>{icon()()}</button>}</Show>
            </div>
          );
        }}</For>
        <Show when={trouble() || !rows().length}>
          <div class="nohit">
            <Show when={trouble()} fallback={
              <Show when={!waiting()} fallback={<span>Looking…</span>}>
                <Show when={speaking()} fallback={<><Say text="Nothing by that name." size="inline" /><p>Fewer letters or another name for it may do. The original Japanese one works too.</p></>}>
                  <Show when={query()} fallback={<><Say text="What did they say?" size="inline" /><p>Type part of a line from anything you’ve watched. It opens at that second.</p></>}>
                    <Say text="Nobody has said that yet." size="inline" /><p>Only lines from episodes you’ve watched here are searched.</p>
                  </Show>
                </Show>
              </Show>}>{(t) => <span>{t()}</span>}</Show>
          </div>
        </Show>
      </div>
      <div class="hints" aria-hidden="true">
        <Show when={now()}>{(i) => <span><kbd class="cap">↵</kbd>{i().does ?? "Open"}</span>}</Show>
        <Show when={now()?.second}>{(s) => <span><kbd class="cap">{cmd("↵")}</kbd>{s().does}</span>}</Show>
        <span class="far"><kbd class="cap">"</kbd>Only lines</span><span><kbd class="cap">Esc</kbd>Close</span>
      </div>
    </Dialog>
  );
}
