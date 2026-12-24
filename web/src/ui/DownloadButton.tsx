import { createMemo, createSignal, Show } from "solid-js";
import { again, download, downloadOf, erase, isGoing, isHere, playPath, progressText, reveal, stop } from "../lib/downloads";
import { REVEAL } from "../lib/platform";
import { navigate } from "../lib/router";
import { nameOf } from "../lib/state";
import type { Download, Mode, Title } from "../lib/types";
import { DownDoneIcon, DownFailIcon, DownIcon, FolderIcon, PlayIcon, StopIcon, TrashIcon } from "./icons";
import Menu, { type Choice } from "./Menu";


/** The arrow, the ring that fills around it, the tick. Also in the rail, for all of them together. */
export function DownloadMark(props: { d?: Pick<Download, "state" | "pct" | "missing"> }) {
  const state = () => (props.d?.state === "cancelled" || (props.d?.state === "done" && props.d.missing) ? undefined : props.d?.state);
  const busy = () => state() === "queued" || state() === "finding" || state() === "downloading";
  return (
    <span class={`dm ${state() ?? ""}`} classList={{ busy: busy() }}>
      <Show when={busy()}><svg class="ring" viewBox="0 0 32 32" aria-hidden="true"><circle cx="16" cy="16" r="14" /><circle class="fill" cx="16" cy="16" r="14" pathLength="100" stroke-dasharray={`${state() === "downloading" ? Math.max(3, props.d!.pct ?? 3) : 25} 100`} /></svg></Show>
      <Show when={state() === "done"} fallback={<Show when={state() === "failed"} fallback={<DownIcon />}><DownFailIcon /></Show>}><DownDoneIcon /></Show>
    </span>
  );
}

/**
 * One press downloads this episode. After that the button is the download: how far it is, and what can be
 * done with it. `text` writes beside the icon what a press does.
 */
export default function DownloadButton(props: { show: { id: number; title: Title }; ep: string; mode: Mode; class?: string; text?: boolean; film?: boolean }) {
  const d = createMemo(() => downloadOf(props.show.id, props.ep, props.mode));
  const [open, setOpen] = createSignal(false);
  let el!: HTMLButtonElement;
  const what = () => (props.film ? "the film" : `episode ${props.ep}`);
  const label = () => {
    const x = d();
    if (isGoing(x)) return `Downloading ${what()}: ${progressText(x!)}`;
    if (isHere(x)) return `${props.film ? "The film" : `Episode ${props.ep}`} is downloaded`;
    if (x?.state === "failed") return `Try to download ${what()} again. ${progressText(x)}`;
    return `Download ${what()}`;
  };
  const word = () => { const x = d(); return isHere(x) ? "Downloaded" : x?.state === "downloading" ? `${Math.round(x.pct ?? 0)}%` : isGoing(x) ? "Starting" : x?.state === "failed" ? "Try again" : "Download"; };
  const press = () => { const x = d(); if (isGoing(x) || isHere(x)) setOpen(true); else if (x?.state === "failed") void again(x); else void download(props.show, [props.ep], props.mode); };
  const items = (x: Download): Choice[] => isGoing(x)
    ? [{ label: "Stop", icon: StopIcon, run: () => void stop(x) }]
    : [
      { label: "Play", icon: PlayIcon, run: () => void navigate(playPath(x)) },
      { label: REVEAL, icon: FolderIcon, run: () => void reveal(x) },
      { label: "Delete the file", icon: TrashIcon, bad: true, sure: "Delete it for good", run: () => void erase(x) },
    ];
  return (
    <>
      <button ref={el} type="button" data-nav class={props.class ?? "tool"} classList={{ busy: isGoing(d()), here: isHere(d()), failed: d()?.state === "failed" }} aria-label={label()} title={label()} aria-haspopup={isGoing(d()) || isHere(d()) ? "menu" : undefined}
        onClick={(e) => { e.preventDefault(); e.stopPropagation(); press(); }}>
        <DownloadMark d={d()} /><Show when={props.text}><span class="word">{word()}</span></Show>
      </button>
      <Show when={open() && d()}>{(x) => <Menu label={`${nameOf(props.show.title)}, ${what()}`} note={progressText(x())} from={el} items={items(x())} onClose={() => setOpen(false)} />}</Show>
    </>
  );
}
