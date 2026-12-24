/**
 * What opens above a button of the player: choices, switches and steps. It has the look of ui/Menu (`.menu`), but
 * stays open while something is tried out. One is open at a time; the keyboard walks through its rows.
 */
import { createEffect, createSignal, For, on, onCleanup, Show, type JSX } from "solid-js";
import { CheckIcon } from "../ui/icons";

const [openId, setOpenId] = createSignal(0);
let ids = 0;
export const menuOpen = () => openId() !== 0;
export const closeMenu = () => setOpenId(0);

/** `tip` is the title of the button, `face` what is on it. */
export function Menu(props: { label: string; tip: string; class?: string; face: JSX.Element; children: JSX.Element }) {
  const id = ++ids;
  let wrap!: HTMLSpanElement;
  let btn!: HTMLButtonElement;
  let el!: HTMLDivElement;
  const open = () => openId() === id;
  /** One stop for each row: the steps in a row are reached with the arrows to the sides. */
  const rows = () => [...el.querySelectorAll<HTMLElement>(".p-item:is(button), .p-val, .p-speeds [tabindex='0']")].filter((b) => b.offsetParent);

  createEffect(on(open, (o) => {
    if (!o) return;
    const s = el.style;
    const r = btn.getBoundingClientRect();
    el.showPopover();
    if (innerWidth > 560) {
      s.right = `${Math.max(8, Math.min(innerWidth - r.right, innerWidth - el.offsetWidth - 8))}px`;
      s.bottom = `${innerHeight - r.top + 10}px`;
      s.maxHeight = `${r.top - 18}px`;
    }
    const away = (e: PointerEvent) => { if (!wrap.contains(e.target as Node)) closeMenu(); };
    addEventListener("pointerdown", away);
    addEventListener("resize", closeMenu);
    const keys = btn.matches(":focus-visible");
    if (keys) (el.querySelector<HTMLElement>("[role='radio'][aria-checked='true']") ?? rows()[0])?.focus();
    onCleanup(() => {
      removeEventListener("pointerdown", away);
      removeEventListener("resize", closeMenu);
      if (keys && document.activeElement === document.body) btn.focus({ preventScroll: true });
    });
  }, { defer: true }));
  onCleanup(() => { if (open()) closeMenu(); });

  function key(e: KeyboardEvent) {
    if (!open()) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeMenu(); btn.focus(); return; }
    const l = rows();
    const i = l.findIndex((b) => b === document.activeElement || b.parentElement === document.activeElement?.parentElement && b.matches(".p-val"));
    const to = { ArrowDown: i + 1, ArrowUp: i < 0 ? -1 : i - 1, Home: 0, End: -1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    e.stopPropagation();
    l.at(to % l.length)?.focus();
  }
  return (
    <span class={`p-pop ${props.class ?? ""}`} ref={wrap} onKeyDown={key}>
      <button ref={btn} type="button" class="tool" aria-haspopup="true" aria-expanded={open()} aria-label={props.label} title={props.tip} onClick={() => setOpenId(open() ? 0 : id)}>{props.face}</button>
      <Show when={open()}><div ref={el} popover="manual" class="menu p-menu" role="group" aria-label={props.label}>{props.children}</div></Show>
    </span>
  );
}

export const Group = (props: { name: string; quiet?: boolean; class?: string; children: JSX.Element }) => (
  <div class={`p-grp ${props.class ?? ""}`} role="group" aria-label={props.name}><Show when={!props.quiet}><h3>{props.name}</h3></Show>{props.children}</div>
);
const Tick = (props: { on: boolean }) => <span class="tick">{props.on ? <CheckIcon /> : null}</span>;
/** One of several. */
export const Choice = (props: { on: boolean; text: string; aside?: string; pick: () => void }) => (
  <button type="button" role="radio" aria-checked={props.on} class="p-item" onClick={() => { props.pick(); closeMenu(); }}>
    <Tick on={props.on} />{props.text}<Show when={props.aside}><i>{props.aside}</i></Show>
  </button>
);
/** The only one there is, so nothing to choose. */
export const Fact = (props: { text: string }) => <div class="p-item"><Tick on />{props.text}</div>;
/** On or off. With an icon it says so at the end of the row, else with a tick. */
export const Switch = (props: { on: boolean; text: string; icon?: () => JSX.Element; key?: string; class?: string; flip: () => void }) => (
  <button type="button" role="switch" aria-checked={props.on} class={`p-item ${props.class ?? ""}`} onClick={() => props.flip()}>
    {props.icon ? props.icon() : <Tick on={props.on} />}{props.text}<i><Show when={props.icon && props.on}><b>On</b></Show><Show when={props.key}><kbd>{props.key}</kbd></Show></i>
  </button>
);
export const Act = (props: { text: string; icon: () => JSX.Element; key?: string; aside?: string; class?: string; off?: boolean; run: () => void }) => (
  <button type="button" class={`p-item ${props.class ?? ""}`} disabled={props.off} onClick={() => { closeMenu(); props.run(); }}>
    {props.icon()}{props.text}<i>{props.aside}<Show when={props.key}><kbd>{props.key}</kbd></Show></i>
  </button>
);
/** Less and more, also with the arrows to the sides. The value in the middle goes back to the usual one. */
export const Step = (props: { text: string; value: string; class?: string; icon?: () => JSX.Element; less: () => void; more: () => void; reset: () => void }) => (
  <div class={`p-item p-step ${props.class ?? ""}`} onKeyDown={(e) => {
    const f = e.key === "ArrowLeft" ? props.less : e.key === "ArrowRight" ? props.more : undefined;
    if (f) { e.preventDefault(); e.stopPropagation(); f(); }
  }}>
    {props.icon?.()}{props.text}
    <span>
      <button type="button" tabindex="-1" aria-label={`${props.text}: less`} onClick={() => props.less()}>−</button>
      <button type="button" class="p-val" aria-label={`${props.text} ${props.value}. Press for the usual one`} onClick={() => props.reset()}>{props.value}</button>
      <button type="button" tabindex="-1" aria-label={`${props.text}: more`} onClick={() => props.more()}>+</button>
    </span>
  </div>
);
/** The usual values side by side. */
export function Row(props: { name: string; values: number[]; now: number; word: (v: number) => string; pick: (v: number) => void }) {
  const stop = () => (props.values.includes(props.now) ? props.now : 1);
  return (
    <div class="p-speeds seg small" role="group" aria-label={props.name} onKeyDown={(e) => {
      const d = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0;
      const v = props.values[props.values.indexOf(stop()) + d];
      if (!d) return;
      e.preventDefault();
      e.stopPropagation();
      if (v !== undefined) { props.pick(v); e.currentTarget.querySelector<HTMLElement>("[tabindex='0']")?.focus(); }
    }}>
      <For each={props.values}>{(v) => <button type="button" tabindex={v === stop() ? 0 : -1} aria-pressed={props.now === v} onClick={() => props.pick(v)}>{props.word(v)}</button>}</For>
    </div>
  );
}
