/**
 * Whether this page is in our app, and the little that the rest of the page has to know about it (spec,
 * sections 12, 15 and 17). What the app itself needs is in shell.ts, which comes later.
 */
import type { JSX } from "solid-js";
import { os } from "./platform";

type Told =
  | { type: "drag" } | { type: "zoom" }
  | { type: "room"; bg: string; dark: boolean; over?: boolean }
  | { type: "player"; open: boolean; playing: boolean; controls: boolean }
  | { type: "badge"; n: number; part?: number } | { type: "folder"; dir: string }
  // Only on phones.
  | Now | { type: "turn"; wide: boolean } | { type: "pip" } | { type: "picture"; file: string };
/** What plays, for the lock screen, headphones and the small window of Android. */
export type Now = { type: "now"; show: string; title: string; art: string; pos: number; dur: number; rate: number; playing: boolean; next: boolean; prev: boolean } | { type: "now"; show: null };

declare global {
  interface Window {
    webkit?: { messageHandlers?: Record<string, { postMessage(m: Told): void } | undefined> };
    /** Android's way in. It takes only text. */
    serifuApp?: { post(json: string): void };
    /** The app waits for this before it quits, or goes to the back of a phone. */
    serifuLeave?: () => Promise<unknown>;
    /** Android's back. False when there is nothing left to close. */
    serifuBack?: () => boolean;
  }
}

/** Only our own apps, which have a way in, and not a phone's browser. The page is marked before any of its scripts run: "mac", "mac-full", "win", "android" or "ios". */
export const inApp = !!document.documentElement.dataset.app;
/** In a window of its own, our app's or a browser's. There are no tabs, so there are more keys for us. */
export const alone = inApp || !matchMedia("(display-mode: browser), (display-mode: fullscreen)").matches;
export const tell = (m: Told) => {
  if (!inApp) return;
  if (os === "android") window.serifuApp?.post(JSON.stringify(m));
  else window.webkit?.messageHandlers?.serifu?.postMessage(m);
};

/** What the open player lets the menus do, by the names in the spec, how it saves the place, and what a phone's back closes in it: `over` says what lies on the picture. */
export interface PlayerHold { does: Record<string, (() => void) | undefined>; leave: () => Promise<unknown>; over: () => "menu" | "script" | undefined; back: () => void }
let hold: PlayerHold | undefined;
export const holdPlayer = (h: PlayerHold | undefined) => { hold = h; };
export const heldPlayer = () => hold;
/** What the player needs under a thumb. Only phones fetch it, together with the player. `video` is the one an iPhone's browser lets play (phone/bless.ts). */
export const kit: { touch?: typeof import("../player/touch"); video?: HTMLVideoElement } = {};
/**
 * What a page of another computer does about the way there (lib/guest.tsx): it is told when the computer refuses
 * something, says whether it is too early to call the computer gone, has the words for it, and saves a finished download here.
 */
export const far: { refused?: (status: number) => void; patient?: () => boolean; words?: () => JSX.Element; save?: (key: string) => void } = {};
