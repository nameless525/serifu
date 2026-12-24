/**
 * Whether this page is in our app, on a Mac or on Windows, and the little that the rest of the page has to
 * know about it (spec, sections 12 and 15). What the app itself needs is in shell.ts, which comes later.
 */
import { cmd, os } from "./platform";

type Told =
  | { type: "drag" } | { type: "zoom" }
  | { type: "room"; bg: string; dark: boolean }
  | { type: "player"; open: boolean; playing: boolean; controls: boolean }
  | { type: "badge"; n: number; part?: number } | { type: "folder"; dir: string };

declare global {
  interface Window {
    webkit?: { messageHandlers?: Record<string, { postMessage(m: Told): void } | undefined> };
    /** The app waits for this before it quits. */
    serifuLeave?: () => Promise<unknown>;
  }
}

/** The app marks the page before any of its scripts run: "mac", "mac-full" or "win". */
export const inApp = !!document.documentElement.dataset.app;
/** In a window of its own, our app's or a browser's. There are no tabs, so there are more keys for us. */
export const alone = inApp || !matchMedia("(display-mode: browser), (display-mode: fullscreen)").matches;
export const tell = (m: Told) => { if (inApp) window.webkit?.messageHandlers?.serifu?.postMessage(m); };

/** What the open player lets the menus do, by the names in the spec, and how it saves the place. */
export interface PlayerHold { does: Record<string, (() => void) | undefined>; leave: () => Promise<unknown> }
let hold: PlayerHold | undefined;
export const holdPlayer = (h: PlayerHold | undefined) => { hold = h; };
export const heldPlayer = () => hold;

/** The keys of a window of its own. In the Mac app they are in the menus. The page shows them in its lists of shortcuts. */
const menus = inApp && os === "mac";
export const MENU_KEYS: [string, string][] = alone ? [
  [cmd("F"), "Search"], [os === "mac" ? "⌘1 to ⌘5" : "Ctrl 1 to 5", "Home, Browse, Week, Library, Downloads"], [cmd(","), "Settings"], [menus ? "⌘[  ⌘]" : "Alt ←  Alt →", "Back, forward"],
  [menus ? "⌃⌘F" : "F11", "Full screen window"], [cmd("R"), "Reload"], [cmd("/"), "This list"],
] : [];
