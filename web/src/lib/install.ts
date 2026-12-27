/** How a page gets onto the Home Screen of this very phone, in the words that its browser has for it. Pure, so it can be tested. */
export type Browser = "safari" | "chrome" | "firefox" | "edge" | "samsung" | "opera" | "inside" | "other";
export interface Where { os: "ios" | "android"; browser: Browser; /** Of Safari. Since 26 the system's own number stands still. */ version: number; tablet?: boolean }
/** The sign on the button that is meant, as this system draws it. */
export type Sign = "round" | "dots" | "bars" | "share" | "down" | "add" | "done";
export interface Step { sign: Sign; /** What stands between “ and ” is on the screen like that. */ text: string }
export interface Help { steps: Step[]; note?: string }

const APPLE: [RegExp, Browser][] = [[/CriOS\//, "chrome"], [/FxiOS\//, "firefox"], [/EdgiOS\//, "edge"], [/OPT\/|OPiOS\//, "opera"], [/GSA\/|FBA[NV]|Instagram|Line\//, "inside"], [/Version\/.*Safari\//, "safari"], [/Safari\//, "other"]];
const OTHERS: [RegExp, Browser][] = [[/SamsungBrowser\//, "samsung"], [/EdgA\//, "edge"], [/OPR\//, "opera"], [/Firefox\//, "firefox"], [/; wv\)|FBA[NV]|Instagram|Line\//, "inside"], [/Chrome\//, "chrome"]];

export function whereIs(ua: string, os: Where["os"], tablet = false): Where {
  const list = os === "ios" ? APPLE : OTHERS;
  // An iPhone's app that shows a page of its own names no browser.
  const browser = list.find(([re]) => re.test(ua))?.[1] ?? (os === "ios" ? "inside" : "other");
  return { os, browser, version: Number(/Version\/(\d+)/.exec(ua)?.[1] ?? 0), tablet };
}

const ADD: Step = { sign: "add", text: "Choose “Add to Home Screen”." };
const DONE: Step = { sign: "done", text: "Press “Add” at the top right." };
const MORE: Step = { sign: "down", text: "If it isn’t in the list yet, press “View More”." };

export function helpFor(w: Where): Help {
  if (w.browser === "inside") return { steps: [], note: `This page is open inside another app, and only a browser can put it on the Home Screen. Scan the code once more with the ${w.os === "ios" ? "Camera app, so that it opens in Safari" : "phone’s camera, so that it opens in Chrome"}.` };
  if (w.os === "ios") {
    if (w.browser !== "safari") return { steps: [{ sign: "share", text: "Press Share, beside the address or in the menu." }, MORE, ADD, DONE] };
    if (w.tablet) return { steps: [{ sign: "share", text: "Press Share, at the top right." }, ...(w.version >= 26 ? [MORE] : []), ADD, DONE] };
    if (w.version >= 26) return {
      steps: [{ sign: "round", text: "Press “…” at the bottom right." }, { sign: "share", text: "Choose “Share”." }, { sign: "down", text: "Press “View More”, the last in the row." }, ADD, DONE],
      note: "If you see Share beside the address already, begin with that. Leave “Open as Web App” on.",
    };
    return { steps: [{ sign: "share", text: "Press Share, in the bar at the bottom." }, { sign: "add", text: "Scroll down and choose “Add to Home Screen”." }, DONE], note: "If the bar is hidden, scroll up a little." };
  }
  switch (w.browser) {
    case "samsung": return { steps: [{ sign: "bars", text: "Open the menu at the bottom right." }, { sign: "add", text: "Choose “Add page to” or “Add to”." }, { sign: "done", text: "Choose “Home screen”, then “Add”." }] };
    case "firefox": return { steps: [{ sign: "dots", text: "Open the menu beside the address." }, { sign: "add", text: "Choose “Add to Home screen”. In some versions it is under “More”." }, { sign: "done", text: "Press “Add”." }] };
    case "edge": return { steps: [{ sign: "bars", text: "Open the menu at the bottom." }, { sign: "add", text: "Choose “Add to phone”." }, { sign: "done", text: "Press “Add” or “Install”." }] };
    case "opera": return { steps: [{ sign: "dots", text: "Open the menu beside the address." }, { sign: "add", text: "Choose “Add to” and then “Home screen”." }, { sign: "done", text: "Press “Add”." }] };
    case "chrome": return { steps: [{ sign: "dots", text: "Open the menu at the top right." }, { sign: "add", text: "Choose “Add to Home screen”." }, { sign: "done", text: "Press “Add” or “Install”." }] };
    default: return { steps: [{ sign: "dots", text: "Open the menu of this browser." }, { sign: "add", text: "Look for “Add to Home screen” or “Install”." }, { sign: "done", text: "Press “Add”." }] };
  }
}
