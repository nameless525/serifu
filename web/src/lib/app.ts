/**
 * Whether this page is in the Mac app, and the little that the rest of the page has to know about it (spec,
 * section 12). What the app itself needs is in shell.ts, which is only fetched there.
 */
type Told =
  | { type: "drag" } | { type: "zoom" }
  | { type: "room"; bg: string; dark: boolean }
  | { type: "player"; open: boolean; playing: boolean; controls: boolean }
  | { type: "badge"; n: number } | { type: "folder"; dir: string };

declare global {
  interface Window {
    webkit?: { messageHandlers?: Record<string, { postMessage(m: Told): void } | undefined> };
    /** The app waits for this before it quits. */
    serifuLeave?: () => Promise<unknown>;
  }
}

/** The app marks the page before any of its scripts run. */
export const inApp = !!document.documentElement.dataset.app;
export const tell = (m: Told) => { if (inApp) window.webkit?.messageHandlers?.serifu?.postMessage(m); };

/** What the open player lets the menus do, by the names in the spec, and how it saves the place. */
export interface PlayerHold { does: Record<string, (() => void) | undefined>; leave: () => Promise<unknown> }
let hold: PlayerHold | undefined;
export const holdPlayer = (h: PlayerHold | undefined) => { hold = h; };
export const heldPlayer = () => hold;

/** The keys the app's menus have. The page shows them in its lists of shortcuts. */
export const MENU_KEYS: [string, string][] = [
  ["⌘F", "Search"], ["⌘1 to ⌘5", "Home, Browse, Week, Library, Downloads"], ["⌘,", "Settings"], ["⌘[  ⌘]", "Back, forward"], ["⌃⌘F", "Full screen window"], ["⌘R", "Reload"], ["⌘/", "This list"],
];
