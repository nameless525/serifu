/** What the whole page needs on a phone, in our apps and in a browser (spec, sections 17 and 18). Only phones fetch this, before the first page. */
import { heldPlayer, inApp } from "../lib/app";
import { os } from "../lib/platform";
import { back, navigate, trail } from "../lib/router";
import { topmost } from "./back";
import { startBrowser } from "./browser";
import "./phone.css";

const root = document.documentElement;
const sheets = () => [...document.querySelectorAll<HTMLDialogElement>("dialog[open]")];
/** One that belongs to a page. The player's own are its business. */
const menu = () => document.querySelector<HTMLElement>(".menu:popover-open:not(.p-menu)");
/** The way Escape does it, so the page hears of it. */
const close = (d: HTMLDialogElement) => d.dispatchEvent(new Event("cancel", { cancelable: true }));

/** Closes the one thing that lies on top of the page, or on the picture. */
function closeTop(): boolean {
  const p = heldPlayer();
  const on = p?.over();
  switch (topmost({ menu: !!menu() || on === "menu", sheet: !!sheets().length, script: on === "script" }, true)) {
    case "menu": if (menu()) menu()!.hidePopover(); else p!.back(); return true;
    case "sheet": close(sheets().at(-1)!); return true;
    case "script": p!.back(); return true;
  }
  return false;
}

function goBack(): boolean {
  if (closeTop()) return true;
  const p = heldPlayer();
  const what = topmost({ player: !!p, page: trail().back }, location.pathname === "/");
  switch (what) {
    case "player": p!.back(); break;
    case "page": back(); break;
    case "home": void navigate("/", { replace: true }); break;
  }
  return !!what;
}

/** Android's small window shows the whole page. Only the picture and its lines may be left (phone.css). */
function small(on: boolean) {
  root.toggleAttribute("data-small", on);
  if (!on) return;
  menu()?.hidePopover();
  sheets().reverse().forEach(close);
}

/** A press beside a menu only puts it away: what lies under it is not meant. */
function shield() {
  const opt = { capture: true };
  addEventListener("pointerdown", (e) => {
    const m = menu();
    if (!m || m.contains(e.target as Node)) return;
    const eat = (c: Event) => { c.preventDefault(); c.stopPropagation(); };
    addEventListener("click", eat, { capture: true, once: true });
    addEventListener("pointerup", () => setTimeout(() => removeEventListener("click", eat, opt), 60), { capture: true, once: true });
    addEventListener("pointercancel", () => removeEventListener("click", eat, opt), { capture: true, once: true });
  }, opt);
}

/** A sheet follows the thumb down and goes when it is let go far enough, or fast. */
function pulling() {
  let sheet: HTMLDialogElement | undefined;
  let x = 0, y = 0, at = 0, by = 0;
  let sure = false;
  addEventListener("touchstart", (e) => {
    const t = e.target as Element;
    sheet = e.touches.length === 1 && innerWidth <= 760 ? t.closest?.<HTMLDialogElement>("dialog[open]:not(.palette)") ?? undefined : undefined;
    if (!sheet || t.closest("input, textarea, select")) { sheet = undefined; return; }
    // Something inside that is scrolled comes back to its top first.
    for (let el: Element | null = t; el; el = el === sheet ? null : el.parentElement) if (el.scrollTop > 0) { sheet = undefined; return; }
    ({ clientX: x, clientY: y } = e.touches[0]!);
    at = e.timeStamp;
    by = 0;
    sure = false;
  }, { passive: true });
  addEventListener("touchmove", (e) => {
    if (!sheet) return;
    const dy = e.touches[0]!.clientY - y;
    if (!sure) {
      if (Math.abs(dy) < 6 && Math.abs(e.touches[0]!.clientX - x) < 6) return;
      if (dy <= 0 || Math.abs(e.touches[0]!.clientX - x) > dy) { sheet = undefined; return; }
      sure = true;
    }
    if (e.cancelable) e.preventDefault();
    by = Math.max(0, dy);
    sheet.style.transition = "none";
    sheet.style.translate = `0 ${by}px`;
  }, { passive: false });
  const end = (e: TouchEvent) => {
    const s = sheet;
    sheet = undefined;
    if (!s || !sure) return;
    const go = e.type === "touchend" && (by > Math.min(160, s.offsetHeight / 3) || (by > 30 && by / (e.timeStamp - at) > 0.5));
    s.style.transition = "translate 180ms ease-out";
    s.style.translate = go ? "0 100%" : "0 0";
    if (go) setTimeout(() => { close(s); }, 170);
  };
  addEventListener("touchend", end);
  addEventListener("touchcancel", end);
}

/** A slider takes the first touch for an answer, also when the thumb only came to scroll. Then it goes back. */
function sliders() {
  let s: HTMLInputElement | undefined;
  let was = "";
  addEventListener("pointerdown", (e) => {
    const t = e.target;
    s = t instanceof HTMLInputElement && t.type === "range" ? t : undefined;
    was = s?.value ?? "";
  }, { capture: true });
  addEventListener("pointercancel", () => {
    if (s && s.value !== was) { s.value = was; s.dispatchEvent(new Event("input", { bubbles: true })); }
    s = undefined;
  }, { capture: true });
}

/** The keyboard lies on the page instead of making it smaller. Only Android's app sees to that itself. */
function keyboard() {
  const v = visualViewport;
  if (!v || (inApp && os === "android")) return;
  // In a browser two fingers can make the page larger, which is no keyboard.
  const say = () => root.style.setProperty("--keys", `${Math.max(0, Math.round(innerHeight - v.height * v.scale))}px`);
  v.addEventListener("resize", say);
}

export function startPhone() {
  if (inApp) {
    window.serifuBack = goBack;
    addEventListener("serifu:small", (e) => small((e as CustomEvent<boolean>).detail));
  } else startBrowser(closeTop);
  shield();
  pulling();
  sliders();
  keyboard();
}
