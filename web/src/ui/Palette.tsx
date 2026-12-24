import { createEffect, createMemo, createSignal, For, onCleanup, Show, type JSX } from "solid-js";
import { openShortcuts } from "../App";
import { api, asFailure, isAbort } from "../lib/api";
import { alone } from "../lib/app";
import { homeQ, libraryQ, searchQ } from "../lib/data";
import { intend } from "../lib/handoff";
import { cmd } from "../lib/platform";
import { navigate, preload } from "../lib/router";
import { demo, doctor, nameOf, setAskAniCli, setSettings, settings, theme, toast } from "../lib/state";
import { mediaTime } from "../lib/time";
import { watchPath } from "../lib/queue";
import type { Card, Entry, Quote, Resume } from "../lib/types";
import { Dialog, Pic, amount } from "./bits";
import { BrowseIcon, CheckIcon, ClockIcon, CloseIcon, DownIcon, EyeIcon, HomeIcon, KeysIcon, LibraryIcon, PlusIcon, QuoteIcon, SearchIcon, SettingsIcon, ThemeIcon, VoiceIcon, WeekIcon } from "./icons";
import Say from "./Say";
import "./palette.css";

type Group = "Keep watching" | "Shows" | "Lines" | "Go to" | "Do";
interface Item {
  key: string;
  group: Group;
  icon?: () => JSX.Element;
  href?: string;
  run?: () => void;
  card?: Card;
  quote?: Quote;
  text: string;
  sub?: string;
  /** What stands at the end of the row. */
  end?: string;
  keys?: string;
  /** Extra words to find a command by. */
  also?: string;
}

