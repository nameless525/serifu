/** The page's side of the app, and the keys of its menus where there are none (spec, sections 12, 15 and 17). Fetched after the first page. */
import { closeSheets, openShortcuts, togglePalette } from "../App";
import { api } from "./api";
import { alone, heldPlayer, inApp, tell } from "./app";
import { Batch } from "./batch";
import { commandOf, type Place } from "./keys";
import { os, phone } from "./platform";
import { back, navigate } from "./router";
import { flushSettings, on } from "./state";

const root = document.documentElement;
const place: Place = !inApp ? (alone ? "window" : "tab") : os === "mac" ? "menus" : "app";

/* ---------- the top of the window, on a Mac ---------- */
const STRIP = 56;
/** What can be pressed or marked. The big picture on Home is a link too, but up here it is the window's title bar. */
const TAKEN = "a:not(.still), button, input, select, textarea, label, summary, canvas, [role=slider], [contenteditable], .p-subs .voice";
function empty(e: MouseEvent): boolean {
  if (root.dataset.app !== "mac" || e.button || e.clientY >= STRIP || e.clientX >= root.clientWidth) return false;
  const t = e.target as Element;
  if (t.closest(TAKEN)) return false;
  const sheet = t.closest("dialog");
  if (!sheet) return true;
  const r = sheet.getBoundingClientRect(); // around it is still the window
  return e.clientY < r.top || e.clientX < r.left || e.clientX > r.right;
}
function strip() {
  /** The press that is under way belongs to the window, so nothing on the page hears of its click. */
  let ours = false;
  const opt = { capture: true };
  addEventListener("pointerdown", (e) => {
    ours = empty(e);
    if (ours && (e.target as Element).closest("dialog")) e.stopPropagation(); // it would close
  }, opt);
  addEventListener("mousedown", (e) => {
    if (!ours) return;
    e.preventDefault();
    // The app takes the mouse from here on, so a second click is only ever seen going down.
    tell({ type: e.detail === 2 ? "zoom" : "drag" });
  }, opt);
  for (const n of ["click", "dblclick"] as const) addEventListener(n, (e) => { if (ours && e.detail) { e.preventDefault(); e.stopPropagation(); } }, opt);
}

/* ---------- colour ---------- */
/** What the window around the page should look like: said to the app, or left for a browser to find. */
function room() {
  const c = new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true })!;
  const bar = document.querySelector<HTMLMetaElement>("meta[name=theme-color]");
  let last = "";
  let timer = 0;
  const say = () => {
    c.fillStyle = getComputedStyle(root).backgroundColor;
    c.fillRect(0, 0, 1, 1);
    const bg = "#" + [...c.getImageData(0, 0, 1, 1).data.slice(0, 3)].map((n) => n.toString(16).padStart(2, "0")).join("");
    const dark = root.dataset.theme !== "light";
    const over = phone ? "over" in root.dataset : undefined; // App.tsx
    if (last === (last = bg + dark + over)) return;
    if (inApp) tell({ type: "room", bg, dark, over });
    else if (bar) bar.content = bg;
  };
  // The colour eases for 420 ms. What it ends on is what counts.
  new MutationObserver((m) => { clearTimeout(timer); timer = window.setTimeout(say, 500); if (m.some((x) => x.attributeName === "data-over")) say(); }).observe(root, { attributeFilter: ["style", "data-theme", "data-over"] });
  say();
}

/* ---------- downloads on the Dock icon, or as a bar on the taskbar ---------- */
function badge() {
  const b = new Batch();
  let last = "0";
  const say = () => {
    const part = place === "app" ? b.part : undefined;
    const now = b.n && part ? `${b.n} ${part}` : `${b.n}`;
    if (now !== last) { last = now; tell({ type: "badge", n: b.n, part }); }
  };
  const all = () => api.downloads().then((l) => { b.all(l); say(); }, () => {});
  on("download", (e) => { b.put(e.item); say(); });
  on("download-gone", (e) => { b.drop(e.key); say(); });
  on("library", () => { if (b.n) void all(); }); // also sent when the server is back
  void all();
}

/* ---------- menus and their keys ---------- */
const go = (path: string) => () => { closeSheets(); void navigate(path); };
const does: Record<string, () => void> = {
  search: togglePalette,
  home: go("/"), browse: go("/browse"), week: go("/week"), library: go("/library"), downloads: go("/downloads"), settings: go("/settings"),
  back: () => back(), forward: () => history.forward(), reload: () => location.reload(),
  shortcuts: openShortcuts,
};

function run(name: string) {
  const p = heldPlayer();
  if (!p || !(name in p.does)) return does[name]?.();
  // A sheet over the player has the keys, and so the menus, to itself. Headphones don't care about it.
  if (phone || !document.querySelector("dialog[open]")) p.does[name]!();
}

function keys() {
  addEventListener("keydown", (e) => {
    const name = !e.defaultPrevented && commandOf(e, place, os === "mac");
    if (name) { e.preventDefault(); run(name); }
  });
}

export function startShell() {
  if (alone) room();
  if (place !== "menus") keys();
  if (!inApp) return;
  if (place === "menus") strip();
  if (!phone) badge(); // there the core says it
  addEventListener("serifu:do", (e) => run((e as CustomEvent<string>).detail));
  window.serifuLeave = () => Promise.all([flushSettings(), heldPlayer()?.leave()]);
}
