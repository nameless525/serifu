import { createEffect, createMemo, createSignal, ErrorBoundary, For, lazy, onCleanup, onMount, Show, untrack, type Component, type JSX } from "solid-js";
import { Dynamic } from "solid-js/web";
import { alone, far, inApp } from "./lib/app";
import { startArrows } from "./lib/focus";
import { going } from "./lib/downloads";
import { narrow } from "./lib/layout";
import { A, back, settled, trail, useRoute, viewOf } from "./lib/router";
import { cmd, guest, os, phone } from "./lib/platform";
import { askAniCli, connected, dropToast, online, setAskAniCli, toasts } from "./lib/state";
import type { Mode } from "./lib/types";
import { DownloadMark } from "./ui/DownloadButton";
import { BackIcon, BrowseIcon, DownIcon, ForwardIcon, HomeIcon, LibraryIcon, SearchIcon, SettingsIcon, WeekIcon } from "./ui/icons";

const Palette = lazy(() => import("./ui/Palette"));
const Shortcuts = lazy(() => import("./ui/Shortcuts"));
const GetAniCli = lazy(() => import("./ui/GetAniCli"));

/** What the palette starts with, or undefined while it is closed. */
const [asking, setAsking] = createSignal<string>();
export const openPalette = (text = "") => setAsking(text);
const [sheet, setSheet] = createSignal(false);
export const openShortcuts = () => { if (!phone) setSheet(true); };
/** For the menus of the Mac app. */
export const togglePalette = () => setAsking((a) => (a === undefined ? "" : undefined));
export const closeSheets = () => { setAsking(undefined); setSheet(false); setAskAniCli(false); };

export const cmdK = cmd("K");

/** The download under way, else the first that waits. Its ring is on the rail. */
const current = () => going().find((d) => d.state === "downloading") ?? going()[0];
const DownloadsIcon = () => <Show when={current()} fallback={<DownIcon />}>{(d) => <DownloadMark d={d()} />}</Show>;
const tabs: [string, string, string, () => JSX.Element][] = [
  ["home", "/", "Home", HomeIcon], ["browse", "/browse", "Browse", BrowseIcon], ["week", "/week", "Week", WeekIcon],
  ["library", "/library", "Library", LibraryIcon], ["downloads", "/downloads", "Downloads", DownloadsIcon],
];

