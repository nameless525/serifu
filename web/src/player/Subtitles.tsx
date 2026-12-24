/** The lines on the picture. Text only: whatever a subtitle file holds, it can't become markup. */
import { createEffect, For, on, onCleanup, onMount, Show } from "solid-js";
import { settings } from "../lib/state";
import Say from "../ui/Say";
import type { Player } from "./core";

export function Subtitles(props: { p: Player; stage: () => HTMLElement }) {
  const p = props.p;
  const subs = () => settings().subs;
  const low = () => p.lines().filter((c) => !c.top);
  const high = () => p.lines().filter((c) => c.top);

  // The shape of the picture. The styles work out from it where the picture is in the stage,
  // so lines sit on it and not on the bars around it.
  onMount(() => {
    // Not before the first frame: the still has its own shape and would jump.
    const fit = () => { if (p.shown() && p.video.videoWidth) props.stage().style.setProperty("--ar", String(p.video.videoWidth / p.video.videoHeight)); };
    p.video.addEventListener("resize", fit);
    createEffect(fit);
    onCleanup(() => p.video.removeEventListener("resize", fit));
  });
  createEffect(on(subs, (s) => {
    const st = props.stage().style;
    st.setProperty("--sub-size", String(s.size));
    st.setProperty("--lift", String(s.lift));
  }));

  return (
    <Show when={subs().shown && !["asking", "away", "error"].includes(p.phase()) && p.shown()}>
      <div class="p-subs" classList={{ white: subs().color === "white", ui: subs().font === "interface", free: !p.playing() }}>
        <div class="p-high">
          <Show when={subs().signs}><For each={p.signs()}>{(c) => <span class="p-sign"><Say text={c.t} size="player" italic={c.i} /></span>}</For></Show>
          <For each={high()}>{(c) => <Say text={c.t} size="player" italic={c.i} />}</For>
        </div>
        <div class="p-low"><For each={low()}>{(c) => <Say text={c.t} size="player" italic={c.i} />}</For></div>
      </div>
    </Show>
  );
}
