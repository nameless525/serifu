/** Arrow keys walk across pictures and rows: the nearest [data-nav] in that direction. */
const typing = (el: Element | null) => !!el?.closest("input, textarea, select, [contenteditable], [role=slider], [role=listbox], dialog");

export function startArrows(enabled: () => boolean) {
  document.addEventListener("keydown", (e) => {
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || !e.key.startsWith("Arrow") || !enabled()) return;
    const from = document.activeElement;
    if (typing(from) || document.querySelector("dialog[open]")) return;
    const all = [...document.querySelectorAll<HTMLElement>("[data-nav]")];
    const boxes = all.map((el) => [el, el.getBoundingClientRect()] as const).filter(([, r]) => r.width > 0 && r.height > 0);
    let best: HTMLElement | undefined;
    const home = from?.closest<HTMLElement>("[data-nav]");
    if (!home) {
      // Nowhere yet: start at the first thing on screen.
      best = boxes.find(([el, r]) => r.top >= 0 && r.top < innerHeight && !el.closest(".spine"))?.[0];
    } else {
      const a = home.getBoundingClientRect();
      const side = e.key === "ArrowLeft" || e.key === "ArrowRight";
      const sign = e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : -1;
      let score = Infinity;
      for (const [el, b] of boxes) {
        if (el === home) continue;
        // The rail stays put while the page scrolls under it, so up and down would end there by chance.
        if (!side && !home.closest(".spine") && el.closest(".spine")) continue;
        const ahead = side ? (sign > 0 ? b.left - a.right : a.left - b.right) : (sign > 0 ? b.top - a.bottom : a.top - b.bottom);
        if (ahead < -8) continue;
        // Distance between edges across the direction of travel, 0 when they overlap.
        const off = side ? Math.max(0, b.top - a.bottom, a.top - b.bottom) : Math.max(0, b.left - a.right, a.left - b.right);
        if (side && off > 0 && !el.closest(".spine")) continue;
        const lean = side ? Math.abs(b.top - a.top) : Math.abs(b.left - a.left);
        const s = Math.max(0, ahead) + off * 3 + lean * 0.35;
        if (s < score) { score = s; best = el; }
      }
    }
    if (!best) return;
    e.preventDefault();
    best.focus({ preventScroll: true });
    best.scrollIntoView({ block: "nearest", inline: "nearest" });
  });
}
