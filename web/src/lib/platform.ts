/** The words and keys that differ between systems. Nothing else on the page may ask which system it is on. */
const p = navigator.platform;
export const os: "mac" | "win" | "linux" = /Mac|iP(hone|ad)/.test(p) ? "mac" : /^Win/.test(p) ? "win" : "linux";
const mac = os === "mac";

/** "⌘K" or "Ctrl K". `k` may name several keys. */
export const cmd = (k: string) => (mac ? `⌘${k}` : `Ctrl ${k}`);
/** What the system calls showing a file in its folder. */
export const REVEAL = mac ? "Show in Finder" : os === "win" ? "Show in Explorer" : "Show in folder";
/** Where downloads are. */
export const HERE = mac ? "On this Mac" : os === "win" ? "On this PC" : "On this computer";
