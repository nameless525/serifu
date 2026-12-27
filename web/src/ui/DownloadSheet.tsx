import { createMemo, createSignal, For, Show, type JSX } from "solid-js";
import { download, downloadOf, isGoing, isHere, lacking } from "../lib/downloads";
import { desk, guest } from "../lib/platform";
import { nameOf, settings } from "../lib/state";
import { plural } from "../lib/time";
import type { Media, Mode, Settings } from "../lib/types";
import { Dialog, SheetHead } from "./bits";
import "../pages/downloads.css";

type Which = "next" | "fresh" | "range";
type Quality = Settings["downloadQuality"];

/** "~/Movies/Serifu" */
export const shortDir = (dir: string) => dir.replace(/^\/(Users|home)\/[^/]+/, "~");

/** Several episodes at once: which, in what quality and language. `from` opens it on everything from there on. */
export default function DownloadSheet(props: { m: Media; mode: Mode; next?: string; from?: string; onClose: () => void }) {
  const out = createMemo(() => props.m.eps.filter((e) => e.aired).map((e) => e.n));
  const [mode, setMode] = createSignal(props.mode);
  const [quality, setQuality] = createSignal<Quality>(settings().downloadQuality ?? "best");
  /** There, or on its way there. */
  const has = (n: string) => { const d = downloadOf(props.m.id, n, mode()); return isHere(d) || isGoing(d); };

  const fresh = createMemo(() => { const done = new Set(props.m.progress.filter((p) => p.done).map((p) => p.ep)); return out().filter((n) => !done.has(n)); });
  /** The next one to watch that isn't here yet. */
  const next = createMemo(() => { const i = props.next === undefined ? -1 : out().indexOf(props.next); return i < 0 ? undefined : out().slice(i).find((n) => !has(n)); });
  const [which, setWhich] = createSignal<Which>(props.from ? "range" : next() ? "next" : fresh().length ? "fresh" : "range");
  const [from, setFrom] = createSignal(props.from ?? props.next ?? out()[0] ?? "1");
  const [to, setTo] = createSignal(out().at(-1) ?? "1");
  const chosen = createMemo(() => which() === "next" ? [next()].filter((n) => n !== undefined) : which() === "fresh" ? fresh()
    : out().filter((n) => from().trim() && to().trim() && Number(n) >= Number(from()) && Number(n) <= Number(to())));
  const eps = createMemo(() => chosen().filter((n) => !has(n)));
  const left = () => {
    const n = chosen().length - eps().length;
    const there = chosen().filter((x) => isHere(downloadOf(props.m.id, x, mode()))).length;
    if (!n) return "";
    const be = (k: number) => (k === 1 ? "is" : "are");
    return there === n ? `${n} ${be(n)} already here.` : !there ? `${n} ${be(n)} already on ${n === 1 ? "its" : "their"} way.` : `${there} ${be(there)} already here and ${n - there} ${be(n - there)} on the way.`;
  };
  const noDub = () => !!props.m.has?.dub && !props.m.has.dub.length;

  const go = () => {
    const list = eps();
    if (!list.length) return;
    // What can go wrong is told in a toast, and nothing under a sheet can be pressed.
    props.onClose();
    void download(props.m, list, mode(), quality());
  };
  const Radio = (p: { v: Which; children: JSX.Element }) => <label class="radio"><input type="radio" name="which" checked={which() === p.v} onChange={() => setWhich(p.v)} />{p.children}</label>;
  const End = (p: { label: string; value: string; set: (v: string) => void }) => (
    <input class="field num" aria-label={p.label} inputmode="decimal" autocomplete="off" value={p.value} onFocus={(e) => { setWhich("range"); e.currentTarget.select(); }} onInput={(e) => p.set(e.currentTarget.value)} />
  );
  return (
    <Dialog label={`Download ${nameOf(props.m.title)}`} onClose={props.onClose}>
      <form class="sheet dsheet" onSubmit={(e) => { e.preventDefault(); go(); }}>
        <SheetHead title={`Download ${nameOf(props.m.title)}`} onClose={props.onClose} />
        <fieldset class="radios"><legend class="sr">Which episodes</legend>
          <Show when={next()}>{(n) => <Radio v="next">{n() === props.next ? "The next one" : "The next one that isn’t here"}<i>Episode {n()}</i></Radio>}</Show>
          <Show when={fresh().length > 1}><Radio v="fresh">{fresh().length === out().length ? `All ${out().length} episodes` : `All ${fresh().length} you haven’t watched`}</Radio></Show>
          <div class="span"><Radio v="range">Choose</Radio><span><End label="From episode" value={from()} set={setFrom} />to<End label="To episode" value={to()} set={setTo} /></span></div>
        </fieldset>
        <div class="picks">
          <span id="dq">Quality</span>
          <div class="seg small" role="group" aria-labelledby="dq"><For each={["best", "1080", "720", "480"] as Quality[]}>{(q) => <button type="button" aria-pressed={quality() === q} onClick={() => setQuality(q)}>{q === "best" ? "Best" : `${q}p`}</button>}</For></div>
          <Show when={!noDub()}>
            <span id="dl">Language</span>
            <div class="seg small" role="group" aria-labelledby="dl"><button type="button" aria-pressed={mode() === "sub"} onClick={() => setMode("sub")}>Sub</button><button type="button" aria-pressed={mode() === "dub"} onClick={() => setMode("dub")}>Dub</button></div>
          </Show>
        </div>
        <div class="finish">
          <Show when={lacking().length}><p>{lacking().map((t) => t.name).join(" and ")} {lacking().length > 1 ? "are" : "is"} needed for downloads. <Show when={!guest} fallback="It has to be installed on your computer."><a class="text" href="/settings#tools" onClick={() => props.onClose()}>See how to get {lacking().length > 1 ? "them" : "it"}</a></Show></p></Show>
          <Show when={left()}><p role="status">{left()}</p></Show>
          <button class="go" disabled={!eps().length}>{eps().length === 1 ? `Download episode ${eps()[0]}` : eps().length ? `Download ${plural(eps().length, "episode")}` : chosen().length ? "Nothing left to download" : "No such episodes"}</button>
          <Show when={desk && settings().downloadDir}>{(d) => <p class="quiet">Saved in {shortDir(d())}</p>}</Show>
        </div>
      </form>
    </Dialog>
  );
}
