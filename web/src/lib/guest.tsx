/**
 * What a page needs when Serifu runs on another computer (spec, section 18): the way there can break without a
 * word, a phone sleeps, and the computer can turn it away. Only guests fetch this, before they listen for events.
 */
import { createEffect, createRoot, lazy, onCleanup } from "solid-js";
import { render } from "solid-js/web";
import { far } from "./app";
import { downloadsQ } from "./data";
import { onHome, told } from "./home";
import { phone, SELF } from "./platform";
import { settled, useRoute } from "./router";
import { boot, connected, on, renew } from "./state";

/** After a phone wakes, its Wi-Fi takes a moment. Nothing is said about a computer that seems gone until then. */
const PATIENCE = 6000;
/** A phone that looked away for less has kept its connections. */
const NAP = 10_000;
const LOOK = 25_000;

let away = document.hidden ? Date.now() : 0;
let woke = 0;
let missed = false;

/** Asks for something every phone may have. One that isn't let in any more gets the page that asks for the code. */
let asking = false;
async function look(): Promise<boolean> {
  if (asking) return true;
  asking = true;
  try {
    const r = await fetch("/api/settings", { cache: "no-store", signal: AbortSignal.timeout(6000) });
    if (out(r.status)) location.replace("/pair");
    return true;
  } catch { return false; } finally { asking = false; }
}

const out = (status: number) => status === 401 || status === 403;
far.refused = (status) => { if (out(status)) void look(); }; // it may only be that one thing
far.patient = () => { if (!document.hidden) void look(); return document.hidden || Date.now() - woke < PATIENCE; };
on("library", () => { if (missed) { missed = false; downloadsQ.stale(); } }); // comes with the next connection

function wake() {
  if (document.hidden) return;
  woke = Date.now();
  missed = true;
  renew();
}
document.addEventListener("visibilitychange", () => {
  if (document.hidden) { away = Date.now(); return; }
  if (!connected() || Date.now() - away > NAP) wake();
});
addEventListener("pageshow", (e) => { if (e.persisted) wake(); });
addEventListener("online", wake);
// A computer that falls asleep closes nothing, so the page has to ask now and then.
setInterval(() => { if (!document.hidden && connected()) void look().then((ok) => { if (!ok) { missed = true; renew(); } }); }, LOOK);

/** Its address says which way this page came. */
const tailscale = /\.ts\.net$|^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(location.hostname);
far.words = () => <><b>{boot?.guest?.computer || "Your computer"} isn’t answering.</b><span>It has to be awake with Serifu open, and this {SELF} {tailscale ? "needs Tailscale turned on" : "on the same Wi-Fi"}. This page goes on by itself.</span></>;

far.save = (key) => {
  const a = document.createElement("a");
  a.href = `/api/file/${encodeURIComponent(key)}?save`;
  a.download = ""; // the server knows its name
  a.click();
};

/* ---------- once: how to put it on the Home Screen ---------- */
if (phone && !onHome() && !told()) createRoot((done) => {
  const route = useRoute();
  createEffect(() => {
    // Not over the player: it comes when that is left.
    if (!settled() || route().path.startsWith("/watch/")) return;
    const soon = setTimeout(() => {
      done();
      const HomeScreen = lazy(() => import("../ui/HomeScreen"));
      const at = document.body.appendChild(document.createElement("div"));
      const close = render(() => <HomeScreen onClose={() => { close(); at.remove(); }} />, at);
    }, 1200); // the page itself comes first
    onCleanup(() => clearTimeout(soon));
  });
});
