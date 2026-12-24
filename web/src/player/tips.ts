/**
 * The name of a control and its key, beside it after a moment. It is made from the title, and takes its place
 * while it shows: the browser's own comes late, looks foreign and lies under the pointer.
 */
const WAIT = 400;

export function startTips(root: HTMLElement, tip: HTMLElement): () => void {
  let on: HTMLElement | undefined;
  let text = "";
  let timer = 0;
  const show = () => {
    if (!on || on.ariaExpanded === "true") return;
    tip.textContent = text;
    tip.hidden = false;
    const r = on.getBoundingClientRect();
    const x = r.left + (r.width - tip.offsetWidth) / 2;
    const y = r.top < 90 ? r.bottom + 8 : r.top - tip.offsetHeight - 8;
    tip.style.transform = `translate(${Math.round(Math.max(8, Math.min(x, innerWidth - tip.offsetWidth - 8)))}px, ${Math.round(y)}px)`;
  };
  /** Play becomes Pause while it is pointed at, and that comes with a title again. */
  const take = () => { if (on?.title) { text = on.title; on.removeAttribute("title"); if (!tip.hidden) show(); } };
  const watch = new MutationObserver(take);
  const hide = () => { clearTimeout(timer); tip.hidden = true; };
  const off = () => {
    hide();
    watch.disconnect();
    if (on && !on.title) on.title = text;
    on = undefined;
  };
  const point = (t: Element) => {
    if (on?.contains(t)) return;
    off();
    on = t.closest<HTMLElement>("[title]") ?? undefined;
    if (!on) return;
    take();
    watch.observe(on, { attributeFilter: ["title"] });
    timer = window.setTimeout(show, WAIT);
  };
  root.addEventListener("pointerover", (e) => { if (e.pointerType !== "touch") point(e.target as Element); });
  root.addEventListener("pointerleave", off);
  root.addEventListener("pointerdown", hide);
  root.addEventListener("focusin", (e) => { if ((e.target as Element).matches(":focus-visible")) point(e.target as Element); });
  root.addEventListener("focusout", off);
  return off;
}