const fold = (s: string) => s.normalize("NFKD").replace(/\p{M}/gu, "").toLowerCase();
const QUOTE = /^["“”„«「『]/;
const titles = new Map<string, Card[]>();
const lines = new Map<string, Quote[]>();
const keep = <T,>(m: Map<string, T>, k: string, v: T) => { m.set(k, v); if (m.size > 60) m.delete(m.keys().next().value!); };

/** Every show already in memory, so typing finds something before any answer comes back. */
function known(): Card[] {
  const seen = new Map<number, Card>();
  const add = (c: Card) => { if (!seen.has(c.id)) seen.set(c.id, c); };
  homeQ.peek()?.resume.forEach((r) => add(r.card));
  libraryQ.peek()?.items.forEach(add);
  homeQ.peek()?.shelves.forEach((s) => s.items.forEach(add));
  searchQ.peek("sort=trending")?.items.forEach(add);
  for (const l of titles.values()) l.forEach(add);
  return [...seen.values()];
}
function nearby(q: string, pool: Card[]): Card[] {
  const words = fold(q).split(/\s+/).filter(Boolean);
  return pool.map((c) => {
    const names = [c.title.main, c.title.romaji, c.title.native].map(fold);
    if (!words.every((w) => names.some((n) => n.includes(w)))) return [0, c] as const;
    return [names.some((n) => n.startsWith(words[0])) ? 3 : names.some((n) => n.split(/[^\p{L}\p{N}]+/u).some((p) => p.startsWith(words[0]))) ? 2 : 1, c] as const;
  }).filter(([s]) => s).sort((a, b) => b[0] - a[0]).slice(0, 8).map(([, c]) => c);
}

function commands(resume: Resume[]): Item[] {
  const s = settings();
  const go = (key: string, href: string, text: string, icon: Item["icon"], also: string, app?: string): Item => ({ key, group: "Go to", href, text, icon, also, keys: alone ? app : undefined });
  const act = (key: string, text: string, icon: Item["icon"], also: string, run: () => void, keys?: string): Item => ({ key, group: "Do", run, text, icon, also, keys });
  const list: (Item | false | undefined)[] = [
    ...resume.slice(0, 4).map((r): Item => ({ key: `go${r.card.id}`, group: "Keep watching", href: watchPath({ id: r.card.id, ep: r.ep, mode: r.mode }), card: r.card, text: nameOf(r.card.title), sub: r.card.format === "MOVIE" ? "Film" : `Episode ${r.ep}`, end: r.kind === "paused" ? `Resume ${mediaTime(r.pos)}` : "Play", also: "resume play continue watch" })),
    go("home", "/", "Home", HomeIcon, "start tonight", cmd("1")),
    go("browse", "/browse", "Browse", BrowseIcon, "everything filter genre season find", cmd("2")),
    go("week", "/week", "Week", WeekIcon, "this week’s episodes calendar schedule airing", cmd("3")),
    go("library", "/library", "Library", LibraryIcon, "your list watching", cmd("4")),
    go("downloads", "/downloads", "Downloads", DownIcon, "offline files", cmd("5")),
    go("lines", "/library/lines", "Saved lines", QuoteIcon, "quotes"),
    go("history", "/library/history", "History", ClockIcon, "watched recent"),
    go("settings", "/settings", "Settings", SettingsIcon, "preferences options subtitles", cmd(",")),
    go("tools", "/settings#tools", "ani-cli and other tools", CheckIcon, "check doctor mpv iina vlc update"),
    !demo() && doctor()?.ready === false && act("get", "Get ani-cli", DownIcon, "install", () => setAskAniCli(true)),
    act("theme", theme() === "dark" ? "Use the light theme" : "Use the dark theme", ThemeIcon, "appearance mode colour color", () => setSettings({ theme: theme() === "dark" ? "light" : "dark" })),
    act("mode", s.mode === "sub" ? "Prefer dubs" : "Prefer subs", VoiceIcon, "sub dub language audio", () => { setSettings({ mode: s.mode === "sub" ? "dub" : "sub" }); toast(s.mode === "sub" ? "Dubs first from now on." : "Subs first from now on."); }),
    act("spoilers", s.hideSpoilers ? "Show episode titles, pictures and lines" : "Hide spoilers", EyeIcon, "spoilers", () => { setSettings({ hideSpoilers: !s.hideSpoilers }); toast(s.hideSpoilers ? "Episode titles, pictures and lines are all shown." : "What you haven’t watched stays covered."); }),
    { key: "import", group: "Do", href: "/library?import", text: "Import a list from AniList", icon: PlusIcon, also: "sync mal" },
    act("keys", "Keyboard shortcuts", KeysIcon, "help keys", openShortcuts, "?"),
  ];
  return list.filter((x): x is Item => !!x);
}

const STATUS: Record<Entry["status"], string> = { watching: "Watching", planned: "Planned", completed: "Completed", paused: "Paused", dropped: "Dropped" };
/** "Watching, ep 7": where a show stands in the library. */
const standing = (e?: Entry) => e && `${STATUS[e.status]}${(e.status === "watching" || e.status === "paused") && (e.nextEp || e.ep) ? `, ep ${e.nextEp || e.ep}` : ""}`;

export default function Palette(props: { start: string; onClose: () => void }) {
  const [text, setText] = createSignal(props.start);
  const [found, setFound] = createSignal<Card[]>([]);
  const [said, setSaid] = createSignal<Quote[]>([]);
  const [asked, setAsked] = createSignal("");
  const [trouble, setTrouble] = createSignal("");
  const [at, setAt] = createSignal(0);
  let listEl!: HTMLDivElement;
  const home = homeQ.use();
  const lib = libraryQ.use();
  const all = createMemo(() => commands(home.data()?.resume ?? []));
  const pool = known();
  const entries = createMemo(() => new Map(lib.data()?.items.map((c) => [c.id, c.entry])));
  /** One row for one card, so what stays in the list while typing is not drawn again. */
  const rows = new WeakMap<Card, Item>();
  const rowOf = (c: Card): Item => {
    let i = rows.get(c);
    if (!i) rows.set(c, (i = { key: `t${c.id}`, group: "Shows", href: `/title/${c.id}`, card: c, text: nameOf(c.title), sub: [c.format === "MOVIE" ? "Film" : amount(c), c.year].filter(Boolean).join(", ") }));
    return i;
  };

  const speaking = () => QUOTE.test(text().trimStart());
  const query = createMemo(() => text().trim().replace(QUOTE, "").replace(/["“”」』»]$/, "").trim());

  createEffect(() => {
    const q = query();
    const quoted = speaking();
    setAt(0);
    setTrouble("");
    if (!q) { setFound([]); setSaid([]); setAsked(""); return; }
    const k = fold(q);
    if (quoted) {
      const hit = lines.get(k);
      if (hit) { setSaid(hit); setAsked(k); return; }
    } else {
      const hit = titles.get(k);
      if (hit) { setFound(hit); setAsked(k); return; }
      // Something at once: what we know, narrowed from what was on screen.
      setFound((old) => nearby(q, [...old, ...pool.filter((c) => !old.some((o) => o.id === c.id))]));
    }
    const stop = new AbortController();
    const t = setTimeout(async () => {
      try {
        if (quoted) { const r = await api.quotes(q, 20, stop.signal); keep(lines, k, r); setSaid(r); }
        else { const r = await api.search({ q, sort: "match" }, stop.signal); 
          // AniList only matches whole words, so "vin" finds nothing there. What we know stays first and in place.
          const cut = [...nearby(q, pool), ...r.items].filter((c, i, a) => a.findIndex((o) => o.id === c.id) === i).slice(0, 12);
          keep(titles, k, cut);
          setFound(cut);
        }
        setAsked(k);
      } catch (e) { if (!isAbort(e)) { setTrouble(asFailure(e).message); setAsked(k); } }
    }, quoted ? 40 : 130);
    onCleanup(() => { clearTimeout(t); stop.abort(); });
  });

  const items = createMemo((): Item[] => {
    const q = query();
    if (speaking()) return said().map((l) => ({ key: l.key, group: "Lines", quote: l, href: `/watch/${l.id}/${encodeURIComponent(l.ep)}?t=${Math.max(0, Math.floor(l.s) - 1)}`, text: l.line }));
    const words = fold(q).split(/\s+/).filter(Boolean);
    const cmd = words.length ? all().filter((c) => { const hay = fold(`${c.text} ${c.also ?? ""}`); return words.every((w) => hay.split(/[^\p{L}\p{N}-]+/u).some((p) => p.startsWith(w))); }).slice(0, 5) : all();
    const shows = found().map(rowOf);
    return [...shows, ...cmd];
  }, undefined, { equals: (a, b) => a.length === b.length && a.every((x, i) => x.key === b[i].key) });
  const cur = () => Math.min(at(), items().length - 1);
  const waiting = () => !!query() && asked() !== fold(query());

  // Fetch the page behind the highlighted row once it has been still for a moment.
  createEffect(() => {
    const href = items()[cur()]?.href;
    if (!href || !query()) return;
    const t = setTimeout(() => { preload(href); intend(href); }, 150);
    onCleanup(() => clearTimeout(t));
  });
  const choose = (i: Item) => { props.onClose(); if (i.href) void navigate(i.href); else i.run?.(); };
  const move = (d: number) => {
    const n = items().length;
    if (!n) return;
    setAt((cur() + d + n) % n);
    listEl.querySelector(`[data-i="${cur()}"]`)?.scrollIntoView({ block: "nearest" });
  };

  return (
    <Dialog label="Search" class="palette" onClose={props.onClose}>
      <div class="ask-in">
        <SearchIcon />
        <input ref={(el) => { queueMicrotask(() => { el.focus(); el.setSelectionRange(9999, 9999); }); }} value={text()} onInput={(e) => setText(e.currentTarget.value)}
          type="text" role="combobox" aria-expanded="true" aria-controls="found" aria-autocomplete="list" aria-activedescendant={items().length ? `found-${cur()}` : undefined} aria-label="Search titles, lines and commands"
          placeholder={'Search titles, or type " to find a line'} autocomplete="off" autocorrect="off" autocapitalize="off" spellcheck={false} enterkeyhint="go"
          onKeyDown={(e) => {
            if (e.isComposing) return;
            if (e.key === "ArrowDown" || (e.key === "n" && e.ctrlKey)) { e.preventDefault(); move(1); }
            else if (e.key === "ArrowUp" || (e.key === "p" && e.ctrlKey)) { e.preventDefault(); move(-1); }
            else if (e.key === "PageDown") { e.preventDefault(); move(Math.min(6, items().length - 1 - cur())); }
            else if (e.key === "PageUp") { e.preventDefault(); move(-Math.min(6, cur())); }
            else if (e.key === "Enter") { e.preventDefault(); const i = items()[cur()]; if (i) choose(i); }
          }} />
        <button class="tool" aria-label="Close" title="Close" onClick={() => props.onClose()}><CloseIcon /></button>
      </div>
      <div class="found" id="found" role="listbox" aria-label="Results" ref={listEl} aria-busy={waiting()}>
        <For each={items()}>{(i, n) => (<>
          <Show when={items()[n() - 1]?.group !== i.group}><div class="kind" role="presentation">{i.group}</div></Show>
          <a id={`found-${n()}`} data-i={n()} role="option" aria-selected={n() === cur()} tabindex="-1" class="hit" classList={{ on: n() === cur(), line: !!i.quote }}
            href={i.href ?? "#"} onPointerMove={() => { if (cur() !== n()) setAt(n()); }} onClick={(e) => { if (e.metaKey || e.ctrlKey) return; e.preventDefault(); choose(i); }}>
            <Show when={i.quote} fallback={<>
              <Show when={i.card} fallback={<span class="sign-of">{i.icon?.()}</span>}>{(c) => <Pic src={c().coverSmall || c().cover} color={c().color} title={c().title} eager />}</Show>
              <span class="what"><b>{i.text}</b><Show when={i.sub}><span>{i.sub}</span></Show></span>
              <Show when={i.end ?? (i.group === "Shows" && standing(entries().get(i.card!.id) ?? i.card!.entry))}>{(end) => <span class="end">{end()}</span>}</Show>
              <Show when={i.keys}><kbd class="cap">{i.keys}</kbd></Show>
            </>}>
              {(l) => <><Pic src={l().cover} color={l().color} eager /><span class="what"><Say text={l().line} size="inline" /><span>{nameOf(l().title)}, episode {l().ep} at {mediaTime(l().s)}</span></span></>}
            </Show>
          </a>
        </>)}</For>
        <Show when={!items().length}>
          <div class="nohit">
            <Show when={trouble()} fallback={
              <Show when={!waiting()} fallback={<span>Looking…</span>}>
                <Show when={speaking()} fallback={<><Say text="No show by that name." size="inline" /><p>Another spelling may help. The original Japanese name works too.</p></>}>
                  <Show when={query()} fallback={<><Say text="What did they say?" size="inline" /><p>Type part of a line from anything you’ve watched. It opens at that second.</p></>}>
                    <Say text="Nobody has said that yet." size="inline" /><p>Only lines from episodes you’ve watched here are searched.</p>
                  </Show>
                </Show>
              </Show>}>{(t) => <span>{t()}</span>}</Show>
          </div>
        </Show>
      </div>
      <div class="hints" aria-hidden="true"><span><kbd class="cap">↵</kbd>Open</span><span><kbd class="cap">↑</kbd><kbd class="cap">↓</kbd>Move</span><span><kbd class="cap">"</kbd>Find a line</span><span><kbd class="cap">Esc</kbd>Close</span></div>
    </Dialog>
  );
}
