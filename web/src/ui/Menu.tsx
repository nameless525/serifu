import { createSignal, For, onCleanup, onMount, Show, type JSX } from "solid-js";
import { Portal } from "solid-js/web";
import { CheckIcon } from "./icons";

export interface Choice {
  label: string;
  run: () => void;
  icon?: () => JSX.Element;
  /** What it is set to, or its key, at the end of the line. */
  aside?: string;
  /** Ticked: this one is chosen now. */
  on?: boolean;
  bad?: boolean;
  /** For what can't be undone: the first press only asks, with these words. */
  sure?: string;
  /** A line above it. */
  rule?: boolean;
}
/** A short list of actions beside what opened it. Escape or a press elsewhere closes it. `at` puts it under the pointer. */
export default function Menu(props: { label: string; note?: string; from: HTMLElement; at?: { x: number; y: number }; items: Choice[]; onClose: () => void }) {
  let el!: HTMLDivElement;
  const [asked, setAsked] = createSignal(-1);
  onMount(() => {
    const r = props.at ? new DOMRect(props.at.x, props.at.y, 0, 0) : props.from.getBoundingClientRect();
    el.showPopover();
    const h = el.offsetHeight;
    const w = el.offsetWidth;
    const up = r.bottom + h + 14 > innerHeight && r.top > h;
    el.style.top = `${Math.max(8, up ? r.top - h - 6 : Math.min(r.bottom + 6, innerHeight - h - 8))}px`;
    // Lined up with the edge of the button that is nearer the middle of the window.
    const left = props.at ? r.left : r.left + r.width / 2 < innerWidth / 2 ? r.left : r.right - w;
    el.style.left = `${Math.max(8, Math.min(left, innerWidth - w - 8))}px`;
    el.style.transformOrigin = `${left < r.left - 4 ? "100%" : "0"} ${up ? "100%" : "0"}`;
    (el.querySelector<HTMLElement>('[aria-checked="true"]') ?? el.querySelector("button"))?.focus();
    const gone = () => props.onClose();
    addEventListener("scroll", gone, { passive: true, once: true });
    // A press on what opened it closes it on the way down. The click that follows must not open it again.
    const eat = (e: Event) => { e.stopPropagation(); e.preventDefault(); };
    const from = props.from;
    const press = (e: PointerEvent) => {
      if (!from.contains(e.target as Node)) return;
      from.addEventListener("click", eat, true);
      addEventListener("pointerup", () => setTimeout(() => from.removeEventListener("click", eat, true), 50), { once: true, capture: true });
    };
    addEventListener("pointerdown", press, true);
    onCleanup(() => { removeEventListener("scroll", gone); removeEventListener("pointerdown", press, true); });
  });
  const shut = () => { props.onClose(); props.from.focus({ preventScroll: true }); };
  const marked = () => props.items.some((c) => c.on !== undefined);
  return (
    <Portal>
      <div ref={el} popover="auto" class="menu" role="menu" aria-label={props.label} onToggle={(e) => { if (e.newState === "closed") props.onClose(); }}
        onKeyDown={(e) => {
          const all = [...el.querySelectorAll("button")];
          const i = all.indexOf(document.activeElement as HTMLButtonElement);
          const to = e.key === "ArrowDown" ? i + 1 : e.key === "ArrowUp" ? i - 1 : e.key === "Home" ? 0 : e.key === "End" ? -1 : undefined;
          e.stopPropagation();
          if (to !== undefined) { e.preventDefault(); all.at(to % all.length)?.focus(); }
          else if (e.key === "Tab" || e.key === "Escape") { e.preventDefault(); shut(); }
        }}>
        <Show when={props.note}><p>{props.note}</p></Show>
        <For each={props.items}>{(c, i) => (<>
          <Show when={c.rule}><hr /></Show>
          <button type="button" role={c.on === undefined ? "menuitem" : "menuitemradio"} aria-checked={c.on} classList={{ bad: c.bad, rule: c.rule, asked: asked() === i() }}
            onClick={() => { if (c.sure && asked() !== i()) { setAsked(i()); return; } shut(); c.run(); }}>
            <Show when={marked()}><span class="tick">{c.on ? <CheckIcon /> : null}</span></Show>
            {c.icon?.()}<span>{asked() === i() ? c.sure : c.label}</span><Show when={c.aside}><i>{c.aside}</i></Show>
          </button>
        </>)}</For>
      </div>
    </Portal>
  );
}
