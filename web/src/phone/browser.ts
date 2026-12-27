/** What only a phone's browser needs, and not our apps (spec, section 18). */
import { heldPlayer, kit } from "../lib/app";
import { onHome } from "../lib/home";
import { os } from "../lib/platform";
import { theme } from "../lib/state";
import { Blessed } from "./bless";

/** The next touch of the browser's own back button or gesture belongs to what lies on the page. */
function backCloses(closeTop: () => boolean) {
  // Where a page may answer to that, and only once for each touch of the page, so nobody is ever held here.
  // The page's own ways back are not meant: those go where they say.
  window.navigation?.addEventListener("navigate", (e) => {
    const here = window.navigation.currentEntry?.index ?? 0;
    if (e.navigationType === "traverse" && e.userInitiated && e.cancelable && e.destination.index < here && closeTop()) e.preventDefault();
  });
  // Elsewhere the page goes, and what lay on it goes too. What lies on the picture goes with the player.
  addEventListener("popstate", () => { if (!heldPlayer()) for (let i = 0; i < 5 && closeTop(); i++); });
}

function blessing() {
  const one = new Blessed(document.createElement("video"));
  kit.video = one.video;
  // Only these two always count as a touch. A finger that lifts may have been scrolling.
  for (const n of ["click", "keydown"]) addEventListener(n, (e) => one.press(!!(e.target as Element).closest?.("a[href^='/watch/']")), true);
}

/** An iPhone shows this from the press on the icon until the page is there, and white without it. It takes only the exact size of its screen. */
function firstPicture() {
  const c = document.createElement("canvas");
  c.width = Math.round(screen.width * devicePixelRatio);
  c.height = Math.round(screen.height * devicePixelRatio);
  const x = c.getContext("2d")!;
  x.fillStyle = theme() === "light" ? "#f7f6f5" : "#111110";
  x.fillRect(0, 0, c.width, c.height);
  const l = document.createElement("link");
  l.rel = "apple-touch-startup-image";
  l.href = c.toDataURL();
  c.width = 0; // gives the memory back now
  document.head.append(l);
}

export function startBrowser(closeTop: () => boolean) {
  backCloses(closeTop);
  if (os !== "ios") return;
  blessing();
  if (!onHome()) setTimeout(firstPicture, 1500);
}
