/** The page's side of the Mac app (spec, section 12). Only fetched there. */
import { closeSheets, openShortcuts, togglePalette } from "../App";
import { api } from "./api";
import { heldPlayer, tell } from "./app";
import { back, navigate } from "./router";
import { flushSettings, on } from "./state";
import type { Download } from "./types";

const root = document.documentElement;

/* ---------- the top of the window ---------- */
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
function room() {
  const c = new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true })!;
  let last = "";
  let timer = 0;
  const say = () => {
    c.fillStyle = getComputedStyle(root).backgroundColor;
    c.fillRect(0, 0, 1, 1);
    const bg = "#" + [...c.getImageData(0, 0, 1, 1).data.slice(0, 3)].map((n) => n.toString(16).padStart(2, "0")).join("");
    const dark = root.dataset.theme !== "light";
    if (last === (last = bg + dark)) return;
    tell({ type: "room", bg, dark });
  };
  // The colour eases for 420 ms. What it ends on is what counts.
  new MutationObserver(() => { clearTimeout(timer); timer = window.setTimeout(say, 500); }).observe(root, { attributeFilter: ["style", "data-theme"] });
  say();
}

/* ---------- downloads on the Dock icon ---------- */
function badge() {
  const going = new Set<string>();
  let n = 0;
  const put = (d: Download) => { if (d.state === "queued" || d.state === "finding" || d.state === "downloading") going.add(d.key); else going.delete(d.key); };
  const say = () => { if (going.size !== n) tell({ type: "badge", n: (n = going.size) }); };
  const all = () => api.downloads().then((l) => { going.clear(); l.forEach(put); say(); }, () => {});
  on("download", (e) => { put(e.item); say(); });
  on("download-gone", (e) => { going.delete(e.key); say(); });
  on("library", () => { if (going.size) void all(); }); // also sent when the server is back
  void all();
}

/* ---------- menus ---------- */
const go = (path: string) => () => { closeSheets(); void navigate(path); };
const does: Record<string, () => void> = {
  search: togglePalette,
  home: go("/"), browse: go("/browse"), week: go("/week"), library: go("/library"), downloads: go("/downloads"), settings: go("/settings"),
  back: () => back(), forward: () => history.forward(), reload: () => location.reload(),
  shortcuts: openShortcuts,
};

export function startShell() {
  strip();
  room();
  badge();
  addEventListener("serifu:do", (e) => {
    const name = (e as CustomEvent<string>).detail;
    const p = heldPlayer();
    if (!p || !(name in p.does)) return does[name]?.();
    // A sheet over the player has the keys, and so the menus, to itself.
    if (!document.querySelector("dialog[open]")) p.does[name]!();
  });
  window.serifuLeave = () => Promise.all([flushSettings(), heldPlayer()?.leave()]);
}