export default function App(): JSX.Element {
  const route = useRoute();
  const def = createMemo(() => route().def);
  const watching = () => route().path.startsWith("/watch/");
  createEffect(() => {
    document.body.classList.toggle("watching", watching());
    if (watching()) untrack(toasts).forEach((t) => t.action && dropToast(t.id)); // they offer to go somewhere, and would lie on the picture
  });
  /** The bar is clear over the big picture of these pages, until it is scrolled. */
  const art = () => route().path === "/" || route().path.startsWith("/title/");
  const [scrolled, setScrolled] = createSignal(false);
  const clear = () => art() && !scrolled();
  if (phone) createEffect(() => document.documentElement.toggleAttribute("data-over", clear()));

  startArrows(() => !watching());
  const keys = (e: KeyboardEvent) => {
    if ((os === "mac" ? e.metaKey : e.ctrlKey) && e.key.toLowerCase() === "k") { e.preventDefault(); togglePalette(); return; }
    if (asking() !== undefined && e.key.length === 1 && !e.metaKey && !e.ctrlKey && !document.querySelector(".palette")) { e.preventDefault(); setAsking((a) => a + e.key); return; } // typed before the palette's code arrived
    if (watching() || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
    if ((e.target as Element).closest?.("input:not([type=checkbox], [type=radio], [type=range]), textarea, select, dialog")) return;
    if (e.key === "/") { e.preventDefault(); setAsking(""); }
    else if (e.key === '"' || e.key === "“") { e.preventDefault(); setAsking('"'); }
    else if (e.key === "?") { e.preventDefault(); openShortcuts(); }
  };
  onMount(() => {
    addEventListener("keydown", keys);
    onCleanup(() => removeEventListener("keydown", keys));
    const io = new IntersectionObserver(([e]) => setScrolled(!e.isIntersecting));
    io.observe(edge);
    onCleanup(() => io.disconnect());
    // The palette should open on the first press without waiting for its code.
    setTimeout(() => void import("./ui/Palette"), 1200);
  });

  let edge!: HTMLElement;
  return (
    <>
      <i ref={edge} class="edge" aria-hidden="true" />
      <a class="skiplink" href="#main" onClick={(e) => { e.preventDefault(); document.querySelector<HTMLElement>("main")?.focus(); }}>Go to the page</a>
      <Show when={!watching()}>
        <nav class="spine" aria-label="Main">
          <a class="mark" href="/" aria-label="Serifu, home" tabindex={-1} />
          <For each={tabs}>{([id, href, label, Icon]) => <A href={href} class="tab" current={def()?.tab === id} data-nav><Icon />{label}</A>}</For>
          <Show when={!narrow()}><A href="/settings" class="tab end" current={def()?.tab === "settings"} data-nav><SettingsIcon />Settings</A></Show>
        </nav>
        <div class="topbar" classList={{ off: scrolled(), clear: clear(), night: clear() }}>
          <Show when={alone && (!narrow() || (phone && !def()?.tab))}>
            <span class="trail">
              <button class="tool" aria-label="Back" title="Back" disabled={!phone && !trail().back} onClick={() => back()}><BackIcon /></button>
              <Show when={!narrow()}><button class="tool" aria-label="Forward" title="Forward" disabled={!trail().forward} onClick={() => history.forward()}><ForwardIcon /></button></Show>
            </span>
          </Show>
          <button class="find" onClick={() => setAsking("")} aria-haspopup="dialog">
            <SearchIcon /><span>{narrow() ? "Search" : "Search shows, people, lines and settings"}</span><kbd>{cmdK}</kbd>
          </button>
          <Show when={narrow()}><A href="/settings" class="tool last" current={def()?.tab === "settings"} aria-label="Settings" title="Settings"><SettingsIcon /></A></Show>
        </div>
      </Show>

      <Show when={settled()}>
        <Show when={def()} fallback={<Missing />} keyed>
          {(d) => (
            <ErrorBoundary fallback={(e, reset) => <Broke error={e} reset={reset} />}>
              <Dynamic component={viewOf(d) as unknown as Component<Record<string, unknown>>} {...pageProps()} />
            </ErrorBoundary>
          )}
        </Show>
      </Show>

      <Show when={!connected() || !(guest || online())}>
        <div class="notice" role="status">
          {far.words?.() ?? (connected() ? <><b>No internet.</b><span>Your library and finished downloads still work.</span></> : <><b>Serifu has stopped.</b><span>{inApp ? "It is being started again. If this stays, " + (phone ? "close" : "quit") + " Serifu and open it once more." : "Open it again and this page will pick up where it was."}</span></>)}
        </div>
      </Show>
      <div class="toasts" role="status" aria-live="polite">
        <For each={toasts()}>{(t) => (
          <div class="toast"><span>{t.text}</span>{t.action && <button onClick={() => { t.action!.run(); dropToast(t.id); }}>{t.action.label}</button>}</div>
        )}</For>
      </div>

      <Show when={asking() !== undefined}><Palette start={asking()!} onClose={() => setAsking(undefined)} /></Show>
      <Show when={sheet()}><Shortcuts onClose={() => setSheet(false)} /></Show>
      <Show when={askAniCli()}><GetAniCli onClose={() => setAskAniCli(false)} /></Show>
    </>
  );
}

/** Pages read the route themselves. Only the player takes props, and they change in place. */
function pageProps(): Record<string, unknown> {
  const route = useRoute();
  return {
    get id() { return Number(route().params.id); },
    get ep() { return route().params.ep; },
    get mode() { return (route().query.get("mode") as Mode | null) ?? undefined; },
    get t() { const t = route().query.get("t"); return t === null ? undefined : Number(t); },
    get queue() { return route().query.get("queue") ?? undefined; },
  };
}

function Missing() {
  return (
    <main id="main" tabindex="-1">
      <header class="pagehead"><h1>This page doesn’t exist</h1></header>
      <section><a class="btn small" href="/">Go home</a></section>
    </main>
  );
}
function Broke(props: { error: unknown; reset: () => void }) {
  console.error(props.error);
  return (
    <main id="main" tabindex="-1">
      <header class="pagehead"><h1>This page stopped working</h1></header>
      <section><p style="color:var(--ink-2);margin-bottom:16px">{props.error instanceof Error ? props.error.message : String(props.error)}</p><button class="btn small" onClick={() => props.reset()}>Show it again</button>{" "}<a class="btn small" href="/">Go home</a></section>
    </main>
  );
}
