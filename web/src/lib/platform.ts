/** The words and keys that differ between systems. Nothing else on the page may ask which system it is on. */
const p = navigator.platform;
const app = document.documentElement.dataset.app;
export const os: "mac" | "win" | "linux" | "android" | "ios" = app === "android" || app === "ios" ? app : /Mac|iP(hone|ad)/.test(p) ? "mac" : /^Win/.test(p) ? "win" : "linux";
const mac = os === "mac";
/** In our app for Android or iPhone (spec, section 17). */
export const phone = os === "android" || os === "ios";
/** Other apps on Android can't look into our folder. */
export const FOLDERS = os !== "android";
const tablet = Math.min(screen.width, screen.height) >= 700;

/** "⌘K" or "Ctrl K". `k` may name several keys. */
export const cmd = (k: string) => (mac ? `⌘${k}` : `Ctrl ${k}`);
/** What the system calls showing a file in its folder. */
export const REVEAL = phone ? "Share or open…" : mac ? "Show in Finder" : os === "win" ? "Show in Explorer" : "Show in folder";
/** What Serifu runs on, in the middle of a sentence. */
export const DEVICE = !phone ? "computer" : tablet ? "tablet" : "phone";
/** The same words for every system, but a phone isn't a computer. */
export const local = (s: string) => s.replace("this computer", `this ${DEVICE}`);
/** Where downloads are. */
export const HERE = mac ? "On this Mac" : os === "win" ? "On this PC" : `On this ${DEVICE}`;
