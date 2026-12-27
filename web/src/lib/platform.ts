/** The words and keys that differ between systems. Nothing else on the page may ask which system it is on. */
const p = navigator.platform;
/** index.html finds these out before the first paint. */
const { phone: hand, guest: door } = document.documentElement.dataset;
export const os: "mac" | "win" | "linux" | "android" | "ios" = hand === "android" || hand === "ios" ? hand : /Mac|iP(hone|ad)/.test(p) ? "mac" : /^Win/.test(p) ? "win" : "linux";
const mac = os === "mac";
/** On a phone or tablet: in our app (spec, section 17) or in a browser there (section 18). Whether it is our app says `inApp`. */
export const phone = !!hand;
/** Serifu runs on another computer, and this page came through its door for phones. Mostly on a phone, but a laptop can come that way too. */
export const guest = door !== undefined;
/** The computer's own page. What opens, starts or chooses something there is only for this one. */
export const desk = !phone && !guest;
export const tablet = Math.min(screen.width, screen.height) >= 700;

/** "⌘K" or "Ctrl K". `k` may name several keys. */
export const cmd = (k: string) => (mac ? `⌘${k}` : `Ctrl ${k}`);
/** What this page is on, in the middle of a sentence. */
export const SELF = !phone ? "computer" : tablet ? "tablet" : "phone";
/** What the system calls showing a file in its folder. A guest gets the file itself. */
export const REVEAL = guest ? `Save to this ${SELF}` : phone ? "Share or open…" : mac ? "Show in Finder" : os === "win" ? "Show in Explorer" : "Show in folder";
/** The same words wherever Serifu runs: a phone isn't a computer, and a guest's computer is another one. */
export const local = (s: string) => s.replace("this computer", guest ? "your computer" : `this ${SELF}`);
