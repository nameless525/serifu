/** Downloads as the rest of the page sees them: by episode, and with one call to start them. */
import { createMemo, createRoot, untrack } from "solid-js";
import { api, asFailure } from "./api";
import { downloadsQ } from "./data";
import { far } from "./app";
import { guest } from "./platform";
import { navigate } from "./router";
import { demo, doctor, nameOf, needAniCli, on, settings, toast } from "./state";
import { plural } from "./time";
import { watchPath } from "./queue";
import type { Download, Mode, Settings, Title } from "./types";

export const GOING: Download["state"][] = ["downloading", "finding", "queued"];
export const isGoing = (d?: Download) => !!d && GOING.includes(d.state);
/** Finished, and its file is still where it was put. */
export const isHere = (d?: Download) => d?.state === "done" && !d.missing;
export const keyOf = (id: number, ep: string, mode: Mode) => `${id}-${ep}-${mode}`;

const table = createRoot(() => {
  const live = downloadsQ.use();
  const by = createMemo(() => new Map((live.data() ?? []).map((d) => [d.key, d])));
  const going = createMemo(() => (live.data() ?? []).filter(isGoing));
  return { by, going };
});
/** The download of one episode, if there is one. Follows its progress. */
export const downloadOf = (id: number, ep: string, mode: Mode) => table.by().get(keyOf(id, ep, mode));
/** Everything waiting or under way. */
export const going = table.going;

/** What downloads need and this computer doesn't have. */
export const lacking = () => (demo() ? [] : (doctor()?.tools.filter((t) => t.need === "downloads" && !t.found) ?? []));

/** Takes back what was last said about a show being on its way. */
const sent = new Map<number, () => void>();
/** Puts episodes in the queue. True once they are there. */
export async function download(show: { id: number; title: Title }, eps: string[], mode: Mode, quality?: Settings["downloadQuality"]): Promise<boolean> {
  if (!eps.length || needAniCli()) return false;
  const gone = untrack(lacking);
  if (gone.length) {
    toast(`${gone.map((t) => t.name).join(" and ")} ${gone.length > 1 ? "are" : "is"} needed ${guest ? "on your computer " : ""}for downloads.`, guest ? undefined : { label: "See how", run: () => void navigate("/settings#tools") });
    return false;
  }
  const at = Math.floor(Date.now() / 1000);
  const before = downloadsQ.peek();
  const fresh = eps.map((ep): Download => ({ key: keyOf(show.id, ep, mode), id: show.id, title: show.title, cover: "", ep, mode, quality: quality ?? settings().downloadQuality, state: "queued", pct: null, at }));
  downloadsQ.patch("", (l) => [...l.filter((d) => isGoing(d) || isHere(d) || !fresh.some((f) => f.key === d.key)), ...fresh.filter((f) => !l.some((d) => d.key === f.key && (isGoing(d) || isHere(d))))]);
  try {
    downloadsQ.put("", await api.download({ id: show.id, eps, mode, quality }));
    sent.set(show.id, toast(eps.length === 1 ? `${nameOf(show.title)}, episode ${eps[0]} is on its way.` : `${plural(eps.length, "episode")} of ${nameOf(show.title)} are on their way.`, location.pathname === "/downloads" ? undefined : { label: "See downloads", run: () => void navigate("/downloads") }));
    return true;
  } catch (e) {
    if (before) downloadsQ.put("", before);
    const f = asFailure(e);
    toast([f.message, f.hint].filter(Boolean).join(" "), { label: "Try again", run: () => void download(show, eps, mode, quality) });
    return false;
  }
}

const act = async (f: () => Promise<unknown>) => { try { await f(); } catch (e) { const x = asFailure(e); toast([x.message, x.hint].filter(Boolean).join(" ")); } };
const drop = (key: string) => downloadsQ.patch("", (l) => l.filter((d) => d.key !== key));
export const stop = (d: Download) => act(async () => { await api.removeDownload(d.key); drop(d.key); });
export const again = (d: Download) => act(async () => { await api.retryDownload(d.key); downloadsQ.stale(); });
/** Shows the file. A guest can't be shown one, and gets a copy. */
export const reveal = (d: Download) => {
  if (far.save) far.save(d.key); else return act(() => api.revealDownload(d.key));
};
/** Deletes the file for good. Ask first. */
export const erase = (d: Download) => act(async () => { await api.removeDownload(d.key, true); drop(d.key); toast(`${nameOf(d.title)}, episode ${d.ep} was deleted.`); });
export const playPath = (d: Download) => watchPath({ id: d.id, ep: d.ep, mode: d.mode });

/** "43%, 3.1 MB/s, 2 min left" */
export function progressText(d: Download): string {
  if (d.state === "queued") return "Waiting its turn";
  if (d.state === "finding") return "Finding the video";
  if (d.state === "downloading" && d.held) return "Waiting for the server";
  if (d.state === "downloading" && d.pct === 100) return "Putting it together"; // sound, picture and subtitles into one file
  if (d.state === "downloading") return [d.pct === null ? "Downloading" : `${Math.round(d.pct)}%`, d.speed, d.eta && `${d.eta} left`].filter(Boolean).join(", ");
  if (d.state === "failed") return d.error || "It didn’t finish";
  if (d.state === "cancelled") return "Stopped";
  return d.missing ? "The file was moved or deleted" : "Downloaded";
}

// Says so when something finishes, unless its page is open or more of the same show are coming.
const was = new Map<string, Download["state"]>();
on("download", ({ item: d }) => {
  const before = was.get(d.key);
  was.set(d.key, d.state);
  if (!before || before === d.state || location.pathname === "/downloads" || location.pathname.startsWith("/watch/")) return;
  if (d.state === "done" || d.state === "failed") sent.get(d.id)?.(); // it is not on its way any more
  if (d.state === "done" && !untrack(going).some((x) => x.id === d.id && x.key !== d.key)) toast(`${nameOf(d.title)}, episode ${d.ep} is downloaded.`, { label: "Play", run: () => void navigate(playPath(d)) });
  else if (d.state === "failed") toast(`${nameOf(d.title)}, episode ${d.ep} didn’t download. ${d.error ?? ""}`.trim(), { label: "Try again", run: () => void again(d) });
});
