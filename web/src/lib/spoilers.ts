/**
 * What may be shown of an episode, and nothing else. Every screen asks here, so none of them decides
 * for itself. Pure functions: no DOM, no signals.
 */
import type { ChainItem, Episode, Progress, Resume, Settings } from "./types";
import { lastStarted, type CueIndex } from "./cues.ts";

/** How far someone is with an episode. */
export type Stage = "new" | "started" | "done";
/** title: its name. picture: its still. text: its description. ribbon: its dialogue drawn out in a list. */
export type Part = "title" | "picture" | "text" | "ribbon";

export const stageOf = (p: Pick<Progress, "pos" | "done"> | undefined): Stage => (p?.done ? "done" : p && p.pos > 0 ? "started" : "new");
/** For Home and history. Past nine tenths the server counts an episode as seen, too. */
export const stageOfResume = (r: Pick<Resume, "kind" | "pos" | "dur">): Stage => (r.kind === "next" ? "new" : r.dur > 0 && r.pos >= r.dur * 0.9 ? "done" : "started");

/** A name is safe once the episode has begun. Its description and its still can show the end of it, so they wait for that. */
export const shows = (part: Part, stage: Stage, hide: boolean): boolean => !hide || stage === "done" || (stage === "started" && (part === "title" || part === "ribbon"));

/** The parts of an episode that may be shown. */
export function visible(e: Episode | undefined, stage: Stage, hide: boolean): Pick<Episode, "title" | "synopsis" | "still" | "ribbon"> {
  const may = <T,>(part: Part, v: T): T | undefined => (shows(part, stage, hide) ? v : undefined);
  return { title: may("title", e?.title), synopsis: may("text", e?.synopsis), still: may("picture", e?.still), ribbon: may("ribbon", e?.ribbon) };
}
/** True when hiding covers something of this episode, so a way to look is worth offering. */
export const covers = (e: Episode, stage: Stage): boolean => (!!e.title && !shows("title", stage, true)) || (!!(e.still || e.synopsis) && !shows("picture", stage, true));

/** The name in "Episode 14, …" of a show that is being watched. */
export const resumeTitle = (r: Resume, hide: boolean): string | undefined => (shows("title", stageOfResume(r), hide) ? r.epTitle : undefined);
/** Its picture. A captured frame was on this screen before, and banners and covers belong to the show, so only the episode's own still waits. */
export const resumePicture = (r: Resume, hide: boolean): { src: string; cover: boolean } =>
  r.stillKind === "episode" && !shows("picture", stageOfResume(r), hide) ? { src: r.card.cover, cover: true } : { src: r.still, cover: r.stillKind === "cover" };

/** Filler and recap marks, only for those who asked. */
export const episodeLabel = (e: Pick<Episode, "filler" | "recap">, labels: Settings["episodeLabels"]): string => (!labels ? "" : e.filler ? "Filler" : e.recap ? "Recap" : "");
export const chainLabel = (kind: ChainItem["kind"], labels: Settings["episodeLabels"]): string | undefined =>
  kind === "side" ? "Side story" : kind === "alternative" ? "Another telling" : kind === "summary" && labels ? "Recap, fine to skip" : undefined;

/* ---------- lines ---------- */
/** The furthest point of an episode anybody has reached: before, or since it was opened. `all`: finished, or nothing is hidden. */
export const furthest = (stored: number, played: number, all: boolean): number => (all ? Infinity : Math.max(0, stored || 0, played || 0));
/** True for a moment nobody has reached. Half a second of grace, because seeks land a little off. */
export const isAhead = (t: number, reached: number): boolean => t > reached + 0.5;
/** How many lines, from the first, may be read. `reached` is in the time of the lines, so without the subtitle delay. */
export const linesReached = (ix: CueIndex, reached: number): number => lastStarted(ix, reached) + 1;
/** The line after a saved one may not have been heard, unless the episode was finished. */
export const showsAfter = (stage: Stage, hide: boolean): boolean => !hide || stage === "done";
