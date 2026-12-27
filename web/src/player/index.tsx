/** /watch/:id/:ep */
import { createEffect, createMemo, createSignal, lazy, on, onCleanup, onMount, Show, type JSX } from "solid-js";
import { holdPlayer, inApp, kit, tell } from "../lib/app";
import { back } from "../lib/router";
import { api } from "../lib/api";
import { boot, setSettings, settings } from "../lib/state";
import type { Mode } from "../lib/types";
import { PlayIcon } from "../ui/icons";
import { Bar, Top } from "./Bar";
import { download, frameWithLines } from "./capture";
import { createPlayer } from "./core";
import { EndCard } from "./EndCard";
import { AheadTenIcon, BackTenIcon, NextIcon, PauseIcon } from "./icons";
import { closeMenu, menuOpen } from "./Menu";
import { toggleFullscreen, togglePip } from "./platform";
import { SKIP_WORD, waitText } from "./rules";
import { Script } from "./Script";
import { Subtitles } from "./Subtitles";
import { startTips } from "./tips";
import type { Sign } from "./touch";
import "./player.css";

const Keys = lazy(() => import("./Keys"));
const OPEN = "serifu.script";
const IDLE = 2500;

export default function PlayerPage(props: { id: number; ep: string; mode?: Mode; t?: number; queue?: string }): JSX.Element {
  const p = createPlayer(props);
  let main!: HTMLElement;
  let stage!: HTMLDivElement;
  let box!: HTMLDivElement;
  let bar!: HTMLDivElement;
  let tip!: HTMLDivElement;

  const [awake, setAwake] = createSignal(true);
  const [busy, setBusy] = createSignal(false);
  const [script, setScript] = createSignal(kit.touch ? kit.touch.lines() : localStorage.getItem(OPEN) === "1");
  const [keys, setKeys] = createSignal(false);
  const [full, setFull] = createSignal(!!document.fullscreenElement);
  const still = createMemo(() => p.early().still);
  /** The still that has arrived, so a half-loaded one is never shown. */
  const [stillIn, setStillIn] = createSignal<string>();

  let still0: HTMLImageElement | undefined;
  function arrived(img: HTMLImageElement) {
    // The picture's box takes the shape of the frame, so the video starts exactly where the still was.
    if (p.early().exact) stage.style.setProperty("--ar", String(img.naturalWidth / img.naturalHeight));
    setStillIn(img.getAttribute("src")!);
  }

  /* ---------- controls come and go ---------- */
  let timer = 0;
  /** The menu of the download button is not one of ours, but it hangs on ours. */
  const otherMenu = () => !!document.querySelector(".menu:popover-open:not(.p-menu)");
  const arm = (ms = IDLE) => { clearTimeout(timer); timer = window.setTimeout(() => { if (otherMenu()) arm(); else setAwake(false); }, ms); };
  const wake = (ms?: number) => { setAwake(true); arm(ms); };
  const [inBar, setInBar] = createSignal(false);
  const visible = createMemo(() => awake() || busy() || inBar() || menuOpen() || keys() || !p.playing() || p.phase() !== "ready");
  createEffect(on(visible, (v) => { if (!v) closeMenu(); }));

  /* ---------- what people do to the picture ---------- */
  let lastTap = 0;
  let taps = 0;
  let downAt: { x: number; y: number; t: number } | undefined;
  /** The press only put a menu away. */
  let shut = false;
  /** What a press on the picture did, for a moment. */
  const [sign, setSign] = createSignal<Sign>();
  const onText = (e: Event) => !!(e.target as Element).closest(".voice, button, a, .p-end");
  function click(e: MouseEvent) {
    if ((e as PointerEvent).pointerType === "touch" || shut || onText(e) || p.phase() !== "ready") return;
    // Clicking away from selected text drops the selection and nothing else.
    if (!getSelection()?.isCollapsed) { getSelection()?.removeAllRanges(); return; }
    toggle();
  }
  const toggle = () => { setSign({ icon: p.video.paused ? PlayIcon : PauseIcon }); p.toggle(); };
  function tapDown(e: PointerEvent) { shut = menuOpen() || otherMenu(); if (e.pointerType === "touch") downAt = { x: e.clientX, y: e.clientY, t: e.timeStamp }; }
  function tapUp(e: PointerEvent) {
    if (e.pointerType !== "touch" || !downAt || onText(e)) return;
    const d = downAt;
    downAt = undefined;
    if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > 12 || e.timeStamp - d.t > 350) return;
    if (shut || p.phase() !== "ready") return;
    const r = stage.getBoundingClientRect();
    const x = (e.clientX - r.left) / r.width;
    const side = x < 0.35 ? -1 : x > 0.65 ? 1 : 0;
    const quick = e.timeStamp - lastTap < 300;
    lastTap = e.timeStamp;
    if (!quick) { taps = 0; if (visible() && p.playing()) { clearTimeout(timer); setAwake(false); } else wake(4000); return; }
    // The first tap has already toggled the controls; put them back as they were.
    if (++taps === 1) { if (awake()) setAwake(false); else wake(4000); }
    if (side) { p.seek(p.at() + side * 10); setSign({ icon: side < 0 ? BackTenIcon : AheadTenIcon, side }); p.say(`${taps * 10} s ${side < 0 ? "back" : "forward"}`, undefined, 900); } else if (taps === 1) toggle();
  }

  /** What a phone does in another way. */
  const hand = kit.touch?.hold({ p, stage: () => stage, main: () => main, shown: visible, wake, sleep: () => setAwake(false), busy: () => menuOpen() || otherMenu(), onText, sign: setSign, script, setScript });

  const goFull = hand?.turn ?? (() => void toggleFullscreen(p.video).catch(() => p.say("Full screen isn’t available here.")));
  const goPip = () => void togglePip(p.video).catch(() => p.say("Picture in picture isn’t available yet. Try again once it plays."));
  const toggleScript = () => {
    const v = !script();
    if (!v && document.activeElement?.closest(".p-script")) main.focus();
    setScript(v); try { localStorage.setItem(kit.touch?.linesKey() ?? OPEN, v ? "1" : "0"); } catch { /* private window */ }
  };
  const findLine = () => { if (!script()) toggleScript(); main.querySelector<HTMLElement>(".p-script input")?.focus(); };
  async function capture() {
    if (p.phase() !== "ready") return;
    const name = `${p.title()}${p.film() ? "" : ` ${props.ep}`} ${p.where().replace(/:/g, "-")}`.replace(/[\\/:*?"<>|]+/g, " ").replace(/\s+/g, " ").trim();
    try {
      const png = await frameWithLines(p.video, () => ({ spoken: p.lines(), signs: p.signs() }), settings().subs);
      if (boot?.window) { const { file } = await api.savePicture(`${name}.png`, png); if (hand) tell({ type: "picture", file }); } else download(png, `${name}.png`);
      p.say(inApp ? "Frame saved to Pictures, in Serifu." : "Frame saved to your downloads.");
    } catch { p.say("That frame couldn’t be saved. Try again while it plays."); }
  }
  const leave = () => back(`/title/${props.id}`);

  /* ---------- what keys and menus do ---------- */
  const louder = () => p.setVolume(p.volume() + 0.05, true);
  const quieter = () => p.setVolume(p.volume() - 0.05, true);
  const subtitles = () => { const v = !settings().subs.shown; setSettings({ subs: { shown: v } }); p.say(v ? "Subtitles on" : "Subtitles off", undefined, 1100); };
  const night = p.night;
  /** `always` also works while there is no picture yet. */
  const menu = (always: boolean, f: () => void) => () => { if (!always && p.phase() !== "ready") return; f(); wake(); };
  holdPlayer({
    leave: p.leave,
    over: () => (menuOpen() ? "menu" : hand?.over()),
    back: () => { if (menuOpen()) closeMenu(); else if (hand?.over()) setScript(false); else leave(); },
    does: {
      play: menu(true, p.toggle), pause: p.pause, resume: p.play, "next-episode": menu(true, p.next), "previous-episode": menu(true, p.prev),
      "back-10": menu(false, () => p.by(-10)), "forward-10": menu(false, () => p.by(10)),
      "next-line": menu(false, () => p.step(1)), "previous-line": menu(false, () => p.step(-1)), again: menu(false, p.again),
      script: menu(true, () => toggleScript()), subtitles: menu(false, subtitles), "night-audio": menu(false, night),
      pip: menu(false, () => goPip()), "save-picture": () => void capture(),
      download: menu(true, p.download),
      louder: menu(true, louder), quieter: menu(true, quieter), mute: menu(true, p.mute),
      shortcuts: () => setKeys(true), back: () => leave(),
    },
  });
  createEffect(() => tell({ type: "player", open: true, playing: p.playing(), controls: visible() }));
  onCleanup(() => { holdPlayer(undefined); tell({ type: "player", open: false, playing: false, controls: true }); });

  /* ---------- keys ---------- */
  function key(e: KeyboardEvent) {
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || document.querySelector("dialog[open]")) return;
    const el = e.target as HTMLElement;
    if (el.closest("input:not([type=range]), textarea, select, [contenteditable]")) return;
    if (e.key === "Escape") {
      if (menuOpen()) return closeMenu();
      if (document.fullscreenElement) return;
      e.preventDefault();
      return leave();
    }
    // A button reached with Tab keeps its own Space and Enter.
    if ((e.key === " " || e.key === "Enter") && el.closest("button, a") && el.matches(":focus-visible")) return;
    if (el.matches("input[type=range]") && e.key.startsWith("Arrow")) return;
    const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    const s = e.shiftKey;
    const run = ((): (() => void) | undefined => {
      switch (k) {
        case "?": case "/": return k === "/" && !s ? findLine : () => setKeys(true);
        case "t": return toggleScript;
        case "f": return e.repeat ? undefined : goFull;
        case "m": return p.mute;
        case "ArrowUp": return louder;
        case "ArrowDown": return quieter;
        case "n": return s ? p.next : p.phase() === "ready" ? p.overSilence : undefined;
        case "b": return s ? p.prev : undefined;
        case "d": return e.repeat || menuOpen() ? undefined : p.download;
      }
      if (p.phase() !== "ready") return k === " " || k === "k" ? p.toggle : undefined;
      switch (k) {
        case "Enter": return e.repeat ? undefined : p.card() ? p.nextUp() && p.next : p.skip() && p.skipIt;
        case " ": case "k": return e.repeat ? () => {} : p.toggle;
        case "j": return () => p.by(-10);
        case "l": return () => p.by(10);
        case "ArrowLeft": return s ? () => p.step(-1) : () => p.by(-5);
        case "ArrowRight": return s ? () => p.step(1) : () => p.by(5);
        case "r": return p.again;
        case "c": return subtitles;
        case "s": return () => void capture();
        case "p": return goPip;
        case "a": return night;
        case ",": case ".": if (!s) return () => { p.pause(); p.seek(p.at() + (k === "." ? 1 : -1) / 23.976); }; return () => p.setRate(settings().speed + (k === "." ? 0.25 : -0.25));
        case "<": return () => p.setRate(settings().speed - 0.25);
        case ">": return () => p.setRate(settings().speed + 0.25);
      }
      if (k >= "0" && k <= "9" && k.length === 1) return () => p.seek((p.len() * Number(k)) / 10);
    })();
    if (!run) return;
    e.preventDefault();
    run();
    wake();
  }
  // Firefox presses a focused button on key up, whatever happened on key down.
  const keyUp = (e: KeyboardEvent) => { if (e.key === " " && (e.target as Element).closest?.("button") && !(e.target as Element).matches(":focus-visible")) e.preventDefault(); };

  // Solid builds this page in a document of its own, and an iPhone forgets that a video may play when it changes documents.
  onMount(() => {
    p.video.className = "p-video";
    box.prepend(p.video);
    p.held.className = "p-held";
    // One the last page showed is here already, and has to be up before the move to this page is drawn.
    if (still0?.complete && still0.naturalWidth) { still0.style.transition = "none"; arrived(still0); }
    addEventListener("keydown", key);
    addEventListener("keyup", keyUp);
    const onFull = () => setFull(!!document.fullscreenElement);
    document.addEventListener("fullscreenchange", onFull);
    // A frame later: changing sizes in here would have the browser complain that it can't finish.
    const ro = new ResizeObserver(() => requestAnimationFrame(() => main.style.setProperty("--bar-h", `${bar.offsetHeight}px`)));
    ro.observe(bar);
    arm(4000);
    // Menus, sheets and messages lie at the end of the page. Here they are as dark as the rest.
    document.body.classList.add("night");
    const noTips = startTips(main, tip);
    onCleanup(() => {
      document.body.classList.remove("night");
      noTips();
      removeEventListener("keydown", key);
      removeEventListener("keyup", keyUp);
      document.removeEventListener("fullscreenchange", onFull);
      ro.disconnect();
      clearTimeout(timer);
      if (document.fullscreenElement) void document.exitFullscreen().catch(() => {});
    });
  });

  const inside = {
    onPointerEnter: (e: PointerEvent) => { if (e.pointerType !== "touch") setInBar(true); },
    onPointerLeave: () => setInBar(false),
    onFocusIn: (e: FocusEvent) => { if ((e.target as Element).matches(":focus-visible")) wake(6000); },
  };
  const layer = {
    p, get id() { return props.id; }, get ep() { return props.ep; }, get scriptOpen() { return script(); }, get full() { return hand?.wide?.() ?? full(); },
    do: { leave, full: goFull, pip: goPip, capture: () => void capture(), keys: () => setKeys(true), script: toggleScript, busy: setBusy },
  };
  /** Something was playing, and now there is nothing to see for a while. */
  const waiting = () => p.shown() && (p.stalled() || p.phase() === "asking" || p.phase() === "opening");

  return (
    <main
      ref={main}
      id="main"
      class="p night"
      tabindex="-1"
      aria-label="Player"
      classList={{ show: visible(), withscript: script(), first: !p.shown(), dim: !p.shown() || p.phase() === "error" || p.phase() === "away" }}
      data-beside={p.card() ? "card" : p.skip() ? "skip" : undefined}
      onPointerMove={(e) => { if (e.pointerType !== "touch") wake(); }}
      onPointerLeave={(e) => { if (p.playing() && e.pointerType !== "touch") arm(400); }}
    >
      <div class="p-stage" ref={stage} onClick={click} onDblClick={(e) => { if (!onText(e)) { setSign(undefined); goFull(); } }} onPointerDown={hand?.down ?? tapDown} onPointerUp={hand?.up ?? tapUp}>
        <div class="p-box" ref={box} data-morph={`still:${props.id}`}>
          <div class="p-hold" classList={{ on: p.holding() }}>{p.held}</div>
          <Show when={!p.shown() && still()}>
            {(s) => <img class="p-still" classList={{ on: stillIn() === s(), late: p.holding() }} src={s()} alt="" onLoad={(e) => arrived(e.currentTarget)} ref={(el) => { still0 = el; }} />}
          </Show>
        </div>
        <Subtitles p={p} stage={() => stage} />
        <Show when={sign()} keyed>{(x) => <span class="p-beat" data-side={x.side} aria-hidden="true" onAnimationEnd={() => setSign(undefined)}>{x.icon()}{x.text}</span>}</Show>
        <Show when={waiting()}><div class="p-load" role="status"><i class="p-turn" /><span classList={{ sr: p.phase() !== "asking" }}>{p.phase() === "asking" ? waitText("asking", p.waited(), p.mode(), false) : "Loading"}</span></div></Show>
      </div>

      <div class="p-side">
        <Show when={p.skip() && !p.card() && p.phase() === "ready"}>
          <button type="button" class="btn p-skip" onClick={p.skipIt}><NextIcon />Skip {SKIP_WORD[p.skip()!.kind]}<kbd>Enter</kbd></button>
        </Show>
        <Show when={p.card() && p.phase() === "ready"}><EndCard p={p} id={props.id} /></Show>
      </div>
      {kit.touch?.Hand(p, waiting, PauseIcon, BackTenIcon, AheadTenIcon)}
      <Show when={p.blocked()}>
        <button type="button" class="go p-start" onClick={p.play}><PlayIcon />Press play to start</button>
      </Show>

      <div class="p-top" {...inside}><Top {...layer} /></div>
      <div class="p-note" role="status" aria-live="polite">
        <Show when={p.note()}>{(n) => <span>{n().text}<Show when={n().action}>{(a) => <button type="button" onClick={() => a().run()}>{a().label}</button>}</Show></span>}</Show>
      </div>
      <div class="p-under" ref={bar} {...inside}><Bar {...layer} /></div>

      <Show when={script()}><Script p={p} id={props.id} ep={props.ep} onClose={toggleScript} /></Show>
      <Show when={!hand && keys()}><Keys onClose={() => setKeys(false)} /></Show>
      <div class="p-tip" ref={tip} aria-hidden="true" hidden />
    </main>
  );
}
