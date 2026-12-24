// Uses an installed Serifu as a person does, through the debugging port that only rig builds open.
//
//   node drive.mjs <port> <step>...
//
// Each step says that it worked, or the program stops with what went wrong and a picture. SHOTS is where
// pictures go. SCREEN is a command that photographs the whole screen into the file it is given.
import { execSync } from "node:child_process";
import { mkdirSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const [port, ...steps] = process.argv.slice(2);
const shots = process.env.SHOTS ?? "shots";
const title = "Cowboy Bebop"; // source/main.go has the same shows
const id = 1;
const first = 153518; // the one that a new Serifu suggests first
mkdirSync(shots, { recursive: true });

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function until(what, seconds, test) {
  const end = Date.now() + seconds * 1000;
  let last;
  while (Date.now() < end) {
    try { const x = await test(); if (x) return x; last = undefined; } catch (e) { last = e; }
    await sleep(100);
  }
  throw new Error(`waited ${seconds} s for ${what}${last ? `: ${last.message}` : ""}`);
}

/* ---------- the page ---------- */
const target = await until("the window", 40, async () => {
  const all = await (await fetch(`http://127.0.0.1:${port}/json`)).json();
  return all.find((t) => t.type === "page" && t.url.startsWith("http://127.0.0.1:"));
}).catch((e) => { console.log(`::error::FAILED: start. ${e.message}`); process.exit(1); });
const socket = new WebSocket(target.webSocketDebuggerUrl);
await new Promise((ok, no) => { socket.onopen = ok; socket.onerror = () => no(new Error("the debugging port did not answer")); });
let count = 0;
const waiting = new Map();
const troubles = [];
socket.onmessage = (m) => {
  const d = JSON.parse(m.data);
  if (d.method === "Runtime.exceptionThrown") troubles.push(d.params.exceptionDetails.exception?.description ?? d.params.exceptionDetails.text);
  const w = waiting.get(d.id);
  if (!w) return;
  waiting.delete(d.id);
  if (d.error) w.no(new Error(d.error.message)); else w.ok(d.result);
};
// Without a limit, a window that no longer answers would hold up the whole run, and its log would be lost.
const ask = (method, params = {}) => new Promise((ok, no) => {
  const n = ++count, late = setTimeout(() => { waiting.delete(n); no(new Error(`no answer to ${method} in 30 s`)); }, 30_000);
  waiting.set(n, { ok: (x) => { clearTimeout(late); ok(x); }, no: (e) => { clearTimeout(late); no(e); } });
  socket.send(JSON.stringify({ id: n, method, params }));
});
await ask("Runtime.enable");

async function js(code) {
  const r = await ask("Runtime.evaluate", { expression: `(async () => (${code}))()`, awaitPromise: true, returnByValue: true, userGesture: true });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
  return r.result.value;
}
const CTRL = (await js("navigator.platform")).startsWith("Mac") ? 4 : 2;
const CODES = { Enter: 13, Escape: 27, ArrowDown: 40, Backspace: 8, F11: 122 };
async function key(k, modifiers = 0) {
  const letter = /^[a-z0-9]$/i.test(k);
  const e = { key: k, code: letter ? (/\d/.test(k) ? `Digit${k}` : `Key${k.toUpperCase()}`) : k, windowsVirtualKeyCode: letter ? k.toUpperCase().charCodeAt(0) : CODES[k], modifiers };
  await ask("Input.dispatchKeyEvent", { type: "keyDown", ...e, ...(k === "Enter" ? { text: "\r" } : letter && !modifiers ? { text: k } : {}) });
  await ask("Input.dispatchKeyEvent", { type: "keyUp", ...e });
}
// Waits until the thing stands still and nothing lies over it, as a person would.
async function click(selector) {
  const find = `(() => {
    const e = [...document.querySelectorAll(${JSON.stringify(selector)})].find((e) => e.checkVisibility());
    if (!e) return null;
    const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2;
    if (x < 0 || y < 80 || y > innerHeight - 40) { e.scrollIntoView({ block: "center", behavior: "instant" }); return null; }
    return e.contains(document.elementFromPoint(x, y)) ? { x, y } : null;
  })()`;
  const p = await until(`something to press: ${selector}`, 20, async () => {
    const a = await js(find);
    await sleep(250);
    const b = await js(find);
    return a && b && Math.abs(a.x - b.x) + Math.abs(a.y - b.y) < 1 && b;
  });
  await ask("Input.dispatchMouseEvent", { type: "mouseMoved", ...p });
  for (const type of ["mousePressed", "mouseReleased"]) await ask("Input.dispatchMouseEvent", { type, ...p, button: "left", clickCount: 1 });
}

let shot = readdirSync(shots).length;
async function look(name) {
  const file = join(shots, `${String(++shot).padStart(2, "0")}-${name}.png`);
  if (process.env.SCREEN) execSync(`${process.env.SCREEN} "${file}"`, { stdio: "inherit", timeout: 30_000 });
  else writeFileSync(file, Buffer.from((await ask("Page.captureScreenshot")).data, "base64"));
}

/* ---------- what people do ---------- */
const at = (path) => until(`the page ${path}`, 20, () => js(`location.pathname.startsWith(${JSON.stringify(path)})`));
const plays = (past) => until(`the video to be past ${past} s`, 60, () => js(`(() => { const v = document.querySelector("video"); return v && !v.paused && v.currentTime > ${past} && v.videoWidth > 0; })()`));
const film = () => js(`(() => { const v = document.querySelector("video"); return { t: v.currentTime, wide: v.videoWidth, long: v.duration, error: v.error?.message ?? null }; })()`);
const download = (ep) => js(`fetch("/api/downloads").then((r) => r.json()).then((l) => l.find((d) => d.key === "${id}-${ep}-sub") ?? null)`);
const voice = () => until("a subtitle on the picture", 15, () => js(`document.querySelector(".p-subs .voice")?.textContent.match(/line \\d+ of the test/)?.[0]`));

// Where the chosen row of the search leads. While its answer is on the way, the rows may be for what was typed before.
const chosen = () => js(`document.querySelector('#found[aria-busy="false"] a[aria-selected="true"]')?.getAttribute("href") ?? null`);

const go = (path) => js(`(history.pushState(null, "", ${JSON.stringify(path)}), dispatchEvent(new PopStateEvent("popstate")))`);

const does = {
  // What a friend sees who has just installed it: a suggestion, one press, and it plays.
  async welcome() {
    await until("the welcome", 30, () => js(`document.querySelector(".welcome a.go")?.textContent.includes("Play episode 1")`));
    await sleep(2500);
    console.log(`   ${await js("document.documentElement.dataset.app ?? 'no app mark'")}, ${await js("innerWidth + ' x ' + innerHeight + ' at ' + devicePixelRatio")}`);
    await look("welcome");
    await click(".welcome a.go");
    await at(`/watch/${first}/1`);
    const began = Date.now();
    await plays(1);
    console.log(`   plays after ${((Date.now() - began) / 1000).toFixed(1)} s, ${JSON.stringify(await film())}, says "${await voice()}"`);
    await look("first-episode");
    await go("/");
  },
  async home() {
    await until("Home", 30, () => js(`document.querySelector("main") && document.body.innerText.length > 40`));
    await sleep(1500);
    console.log(`   ${await js("document.documentElement.dataset.app ?? 'no app mark'")}, ${await js("innerWidth + ' x ' + innerHeight + ' at ' + devicePixelRatio")}`);
    await look("home");
  },
  async search() {
    await key("k", CTRL);
    await until("the search", 10, () => js(`document.activeElement?.getAttribute("role") === "combobox"`));
    // AniList takes so many questions a minute from one address, and these machines share theirs.
    const tries = 5;
    for (let n = 1; n <= tries; n++) {
      await js(`document.activeElement.select()`);
      await ask("Input.insertText", { text: title });
      const found = await until("the show among the results", 20, async () => (await chosen())?.split("?")[0] === `/title/${id}`).catch((e) => { if (n === tries) throw e; });
      if (found) break;
      await ask("Input.insertText", { text: "" });
      await key("Backspace");
      await sleep(10000);
    }
    await sleep(500);
    await look("search");
    await key("Enter");
    await at(`/title/${id}`);
  },
  // With mistakes, and without AniList: whoever runs this has seen to it that it can't be reached. Serifu has
  // to know these shows itself, and nobody has opened them here.
  async typos() {
    const queries = { "cowbiy bebpo": 1, "cowboybebop": 1, "fulmetal alchemist brotherhod": 5114, "frieren beyond jorneys end": 154587, "vinlandsaga": 101348 };
    await key("k", CTRL);
    await until("the search", 10, () => js(`document.activeElement?.getAttribute("role") === "combobox"`));
    for (const [text, id] of Object.entries(queries)) {
      await js(`document.activeElement.select()`);
      await ask("Input.insertText", { text });
      const began = Date.now();
      await until(`"${text}" to find the show ${id} first`, 15, async () => (await chosen())?.split("?")[0] === `/title/${id}`)
        .catch(async (e) => { throw new Error(`${e.message}. It chose ${await chosen()}`); });
      console.log(`   "${text}" after ${Date.now() - began} ms`);
    }
    await sleep(500);
    await look("typos");
    await key("Escape");
  },
  async show() {
    await until("the episodes", 30, () => js(`document.querySelectorAll("li.ep[data-ep]").length > 1`));
    await sleep(800);
    await look("show");
  },
  async play() {
    await click('li.ep[data-ep="1"] a.body');
    await at(`/watch/${id}/1`);
    const began = Date.now();
    await plays(1);
    console.log(`   plays after ${((Date.now() - began) / 1000).toFixed(1)} s, ${JSON.stringify(await film())}`);
    console.log(`   says "${await voice()}"`);
    await look("playing");
  },
  async full() {
    await key("f");
    await until("the whole screen", 10, () => js(`innerHeight >= screen.height - 1 && innerWidth >= screen.width - 1`));
    await sleep(1200);
    await look("full-screen");
    await key("f");
    await until("the window again", 10, () => js(`innerHeight < screen.height - 1`));
    await sleep(500);
    await look("window-again");
  },
  async download() {
    await go(`/title/${id}`);
    await click('li.ep[data-ep="2"] button[aria-label^="Download episode"]');
    await until("the download to begin", 30, async () => ["finding", "downloading", "done"].includes((await download(2))?.state));
    await sleep(700);
    await look("downloading");
    const d = await until("the download to finish", 90, async () => { const d = await download(2); if (d?.state === "failed") { console.log(`   ${JSON.stringify(d)}`); throw new Error(d.error ?? "it failed"); } return d?.state === "done" && d; });
    console.log(`   ${JSON.stringify(d)}`);
    await sleep(500);
    await look("downloaded");
  },
  // The source is stopped by now, so this comes from the disk.
  async offline() {
    await go(`/watch/${id}/2`);
    await plays(1);
    const s = await js(`document.querySelector("video").currentSrc`);
    if (!s.includes("/api/file/")) throw new Error(`it plays ${s} and not the file`);
    const f = await film();
    if (f.wide !== 1280 || Math.abs(f.long - 90) > 2) throw new Error(`not the whole film in its best size: ${JSON.stringify(f)}`);
    console.log(`   ${JSON.stringify(f)}, says "${await voice()}"`);
    await look("from-the-disk");
  },
  // Episode 3 comes slowly, so it is still on its way when the window is closed.
  async slow() {
    await go(`/title/${id}`);
    await click('li.ep[data-ep="3"] button[aria-label^="Download episode"]');
    await until("the slow download to be under way", 40, async () => (await download(3))?.state === "downloading");
    await sleep(500);
  },
  // After an update or a second start: what was there still is.
  async again() {
    await until("Home", 30, () => js(`document.querySelector("main") && document.body.innerText.length > 40`));
    const d = await download(2);
    if (d?.state !== "done" || d.missing) throw new Error(`the download is not in the library any more: ${JSON.stringify(d)}`);
    await sleep(1500);
    await look("again");
  },
};

for (const s of steps) {
  console.log(`== ${s}`);
  const began = Date.now();
  try {
    if (!does[s]) throw new Error("there is no such step");
    await does[s]();
  } catch (e) {
    await look(`FAILED-${s}`).catch(() => {});
    console.log(`   at ${await js("location.href").catch(() => "?")}, page errors: ${troubles.join(" / ") || "none"}`);
    console.log(`::error::FAILED: ${s}. ${e.message}`);
    process.exit(1);
  }
  console.log(`   ok, ${((Date.now() - began) / 1000).toFixed(1)} s`);
}
if (troubles.length) console.log(`   page errors: ${troubles.join(" / ")}`);
process.exit(0);
